package docker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lost-in-the/grove/internal/cmdexec"
)

// enrollLegacy changes metadata only. The lifecycle lock is already held; keep
// the ledger lock through diagnosis and persistence so its records cannot move.
func (tx *lifecycleTransaction) enrollLegacy(ctx context.Context, checkout string) error {
	sm := buildSlotManager(tx.cfg)
	if _, err := os.Stat(sm.slotsFile); os.IsNotExist(err) {
		return nil
	}
	f, err := sm.openLocked()
	if err != nil {
		return err
	}
	defer sm.closeUnlocked(f)
	records, err := sm.readCheckoutRecordsFrom(f)
	if err != nil {
		return err
	}
	records = tx.recoverEnrollmentIntents(records)
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return err
	}
	if _, _, err := checkoutRecord(records, root); err != nil {
		return err
	}
	legacy := false
	for _, r := range records {
		legacy = legacy || (r.Slot > 0 && r.CheckoutPath == "")
	}
	if !legacy {
		return nil
	}
	roots, err := enrollmentWorktrees(ctx, checkout)
	if err != nil {
		return err
	}
	common, err := enrollmentGitPath(ctx, checkout, "--git-common-dir")
	if err != nil {
		return err
	}
	strategy := newAgentExternalStrategy(tx.cfg)
	var containers []runtimeContainer
	inspected := false
	planned := *tx
	planned.registry.Claims = append([]lifecycleClaim(nil), tx.registry.Claims...)
	for i, r := range records {
		if r.Slot == 0 {
			continue
		}
		if r.CheckoutPath != "" {
			canonical, err := canonicalFuturePath(r.CheckoutPath)
			if err != nil || canonical != r.CheckoutPath {
				return fmt.Errorf("cannot enroll slot %d: reservation path is not canonical", r.Slot)
			}
			if err := planned.addClaim(r.CheckoutPath, r.Slot); err != nil {
				return fmt.Errorf("cannot enroll slot %d: %w", r.Slot, err)
			}
			continue
		}
		candidate, err := legacyWorktree(r, roots)
		if err != nil {
			return legacyEnrollmentError(r, err)
		}
		actualRoot, rootErr := enrollmentGitPath(ctx, candidate, "--show-toplevel")
		actualCommon, commonErr := enrollmentGitPath(ctx, candidate, "--git-common-dir")
		if rootErr != nil || commonErr != nil || actualRoot != candidate || actualCommon != common {
			return legacyEnrollmentError(r, fmt.Errorf("registered checkout has a different or unreadable Git repository identity; inspect its Git metadata"))
		}
		recovered := false
		for _, claim := range tx.registry.Claims {
			if claim.Pool == tx.pool && claim.Ledger == tx.ledger && claim.Slot == r.Slot && claim.Project == strategy.composeProjectName(r.Slot) && claim.Checkout == candidate {
				recovered = true // prior verified enrollment interrupted before the local write
			}
		}
		if !recovered {
			if !inspected {
				containers, err = inspectRuntimeContainers(ctx, "label=com.docker.compose.project")
				if err != nil {
					return legacyEnrollmentError(r, err)
				}
				inspected = true
			}
			candidate, err = verifyLegacyEnrollment(ctx, r, roots, containers, strategy)
			if err != nil {
				return legacyEnrollmentError(r, err)
			}
		}
		if err := planned.addClaim(candidate, r.Slot); err != nil {
			return legacyEnrollmentError(r, err)
		}
		records[i].CheckoutPath = candidate
	}
	// Validate the whole batch before either file changes. Persist shared claims
	// first; retries can recover every local write from these exact identities.
	if err := planned.save(); err != nil {
		return fmt.Errorf("save legacy enrollment claims: %w", err)
	}
	tx.registry = planned.registry
	if err := sm.writeCheckoutRecords(f, records); err != nil {
		return fmt.Errorf("save legacy enrollment metadata: %w; shared claims retained, retry startup", err)
	}
	return nil
}

// The intent sidecar is written before the active ledger. After interruption it
// can duplicate a still-legacy active record. Only its exact durable claim may
// prove that the sidecar belongs to that record; a basename match alone cannot.
func (tx *lifecycleTransaction) recoverEnrollmentIntents(records []SlotInfo) []SlotInfo {
	result := make([]SlotInfo, 0, len(records))
	for _, intent := range records {
		superseded := false
		matches := 0
		for _, record := range records {
			if record.Worktree == intent.Worktree {
				matches++
			}
		}
		if matches == 2 && intent.Slot == 0 && filepath.Base(intent.CheckoutPath) == intent.Worktree {
			for _, active := range records {
				if active.Slot <= 0 || active.CheckoutPath != "" || active.Worktree != intent.Worktree {
					continue
				}
				for _, c := range tx.registry.Claims {
					if c.Pool == tx.pool && c.Ledger == tx.ledger && c.Slot == active.Slot && c.Project == AgentComposeProjectName(tx.cfg, active.Slot) && c.Checkout == intent.CheckoutPath {
						superseded = true
					}
				}
			}
		}
		if !superseded {
			result = append(result, intent)
		}
	}
	return result
}

func legacyEnrollmentError(r SlotInfo, err error) error {
	return fmt.Errorf("cannot enroll legacy slot %d (%s): %w; reservation retained, reconcile the reported worktree/runtime or configuration before retrying startup", r.Slot, r.Worktree, err)
}

func enrollmentWorktrees(ctx context.Context, checkout string) (map[string][]string, error) {
	out, err := cmdexec.Output(ctx, "git", []string{"-C", checkout, "worktree", "list", "--porcelain", "-z"}, "", cmdexec.GitLocal)
	if err != nil {
		return nil, fmt.Errorf("list Git worktrees for legacy enrollment: %w", err)
	}
	roots := map[string][]string{}
	for _, field := range strings.Split(string(out), "\x00") {
		if !strings.HasPrefix(field, "worktree ") {
			continue
		}
		root, err := filepath.EvalSymlinks(strings.TrimPrefix(field, "worktree "))
		if err != nil {
			continue
		} // a missing/prunable checkout cannot establish ownership
		roots[filepath.Base(root)] = append(roots[filepath.Base(root)], root)
	}
	return roots, nil
}

func legacyWorktree(r SlotInfo, roots map[string][]string) (string, error) {
	candidates := roots[r.Worktree]
	if len(candidates) != 1 {
		return "", fmt.Errorf("expected one existing registered Git worktree named %q, found %d; inspect git worktree list --porcelain", r.Worktree, len(candidates))
	}
	return candidates[0], nil
}

func verifyLegacyEnrollment(ctx context.Context, r SlotInfo, roots map[string][]string, containers []runtimeContainer, s *agentExternalStrategy) (string, error) {
	root, err := legacyWorktree(r, roots)
	if err != nil {
		return "", err
	}
	services := s.agent.Services
	if len(services) == 0 {
		services = s.ext.Services
	}
	if len(services) == 0 {
		return "", fmt.Errorf("no configured services to verify")
	}
	expected := s.composeProjectName(r.Slot)
	witnessed := false
	for _, service := range services {
		resolved := resolveContainers(root, service, lifecycleMountTarget(s.ext, service), containers)
		switch resolved.State {
		case "ambiguous", "unknown":
			return "", fmt.Errorf("service %s has %s checkout ownership; inspect grove resolve --json --service %s from the recorded checkout", service, resolved.State, service)
		}
		if resolved.Runtime == nil {
			continue
		}
		if resolved.Runtime.ComposeProject != expected {
			return "", fmt.Errorf("service %s belongs to compose project %q, expected %q", service, resolved.Runtime.ComposeProject, expected)
		}
		witnessed = true
	}
	if !witnessed {
		return "", fmt.Errorf("no verified runtime bind for the recorded checkout in %q; missing containers or mismatched mounts cannot establish legacy ownership", expected)
	}
	var project []runtimeContainer
	for _, c := range containers {
		if c.Config.Labels["com.docker.compose.project"] == expected {
			project = append(project, c)
		}
	}
	if err := validateCheckoutProject(ctx, project, root, s); err != nil {
		return "", err
	}
	return root, nil
}

func enrollmentGitPath(ctx context.Context, dir, flag string) (string, error) {
	out, err := cmdexec.Output(ctx, "git", []string{"-C", dir, "rev-parse", flag}, "", cmdexec.GitLocal)
	if err != nil {
		return "", fmt.Errorf("verify Git checkout for legacy enrollment: %w", err)
	}
	value := strings.TrimSuffix(string(out), "\n")
	if !filepath.IsAbs(value) {
		value = filepath.Join(dir, value)
	}
	return filepath.EvalSymlinks(value)
}
