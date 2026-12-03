package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/lost-in-the/grove/internal/config"
)

// CoordinatedLifecycle reports whether checkout ownership and pool coordination
// are required. It does not consult shell slot/project exports.
func CoordinatedLifecycle(cfg *config.Config) bool { return buildSlotManager(cfg) != nil }

func (p *Plugin) operationTargets(ctx context.Context, checkout string, services []string, stopped bool) ([]string, error) {
	plan, err := p.checkoutLifecycle(ctx, checkout)
	if err != nil {
		return nil, err
	}
	if plan == nil || plan.slot == 0 {
		return nil, fmt.Errorf("no verified isolated runtime for this checkout; start it with grove up --isolated")
	}
	if !stopped {
		if _, err := p.transaction.routingIdentity(ctx, plan.root, false); err != nil {
			return nil, err
		}
	}
	// Validate shared claims without persisting/adopting metadata for an operation.
	if err := p.transaction.addClaim(plan.root, plan.slot); err != nil {
		return nil, err
	}
	configured := plan.strategy.agent.Services
	if len(configured) == 0 {
		configured = plan.strategy.ext.Services
	}
	if len(services) == 0 {
		services = configured
	}
	var ids []string
	seen := map[string]bool{}
	for _, service := range services {
		allowed := false
		for _, name := range configured {
			allowed = allowed || name == service
		}
		if !allowed {
			return nil, fmt.Errorf("service %q is not configured for checkout-owned operations", service)
		}
		result, err := ResolveRuntime(ctx, plan.root, service, lifecycleMountTarget(plan.strategy.ext, service))
		if err != nil {
			return nil, err
		}
		if result.State != "running" && (!stopped || result.State != "stopped") {
			return nil, fmt.Errorf("service %s runtime is %s; operation requires verified %s identity", service, result.State, map[bool]string{true: "running or stopped", false: "running"}[stopped])
		}
		if result.Runtime.ComposeProject != plan.strategy.composeProjectName(plan.slot) {
			return nil, fmt.Errorf("service %s belongs to another compose project", service)
		}
		if !seen[result.Runtime.ContainerID] {
			ids = append(ids, result.Runtime.ContainerID)
			seen[result.Runtime.ContainerID] = true
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no configured runtime services")
	}
	return ids, nil
}

func (p *Plugin) LogsCheckout(ctx context.Context, checkout, service string, follow bool) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	if !CoordinatedLifecycle(p.cfg) {
		return p.strategy.Logs(checkout, service, follow)
	}
	ids, err := func() ([]string, error) {
		tx, err := readLifecycle(p.cfg)
		if err != nil {
			return nil, err
		}
		if tx.registry.Pending != nil {
			return nil, fmt.Errorf("pending reconciliation; logs cannot verify stable ownership")
		}
		p.transaction = tx
		defer func() { p.transaction = nil }()
		var services []string
		if service != "" {
			services = []string{service}
		}
		return p.operationTargets(ctx, checkout, services, true)
	}()
	if err != nil {
		return err
	}
	if follow && len(ids) > 1 {
		return fmt.Errorf("select one service when following checkout logs")
	}
	// Following logs holds no lifecycle lock. Immutable IDs cannot retarget another
	// checkout after a teardown/reallocation; Docker reports the old ID as gone.
	for _, id := range ids {
		args := []string{"logs"}
		if follow {
			args = append(args, "--follow")
		}
		args = append(args, id)
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	return nil
}

func (p *Plugin) RestartCheckout(ctx context.Context, checkout string, services []string) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	if !CoordinatedLifecycle(p.cfg) {
		if len(services) == 0 {
			return p.strategy.Restart(checkout, "")
		}
		for _, service := range services {
			if err := p.strategy.Restart(checkout, service); err != nil {
				return err
			}
		}
		return nil
	}
	tx, err := beginLifecycle(ctx, p.cfg)
	if err != nil {
		return err
	}
	defer tx.close()
	p.transaction = tx
	defer func() { p.transaction = nil }()
	ids, err := p.operationTargets(ctx, checkout, services, false)
	if err != nil {
		return err
	}
	cmd := exec.Command("docker", append([]string{"restart"}, ids...)...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return tx.run(ctx, cmd)
}

func (p *Plugin) execCheckout(ctx context.Context, checkout, service, command string, env []string) error {
	tx, err := beginLifecycle(ctx, p.cfg)
	if err != nil {
		return err
	}
	defer tx.close()
	p.transaction = tx
	defer func() { p.transaction = nil }()
	ids, err := p.operationTargets(ctx, checkout, []string{service}, false)
	if err != nil {
		return err
	}
	args := append([]string{"exec", "-i"}, dockerEnvArgs(env)...)
	args = append(args, ids[0], "bash", "-cil", command)
	cmd := exec.Command("docker", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return tx.run(ctx, cmd)
}
