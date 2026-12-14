package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lost-in-the/grove/internal/cmdexec"
)

type reconcileObservation struct {
	Project        string                   `json:"compose_project"`
	Classification string                   `json:"classification"`
	Reasons        []string                 `json:"reasons"`
	Problems       []string                 `json:"ownership_problems"`
	Binds          []string                 `json:"canonical_binds"`
	Directories    []string                 `json:"canonical_stack_directories"`
	GitRoots       []string                 `json:"verified_git_roots"`
	IDs            []string                 `json:"container_ids"`
	Slot           int                      `json:"slot,omitempty"`
	Issues         []reconcileIssue         `json:"issues"`
	MountEvidence  []reconcileMountEvidence `json:"mount_evidence"`
	TopologyHashes map[string]string        `json:"topology_hashes"`
}

// Location/config overrides must not turn a bind to a linked checkout into a
// witness for another repository. These probes never run hooks or optional locks.
func reconcileGitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cmdexec.GitLocal)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "GIT_") && key != "LC_ALL" {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	return cmd.Output()
}
func reconcileGitPath(ctx context.Context, dir, flag string) (string, error) {
	b, err := reconcileGitOutput(ctx, dir, "rev-parse", flag)
	if err != nil {
		return "", err
	}
	p := strings.TrimSuffix(string(b), "\n")
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.EvalSymlinks(p)
}
func relatedReconcilePaths(a, b string) bool {
	inside := func(a, b string) bool {
		r, e := filepath.Rel(a, b)
		return e == nil && (r == "." || r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)))
	}
	return inside(a, b) || inside(b, a)
}
func (s *reconcileSnapshot) protectedPaths() []string {
	paths := []string{s.scope.Pool, s.scope.Common}
	for _, w := range s.worktrees {
		paths = append(paths, w.Path)
	}
	for _, records := range [][]SlotInfo{s.records, s.intents} {
		for _, r := range records {
			if r.CheckoutPath != "" {
				paths = append(paths, r.CheckoutPath)
			}
		}
	}
	for _, c := range s.tx.registry.Claims {
		paths = append(paths, c.Checkout)
	}
	for _, h := range s.tx.registry.Holds {
		paths = append(paths, h.ObservedCheckout)
		if h.Original.CheckoutPath != "" {
			paths = append(paths, h.Original.CheckoutPath)
		}
	}
	return paths
}
func (s *reconcileSnapshot) allowedDirectories() (map[string]bool, error) {
	strategy := newAgentExternalStrategy(s.cfg)
	allowed := map[string]bool{}
	for _, p := range []string{s.scope.Pool, strategy.composePath(), filepath.Dir(strategy.resolveTemplatePaths()[0])} {
		c, e := filepath.EvalSymlinks(p)
		if e != nil {
			return nil, e
		}
		allowed[c] = true
	}
	return allowed, nil
}
func (s *reconcileSnapshot) protectedNamespaces() map[string]bool {
	names := map[string]bool{}
	for i := 1; i <= buildSlotManager(s.cfg).maxSlots; i++ {
		names[AgentComposeProjectName(s.cfg, i)] = true
	}
	for _, r := range s.records {
		if r.Slot > 0 {
			names[AgentComposeProjectName(s.cfg, r.Slot)] = true
		}
	}
	for _, c := range s.tx.registry.Claims {
		names[c.Project] = true
	}
	for _, h := range s.tx.registry.Holds {
		for _, p := range h.Projects {
			names[p] = true
		}
	}
	return names
}

// A Git witness must be an existing registered canonical root, not a basename,
// remote, literal .git path, or inherited Git environment setting.
func reconcileGitWitness(ctx context.Context, source string) (string, string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", "", err
	}
	dir := source
	if !info.IsDir() {
		dir = filepath.Dir(source)
	}
	root, err := reconcileGitPath(ctx, dir, "--show-toplevel")
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			stderr := string(e.Stderr)
			if strings.Contains(stderr, "not a git repository") {
				return "", "", nil
			}
			if strings.Contains(stderr, "must be run in a work tree") {
				common, commonErr := reconcileGitPath(ctx, dir, "--git-common-dir")
				if commonErr == nil && common != "" {
					return "", common, nil
				}
			}
		}
		return "", "", err
	}
	common, err := reconcileGitPath(ctx, dir, "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	list, err := reconcileGitOutput(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", "", err
	}
	for _, field := range strings.Split(string(list), "\x00") {
		if strings.HasPrefix(field, "worktree ") {
			p, e := canonicalFuturePath(strings.TrimPrefix(field, "worktree "))
			if e != nil {
				return "", "", e
			}
			if p == root {
				return root, common, nil
			}
		}
	}
	return "", "", fmt.Errorf("git witness is not a registered worktree")
}

func classifyReconciliation(ctx context.Context, s *reconcileSnapshot, inventory []runtimeContainer) ([]reconcileObservation, []runtimeContainer, error) {
	allowed, err := s.allowedDirectories()
	if err != nil {
		return nil, nil, err
	}
	protected, names := s.protectedPaths(), s.protectedNamespaces()
	groups := map[string][]runtimeContainer{}
	for _, c := range inventory {
		project := c.Config.Labels["com.docker.compose.project"]
		if c.ID == "" || project == "" {
			return nil, nil, fmt.Errorf("missing container/project identity; complete inventory cannot be classified")
		}
		groups[project] = append(groups[project], c)
	}
	var projects []string
	for p := range groups {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	var observations []reconcileObservation
	var retained []runtimeContainer
	cache := map[string]reconcileSource{}
	for _, project := range projects {
		g := reconcileObservation{Project: project, Classification: "uncertain", Reasons: []string{}, Problems: []string{}, Binds: []string{}, Directories: []string{}, GitRoots: []string{}, IDs: []string{}, Issues: []reconcileIssue{}, MountEvidence: []reconcileMountEvidence{}, TopologyHashes: map[string]string{}}
		positive := names[project]
		if positive {
			g.Reasons = append(g.Reasons, "protected namespace")
		}
		g.Slot, _ = parseAgentSlot(project)
		if g.Slot > 0 {
			positive = true
			g.Reasons = append(g.Reasons, "slot-shaped namespace may share capacity")
		}
		completePaths, differentWitness, newRoute := true, false, true
		for _, c := range groups[project] {
			g.IDs = append(g.IDs, c.ID)
			add := func(code, detail string) {
				g.Issues = append(g.Issues, reconcileIssue{code, c.ID, detail})
				g.Problems = append(g.Problems, detail)
			}
			for _, label := range []string{"com.docker.compose.service", "com.docker.compose.project.working_dir"} {
				if c.Config.Labels[label] == "" {
					newRoute = false
					add("label_missing", fmt.Sprintf("container %s lacks %s", c.ID, label))
				}
			}
			known := c.State.Running && c.State.Status == "running" || !c.State.Running && (c.State.Status == "exited" || c.State.Status == "created")
			if c.State.Paused || c.State.Restarting || c.State.Dead || !known {
				newRoute = false
				add("state_unknown", fmt.Sprintf("container %s state %q is not stable", c.ID, c.State.Status))
			}
			if dir := c.Config.Labels["com.docker.compose.project.working_dir"]; dir != "" {
				canonical, e := filepath.EvalSymlinks(dir)
				st, statErr := os.Stat(canonical)
				if e != nil || statErr != nil || !st.IsDir() || !filepath.IsAbs(dir) {
					completePaths = false
					newRoute = false
					add("directory_unknown", "stack directory cannot be canonicalized")
				} else {
					g.Directories = append(g.Directories, canonical)
					if allowed[canonical] {
						positive = true
						g.Reasons = append(g.Reasons, "permitted stack directory")
					}
					for _, p := range protected {
						if relatedReconcilePaths(canonical, p) {
							positive = true
							g.Reasons = append(g.Reasons, "stack directory overlaps protected path")
							break
						}
					}
				}
			}
			topology, ok := s.topologies[c.ID]
			if !ok {
				return nil, nil, fmt.Errorf("missing inspected mount topology")
			}
			g.TopologyHashes[c.ID] = reconcileHash(topology)
			target, targetKnown := s.configuredTarget(ctx, c)
			for _, m := range topology.Mounts {
				fact := reconcileMountEvidence{ContainerID: c.ID, Service: c.Config.Labels["com.docker.compose.service"], Type: m.Type, Source: m.Source, Destination: m.Destination, Channel: m.Channel, Options: m.Options, Relation: "unknown", Role: "data", SourceState: "not_applicable"}
				if targetKnown {
					fact.Target = &target
					fact.Relation = mountRelation(m.Destination, target)
				}
				if m.Type == "bind" {
					source, seen := cache[m.Source]
					if !seen {
						source = s.observeSource(ctx, m.Source)
						cache[m.Source] = source
					}
					fact.SourceState = source.State
					fact.CanonicalSource = source.Path
					fact.GitRoot = source.Root
					fact.GitCommon = source.Common
					fact.Role = source.Role
					if source.Path != "" {
						g.Binds = append(g.Binds, source.Path)
						for _, p := range protected {
							if relatedReconcilePaths(source.Path, p) {
								positive = true
								g.Reasons = append(g.Reasons, "bind overlaps protected/registered path")
								break
							}
						}
					}
					if source.Common == s.scope.Common {
						positive = true
						g.Reasons = append(g.Reasons, "bind belongs to protected common Git repository")
					}
					if source.Root != "" {
						g.GitRoots = append(g.GitRoots, source.Root)
						if source.Common != s.scope.Common {
							differentWitness = true
						}
					}
					if source.State == "vm_host_service" {
						if targetKnown && fact.Relation != "outside" {
							completePaths = false
							newRoute = false
							add("source_unknown", "VM host-service bind overlaps configured checkout target")
						}
					} else if source.State != "known" {
						completePaths = false
						newRoute = false
						if source.State == "absent" && targetKnown && s.explicitTarget(fact.Service) && fact.Relation == "outside" {
							fact.Role = "auxiliary_unresolved"
							add("auxiliary_unresolved", "outside-target bind source is missing or unresolved")
						} else {
							add("source_unknown", source.Problem)
						}
					}
				}
				g.MountEvidence = append(g.MountEvidence, fact)
			}
		}
		if positive {
			g.Classification = "relevant"
		} else if completePaths && (differentWitness || newRoute) {
			g.Classification = "disjoint"
			g.Reasons = append(g.Reasons, "non-slot namespace, complete disjoint mount topology, no protected Git/path/stack affinity")
		} else {
			g.Reasons = append(g.Reasons, "insufficient independent exclusion evidence")
		}
		observations = append(observations, g)
		if g.Classification != "disjoint" {
			retained = append(retained, groups[project]...)
		}
	}
	sort.Slice(retained, func(i, j int) bool { return retained[i].ID < retained[j].ID })
	return observations, retained, nil
}

// Complete inventory classification is repeated for every action and batch.
// Incomplete relevant observations are usable as occupancy but not ownership.
func (s *reconcileSnapshot) blockingEvidence(r SlotInfo, h *reconciliationHold, kind string) string {
	roots := []string{}
	if r.CheckoutPath != "" {
		roots = append(roots, r.CheckoutPath)
	} else {
		for _, w := range s.worktrees {
			if filepath.Base(w.Path) == r.Worktree {
				roots = append(roots, w.Path)
			}
		}
	}
	names := map[string]bool{}
	if r.Slot > 0 {
		names[AgentComposeProjectName(s.cfg, r.Slot)] = true
	}
	if h != nil {
		roots = append(roots, h.ObservedCheckout)
		for _, p := range h.Projects {
			names[p] = true
		}
	}
	allowed, _ := s.allowedDirectories()
	for _, g := range s.observations {
		if g.Classification == "disjoint" {
			continue
		}
		if g.Classification == "uncertain" {
			detail := append(append([]string(nil), g.Reasons...), g.Problems...)
			return fmt.Sprintf("project %s has uncertain relevance: %s; verify canonical sources and Git registration before retrying", g.Project, strings.Join(detail, "; "))
		}
		issues := []reconcileIssue{}
		for _, issue := range g.Issues {
			if kind == "hold_conflict" && issue.Code == "auxiliary_unresolved" {
				continue
			}
			issues = append(issues, issue)
		}
		if len(issues) == 0 {
			continue
		}
		affected := names[g.Project] || g.Slot > 0
		for _, d := range g.Directories {
			affected = affected || allowed[d]
		}
		for _, b := range g.Binds {
			for _, root := range roots {
				affected = affected || relatedReconcilePaths(b, root)
			}
		}
		// A different row/name is not an exclusion proof: require canonical bind
		// evidence to a verified different checkout, all paths known, non-slot name,
		// and no namespace/directory affinity to this action. The union of selected
		// actions is checked again before the first write.
		witness := false
		for _, w := range g.GitRoots {
			disjoint := true
			for _, root := range roots {
				disjoint = disjoint && !relatedReconcilePaths(w, root)
			}
			witness = witness || disjoint
		}
		for _, issue := range issues {
			if issue.Code == "source_unknown" || issue.Code == "auxiliary_unresolved" || issue.Code == "directory_unknown" {
				affected = true
			}
		}

		if affected || !witness {
			return fmt.Sprintf("project %s can affect selected checkout/slot/namespace: %s", g.Project, strings.Join(g.Problems, "; "))
		}
	}
	return ""
}
