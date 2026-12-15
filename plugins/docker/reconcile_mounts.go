package docker

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type reconcileIssue struct {
	Code        string `json:"code"`
	ContainerID string `json:"container_id"`
	Detail      string `json:"detail"`
}
type reconcileMountEvidence struct {
	ContainerID     string  `json:"container_id"`
	Service         string  `json:"service"`
	Target          *string `json:"configured_target"`
	Type            string  `json:"type"`
	Source          string  `json:"source"`
	Destination     string  `json:"destination"`
	Channel         string  `json:"channel"`
	Options         string  `json:"options,omitempty"`
	CanonicalSource string  `json:"canonical_source"`
	SourceState     string  `json:"source_state"`
	Relation        string  `json:"destination_relation"`
	Role            string  `json:"role"`
	GitRoot         string  `json:"git_root"`
	GitCommon       string  `json:"git_common_dir"`
}
type reconcileSource struct{ Path, State, Role, Root, Common, Problem string }

func (s *reconcileSnapshot) configuredTarget(ctx context.Context, c runtimeContainer) (string, bool) {
	service := c.Config.Labels["com.docker.compose.service"]
	strategy := newAgentExternalStrategy(s.cfg)
	if service == "" || (!containsString(strategy.agent.Services, service) && !containsString(strategy.ext.Services, service)) {
		// A service-specific declaration does not enroll a lifecycle service.
		// Require this container's unique observed root; a declaration for an
		// unused destination must not reclassify an unresolved root as auxiliary.
		target := strategy.ext.MountDests[service]
		if service == "" || !cleanContainerPath(target) {
			return "", false
		}
		matches := 0
		for _, mount := range c.Mounts {
			if mount.Destination != target {
				continue
			}
			matches++
			if mount.Type != "bind" {
				return "", false
			}
			source := s.observeSource(ctx, mount.Source)
			if source.State != "known" || source.Root == "" || source.Path != source.Root || source.Role == "git_metadata" {
				return "", false
			}
		}
		return target, matches == 1
	}
	target := lifecycleMountTarget(strategy.ext, service)
	return target, cleanContainerPath(target)
}
func (s *reconcileSnapshot) explicitTarget(service string) bool {
	ext := newAgentExternalStrategy(s.cfg).ext
	return ext.MountDests[service] != "" || ext.MountDest != ""
}
func mountRelation(dest, target string) string {
	if dest == target {
		return "equal"
	}
	inside := func(a, b string) bool { return strings.HasPrefix(b, strings.TrimSuffix(a, "/")+"/") }
	if inside(dest, target) {
		return "ancestor"
	}
	if inside(target, dest) {
		return "descendant"
	}
	return "outside"
}

// Absence is narrowly ENOENT below a real canonical directory; a dangling
// symlink, inaccessible ancestor, malformed path or loop is not this evidence.
func absentReconcileSource(source string) (string, bool) {
	if !filepath.IsAbs(source) || filepath.Clean(source) != source {
		return "", false
	}
	current := source
	var suffix []string
	for {
		info, err := os.Lstat(current)
		if err == nil {
			if !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				return "", false
			}
			ancestor, e := filepath.EvalSymlinks(current)
			if e != nil {
				return "", false
			}
			st, e := os.Stat(ancestor)
			if e != nil || !st.IsDir() {
				return "", false
			}
			for i := len(suffix) - 1; i >= 0; i-- {
				ancestor = filepath.Join(ancestor, suffix[i])
			}
			return ancestor, len(suffix) > 0
		}
		if !os.IsNotExist(err) || current == filepath.Dir(current) {
			return "", false
		}
		suffix = append(suffix, filepath.Base(current))
		current = filepath.Dir(current)
	}
}

// isDockerVMHostServiceSource matches Docker Desktop / OrbStack VM-side virtual
// host-service sockets (e.g. /run/host-services/ssh-auth.sock) that never exist
// on the macOS host filesystem. Broad VM mount prefixes like /run/desktop/mnt
// or /host_mnt are intentionally excluded because they can alias host checkouts.
func isDockerVMHostServiceSource(canonicalAbsent string) bool {
	base := filepath.Base(canonicalAbsent)
	return filepath.Dir(canonicalAbsent) == "/run/host-services" &&
		len(base) > len(".sock") &&
		strings.HasSuffix(base, ".sock")
}

func (s *reconcileSnapshot) overlapsProtectedPath(p string) bool {
	for _, prot := range s.protectedPaths() {
		if relatedReconcilePaths(p, prot) {
			return true
		}
	}
	return false
}

func (s *reconcileSnapshot) protectedCheckouts() []string {
	var paths []string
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

func (s *reconcileSnapshot) observeSource(ctx context.Context, source string) reconcileSource {
	result := reconcileSource{State: "unknown", Role: "unknown", Problem: "bind source is missing or unresolved"}
	canonical, err := filepath.EvalSymlinks(source)
	if err != nil {
		if p, ok := absentReconcileSource(source); ok {
			result.Path = p
			if isDockerVMHostServiceSource(p) && !s.overlapsProtectedPath(p) {
				result.State = "vm_host_service"
				result.Role = "vm_host_service"
				result.Problem = ""
				return result
			}
			result.State = "absent"
		}
		return result
	}
	result.Path = canonical
	if canonical == s.scope.Common {
		// scope.Common was established independently through a registered checkout.
		a, e := os.Stat(canonical)
		b, f := os.Stat(s.scope.Common)
		if e == nil && f == nil && a.IsDir() && os.SameFile(a, b) {
			result.State = "known"
			result.Role = "git_metadata"
			result.Common = s.scope.Common
			return result
		}
	}
	root, common, err := reconcileGitWitness(ctx, canonical)
	if err != nil {
		result.Problem = "bind Git identity cannot be established"
		return result
	}
	result.State = "known"
	result.Role = "data"
	result.Root = root
	result.Common = common
	if root != "" {
		result.Role = "checkout_affiliation"
	} else if common != "" {
		result.Role = "git_metadata"
	}
	return result
}

func validateCheckoutDest(dest string, mounts []reconcileMountEvidence, owner string, requireExactRoot bool) error {
	cleaned := path.Clean(dest)
	// Docker-managed system mount channels are not checkout identity targets.
	for _, system := range []string{"/proc", "/sys", "/dev", "/etc/hosts", "/etc/hostname", "/etc/resolv.conf"} {
		if mountRelation(cleaned, system) != "outside" {
			return fmt.Errorf("checkout target overlaps Docker-managed system paths")
		}
	}
	for _, m := range mounts {
		rel := mountRelation(m.Destination, cleaned)
		switch rel {
		case "ancestor":
			return fmt.Errorf("mount ancestor overlaps configured checkout target")
		case "equal":
			if m.Type != "bind" || m.SourceState != "known" || m.Role == "git_metadata" {
				return fmt.Errorf("root mount contradicts configured checkout identity")
			}
			if requireExactRoot {
				if m.CanonicalSource != owner {
					return fmt.Errorf("root mount contradicts configured checkout identity")
				}
			} else if m.GitRoot != owner {
				return fmt.Errorf("root mount contradicts configured checkout identity")
			}
		case "descendant":
			if m.Type == "bind" && (m.SourceState != "known" || m.Role == "git_metadata" || (m.GitRoot != "" && m.GitRoot != owner)) {
				return fmt.Errorf("descendant mount has unresolved or foreign checkout affiliation")
			}
		}
	}
	return nil
}

func (s *reconcileSnapshot) validateBindAffiliation(m reconcileMountEvidence, owner string, otherCheckouts []string) (bool, error) {
	if m.SourceState == "vm_host_service" {
		return false, nil
	}
	if m.SourceState != "known" {
		if m.Role == "auxiliary_unresolved" {
			return false, nil
		}
		return false, fmt.Errorf("unresolved bind mount prevents hold mount-topology proof")
	}
	if m.Role == "git_metadata" {
		return false, nil
	}
	if m.GitCommon == s.scope.Common {
		if m.GitRoot != owner {
			return false, fmt.Errorf("bind mount belongs to foreign checkout of protected repository")
		}
		return true, nil
	}
	for _, other := range otherCheckouts {
		if relatedReconcilePaths(m.CanonicalSource, other) {
			return false, fmt.Errorf("bind mount overlaps foreign protected checkout")
		}
	}
	return relatedReconcilePaths(m.CanonicalSource, owner), nil
}

func topmostDestinations(dests []string) []string {
	unique := make([]string, 0, len(dests))
	seen := map[string]bool{}
	for _, d := range dests {
		c := path.Clean(d)
		if !seen[c] {
			seen[c] = true
			unique = append(unique, c)
		}
	}
	var topmost []string
	for _, d := range unique {
		nested := false
		for _, other := range unique {
			if other != d && mountRelation(other, d) == "ancestor" {
				nested = true
				break
			}
		}
		if !nested {
			topmost = append(topmost, d)
		}
	}
	return topmost
}

// This proof never grants ownership; it only permits preserving a witnessed
// slot in a non-owning hold. Auxiliary uncertainty cannot prove absence.
func (s *reconcileSnapshot) validateHoldTopology(containers []runtimeContainer, owner string) error {
	ids := map[string]bool{}
	for _, c := range containers {
		ids[c.ID] = true
	}
	var otherCheckouts []string
	for _, p := range s.protectedCheckouts() {
		if p != "" && p != owner {
			otherCheckouts = append(otherCheckouts, p)
		}
	}
	byContainer := map[string][]reconcileMountEvidence{}
	for _, g := range s.observations {
		for _, issue := range g.Issues {
			if ids[issue.ContainerID] && issue.Code != "auxiliary_unresolved" {
				return fmt.Errorf("hold topology: %s", issue.Detail)
			}
		}
		for _, m := range g.MountEvidence {
			if ids[m.ContainerID] {
				byContainer[m.ContainerID] = append(byContainer[m.ContainerID], m)
			}
		}
	}
	for _, c := range containers {
		mounts := byContainer[c.ID]
		var target *string
		var ownerDests []string
		hasBind := false
		for _, m := range mounts {
			if target == nil && m.Target != nil {
				target = m.Target
			}
			if m.Type == "bind" {
				hasBind = true
				isOwner, err := s.validateBindAffiliation(m, owner, otherCheckouts)
				if err != nil {
					return err
				}
				if isOwner {
					ownerDests = append(ownerDests, m.Destination)
				}
			}
		}
		if target != nil {
			if err := validateCheckoutDest(*target, mounts, owner, true); err != nil {
				return err
			}
			cleanedTarget := path.Clean(*target)
			var outsideDests []string
			for _, d := range ownerDests {
				if mountRelation(path.Clean(d), cleanedTarget) == "outside" {
					outsideDests = append(outsideDests, d)
				}
			}
			for _, dest := range topmostDestinations(outsideDests) {
				if err := validateCheckoutDest(dest, mounts, owner, false); err != nil {
					return err
				}
			}
			continue
		}
		// Unmanaged container without a configured root target: zero-bind
		// sidecars (e.g. Redis) pass, and subdirectory-bind sidecars (e.g.
		// Tailwind watchers) must satisfy the same overlay/system-path rules on
		// each topmost owner-checkout bind destination.
		if !hasBind {
			continue
		}
		for _, dest := range topmostDestinations(ownerDests) {
			if err := validateCheckoutDest(dest, mounts, owner, false); err != nil {
				return err
			}
		}
	}
	return nil
}
