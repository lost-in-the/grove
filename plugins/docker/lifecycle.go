package docker

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/lost-in-the/grove/internal/config"
)

type checkoutLifecycle struct {
	strategy   *agentExternalStrategy
	root       string
	slot       int
	expected   int
	containers int
	known      bool
}

// UpCheckout resumes known isolated intent without requiring shell exports.
// With no isolated evidence it retains the existing shared/local startup behavior.
func (p *Plugin) UpCheckout(ctx context.Context, checkout string, detach bool) error {
	tx, err := beginLifecycle(ctx, p.cfg)
	if err != nil {
		return err
	}
	defer tx.close()
	p.transaction = tx
	defer func() { p.transaction = nil }()
	if tx != nil {
		if err := tx.checkRoutingConfiguration(ctx, checkout); err != nil {
			return err
		}
		if err := tx.enrollLegacy(ctx, checkout); err != nil {
			return err
		}
		if err := tx.restore(checkout); err != nil {
			return err
		}
	}

	plan, err := p.checkoutLifecycle(ctx, checkout)
	if err != nil {
		return err
	}
	if p.resumeOnly && (plan == nil || (plan.slot == 0 && !plan.known)) {
		return fmt.Errorf("no existing isolated runtime or intent; run grove up --isolated for first allocation")
	}
	if plan == nil {
		if tx != nil && !detach {
			return fmt.Errorf("coordinated lifecycle requires detached startup")
		}
		if namedRouting(p.cfg) != nil {
			identity, err := CheckoutIdentity(ctx, p.cfg, checkout)
			if err != nil {
				return err
			}
			if !identity.Checkout.IsMain {
				return fmt.Errorf("named linked checkout requires grove up --isolated for first startup; shared fallback refused")
			}
			external, ok := p.strategy.(*externalStrategy)
			if !ok {
				return fmt.Errorf("named shared main requires external Compose strategy")
			}
			external.routing = &identity
			if err := tx.reserveSharedRoot(identity); err != nil {
				return err
			}
		}
		return p.Up(checkout, detach)
	}
	if !detach {
		return fmt.Errorf("coordinated isolated startup requires --detach; follow logs after startup")
	}
	identity, err := tx.routingIdentity(ctx, plan.root, true)
	if err != nil {
		return err
	}
	plan.strategy.routing = identity
	if plan.slot > 0 {
		if err := tx.claim(plan.root, plan.slot); err != nil {
			return err
		}
	}
	if err := plan.strategy.slots.rememberCheckout(plan.root, plan.expected, plan.slot); err != nil {
		return err
	}
	plan.strategy.lifecyclePath = plan.root
	plan.strategy.lifecycleSlot = plan.slot
	plan.strategy.transaction = tx
	plan.strategy.lifecycleContext = ctx
	p.strategy = plan.strategy
	return p.Up(plan.root, detach)
}

// DownCheckout refuses shared fallback in an isolated-capable project. A stopped
// intent is an idempotent no-op, and failed teardown retains its reservation.
func (p *Plugin) DownCheckout(ctx context.Context, checkout string) error {
	tx, err := beginLifecycle(ctx, p.cfg)
	if err != nil {
		return err
	}
	defer tx.close()
	p.transaction = tx
	defer func() { p.transaction = nil }()
	if tx != nil {
		if err := tx.checkRoutingConfiguration(ctx, checkout); err != nil {
			return err
		}
		if err := tx.restore(checkout); err != nil {
			return err
		}
	}

	plan, err := p.checkoutLifecycle(ctx, checkout)
	if err != nil {
		return err
	}
	if plan == nil {
		if buildSlotManager(p.cfg) != nil {
			return fmt.Errorf("no verified isolated ownership for this checkout; shared stack was not stopped")
		}
		return p.Down(checkout)
	}
	return p.stopCheckoutPlan(ctx, tx, plan)
}

func (p *Plugin) stopCheckoutPlan(ctx context.Context, tx *lifecycleTransaction, plan *checkoutLifecycle) error {
	identity, err := tx.routingIdentity(ctx, plan.root, false)
	if err != nil {
		return err
	}
	plan.strategy.routing = identity
	if plan.slot == 0 {
		return nil
	}
	s := plan.strategy
	if err := tx.claim(plan.root, plan.slot); err != nil {
		return err
	}
	// Persist verified recovery before mutation so retries keep the same intent.
	if err := s.slots.rememberCheckout(plan.root, plan.expected, plan.slot); err != nil {
		return err
	}
	if plan.containers > 0 {
		cmd := agentComposeCommand(s.composePath(), s.resolveTemplatePaths(), s.composeProjectName(plan.slot), s.agentEnv(plan.root, plan.slot), "down")
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := tx.run(ctx, cmd); err != nil {
			return fmt.Errorf("failed to stop checkout stack: %w", err)
		}
		remaining, err := inspectRuntimeContainers(ctx, "label=com.docker.compose.project="+s.composeProjectName(plan.slot))
		if err != nil {
			return err
		}
		if len(remaining) > 0 {
			return fmt.Errorf("checkout stack still has containers; reservation retained")
		}
	}
	if err := s.slots.rememberCheckout(plan.root, plan.slot, 0); err != nil {
		return err
	}
	return tx.release(plan.root, plan.slot)
}

func (p *Plugin) checkoutLifecycle(ctx context.Context, checkout string) (*checkoutLifecycle, error) {
	sm := buildSlotManager(p.cfg)
	if sm == nil {
		return nil, nil
	}
	if p.strategy == nil {
		return nil, fmt.Errorf("docker plugin not initialized")
	}
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return nil, err
	}
	records, err := sm.readCheckoutRecords()
	if err != nil {
		return nil, fmt.Errorf("read checkout reservations: %w", err)
	}
	record, known, err := checkoutRecord(records, root)
	if err != nil {
		return nil, err
	}
	// A durable named-startup claim also remembers isolated intent when a process
	// died before writing its first local slot reservation. It is not ownership
	// evidence: the runtime and namespace checks below still apply in full.
	if !known && p.transaction != nil {
		for _, c := range p.transaction.routes.Claims {
			if c.Checkout == root {
				known = true
				record = SlotInfo{CheckoutPath: root}
			}
		}
	}
	s := newAgentExternalStrategy(p.cfg)
	observed := 0
	sharedRuntime := false
	services := s.agent.Services
	if len(services) == 0 {
		services = s.ext.Services
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("cannot verify lifecycle ownership without configured services")
	}
	for _, service := range services {
		target := lifecycleMountTarget(s.ext, service)
		if !path.IsAbs(target) || path.Clean(target) != target {
			return nil, fmt.Errorf("container mount target must be a clean absolute path")
		}
		resolved, err := ResolveRuntime(ctx, root, service, target)
		if err != nil {
			return nil, err
		}
		switch resolved.State {
		case "unknown", "ambiguous":
			return nil, fmt.Errorf("%s runtime ownership is %s", service, resolved.State)
		}
		if resolved.Runtime == nil {
			continue
		}
		project := resolved.Runtime.ComposeProject
		slot, agent := parseAgentSlot(project)
		if !agent {
			sharedRuntime = true
			continue
		} // A shared runtime is not isolated evidence.
		if project != s.composeProjectName(slot) {
			return nil, fmt.Errorf("checkout runtime belongs to another compose namespace")
		}
		if observed != 0 && observed != slot {
			return nil, fmt.Errorf("checkout has multiple isolated projects")
		}
		observed = slot
	}
	if known && record.CheckoutPath == "" && observed == 0 {
		return nil, fmt.Errorf("legacy reservation lacks verified checkout identity")
	}
	if known && record.Slot > 0 && observed > 0 && record.Slot != observed {
		return nil, fmt.Errorf("runtime and reservation disagree on slot")
	}
	occupants, err := stackOccupants(s.composePath(), s.agent.TemplatePath)
	if err != nil {
		return nil, fmt.Errorf("verify stack occupancy: %w", err)
	}
	for number, occupant := range occupants {
		if occupant.Project != s.composeProjectName(number) || number == observed || (known && number == record.Slot) {
			continue
		}
		accounted := p.transaction != nil && p.transaction.accountsFor(occupant.Project, number)
		for _, other := range records {
			if other.Slot == number && other.CheckoutPath != "" {
				accounted = true
				break
			}
		}
		if !accounted {
			return nil, fmt.Errorf("isolated project has no verified checkout reservation; refusing lifecycle fallback")
		}
	}
	if !known && observed == 0 && !p.forceIsolated && !p.IsIsolated() {
		return nil, nil
	}
	if sharedRuntime {
		return nil, fmt.Errorf("checkout also has a shared runtime; isolated lifecycle ownership is not exclusive")
	}
	slot := record.Slot
	if observed > 0 {
		slot = observed
	}
	plan := &checkoutLifecycle{strategy: s, root: root, slot: slot, expected: record.Slot, known: known}
	if slot == 0 {
		return plan, nil
	}
	if occ, ok := occupants[slot]; ok && occ.Project != s.composeProjectName(slot) {
		return nil, fmt.Errorf("reserved slot belongs to another compose project")
	}
	containers, err := inspectRuntimeContainers(ctx, "label=com.docker.compose.project="+s.composeProjectName(slot))
	if err != nil {
		return nil, err
	}
	if err := validateCheckoutProject(ctx, containers, root, s); err != nil {
		return nil, err
	}
	plan.containers = len(containers)
	return plan, nil
}

func checkoutRecord(records []SlotInfo, root string) (SlotInfo, bool, error) {
	var found SlotInfo
	known := false
	used := map[int]bool{}
	names := map[string]bool{}
	paths := map[string]bool{}
	for _, r := range records {
		if r.Worktree == "" || (r.Slot == 0 && r.CheckoutPath == "") ||
			(r.CheckoutPath != "" && (!filepath.IsAbs(r.CheckoutPath) || filepath.Base(r.CheckoutPath) != r.Worktree || paths[r.CheckoutPath])) ||
			r.Slot < 0 || (r.Slot > 0 && used[r.Slot]) || names[r.Worktree] {
			return found, false, fmt.Errorf("ambiguous slot ledger")
		}
		used[r.Slot] = true
		if r.CheckoutPath != "" {
			paths[r.CheckoutPath] = true
		}
		names[r.Worktree] = true
		if root == "" {
			continue
		} // validation-only callers have no checkout to select
		if r.Worktree != filepath.Base(root) && r.CheckoutPath != root {
			continue
		}
		if known || (r.CheckoutPath != "" && r.CheckoutPath != root) {
			return found, false, fmt.Errorf("checkout reservation belongs to another path")
		}
		found = r
		known = true
	}
	return found, known, nil
}

func lifecycleMountTarget(ext *config.ExternalComposeConfig, service string) string {
	if target := ext.MountDests[service]; target != "" {
		return target
	}
	return ext.MountDestPath()
}

func isCheckoutSubpath(source, root string) bool {
	rel, err := filepath.Rel(root, source)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
		return false
	}
	return true
}

func validateCheckoutProject(ctx context.Context, containers []runtimeContainer, root string, s *agentExternalStrategy) error {
	allowed := map[string]bool{}
	for _, dir := range []string{s.composePath(), filepath.Dir(s.resolveTemplatePaths()[0])} {
		canonical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return fmt.Errorf("verify compose directory: %w", err)
		}
		allowed[canonical] = true
	}
	for _, c := range containers {
		dir, err := filepath.EvalSymlinks(c.Config.Labels["com.docker.compose.project.working_dir"])
		if err != nil || !allowed[dir] {
			return fmt.Errorf("compose project belongs to an unverified stack directory")
		}
		service := c.Config.Labels["com.docker.compose.service"]
		if service == "" {
			return fmt.Errorf("container has no compose service identity")
		}
		managed := containsString(s.agent.Services, service) || containsString(s.ext.Services, service)
		explicitTarget := s.ext.MountDests[service] != ""
		target := lifecycleMountTarget(s.ext, service)
		if !path.IsAbs(target) || path.Clean(target) != target {
			return fmt.Errorf("container mount target must be a clean absolute path")
		}
		for _, mount := range c.Mounts {
			if mount.Destination != target {
				continue
			}
			source, err := filepath.EvalSymlinks(mount.Source)
			if mount.Type != "bind" || err != nil {
				return fmt.Errorf("compose project mounts another or unverified checkout")
			}
			if source == root {
				continue
			}
			if managed || explicitTarget || !isCheckoutSubpath(source, root) {
				return fmt.Errorf("compose project mounts another or unverified checkout")
			}
			gitRoot, _, err := reconcileGitWitness(ctx, source)
			if err != nil || gitRoot != root {
				return fmt.Errorf("compose project mounts another or unverified checkout")
			}
		}
	}
	return nil
}
