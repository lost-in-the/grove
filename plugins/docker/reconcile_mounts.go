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
func (s *reconcileSnapshot) observeSource(ctx context.Context, source string) reconcileSource {
	result := reconcileSource{State: "unknown", Role: "unknown", Problem: "bind source is missing or unresolved"}
	canonical, err := filepath.EvalSymlinks(source)
	if err != nil {
		if p, ok := absentReconcileSource(source); ok {
			result.Path = p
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
	}
	return result
}

// This proof never grants ownership; it only permits preserving a witnessed
// slot in a non-owning hold. Auxiliary uncertainty cannot prove absence.
func (s *reconcileSnapshot) validateHoldTopology(containers []runtimeContainer, owner string) error {
	ids := map[string]bool{}
	for _, c := range containers {
		ids[c.ID] = true
	}
	for _, g := range s.observations {
		for _, issue := range g.Issues {
			if ids[issue.ContainerID] && issue.Code != "auxiliary_unresolved" {
				return fmt.Errorf("hold topology: %s", issue.Detail)
			}
		}
		for _, m := range g.MountEvidence {
			if !ids[m.ContainerID] {
				continue
			}
			if m.Relation == "unknown" {
				return fmt.Errorf("unknown service/target prevents hold mount-topology proof")
			}
			if m.Relation == "ancestor" {
				return fmt.Errorf("mount ancestor overlaps configured checkout target")
			}
			if m.Relation == "equal" {
				if m.Type != "bind" || m.SourceState != "known" || m.CanonicalSource != owner || m.Role == "git_metadata" {
					return fmt.Errorf("root mount contradicts configured checkout identity")
				}
			}
			if m.Relation == "descendant" {
				if m.Type == "bind" && (m.SourceState != "known" || m.Role == "git_metadata" || m.GitRoot != "" && m.GitRoot != owner) {
					return fmt.Errorf("descendant mount has unresolved or foreign checkout affiliation")
				}
			}
			// Docker-managed system mount channels are not checkout identity targets.
			if m.Target != nil {
				for _, system := range []string{"/proc", "/sys", "/dev", "/etc/hosts", "/etc/hostname", "/etc/resolv.conf"} {
					if mountRelation(path.Clean(*m.Target), system) != "outside" {
						return fmt.Errorf("checkout target overlaps Docker-managed system paths")
					}
				}
			}
		}
	}
	return nil
}
