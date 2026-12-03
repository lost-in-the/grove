package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/lost-in-the/grove/internal/config"
)

// RemoveCheckout holds coordination through verified teardown and Git removal.
// User/config hooks execute before this transaction; raw shell mutations remain
// external actors. Every mutating Git child inherits the transaction lock.
func RemoveCheckout(ctx context.Context, cfg *config.Config, checkout string, remove func(func(*exec.Cmd) error) error) error {
	if !CoordinatedLifecycle(cfg) {
		return remove(nil)
	}
	p := New()
	if err := p.Init(cfg); err != nil {
		return err
	}
	tx, err := beginLifecycle(ctx, cfg)
	if err != nil {
		return err
	}
	defer tx.close()
	p.transaction = tx
	if err := tx.checkRoutingConfiguration(ctx, checkout); err != nil {
		return err
	}
	if err := tx.restore(checkout); err != nil {
		return fmt.Errorf("removal ownership: %w", err)
	}
	plan, err := p.checkoutLifecycle(ctx, checkout)
	if err != nil {
		return fmt.Errorf("removal ownership: %w", err)
	}
	if plan == nil {
		s := newAgentExternalStrategy(cfg)
		services := s.agent.Services
		if len(services) == 0 {
			services = s.ext.Services
		}
		root, err := filepath.EvalSymlinks(checkout)
		if err != nil {
			return err
		}
		for _, service := range services {
			result, err := ResolveRuntime(ctx, root, service, lifecycleMountTarget(s.ext, service))
			if err != nil {
				return err
			}
			if result.State != "missing" {
				return fmt.Errorf("checkout has %s runtime ownership; removal cannot orphan or stop a shared runtime", result.State)
			}
		}
	} else if err := p.stopCheckoutPlan(ctx, tx, plan); err != nil {
		return fmt.Errorf("teardown failed; worktree retained: %w", err)
	}
	if err := remove(func(cmd *exec.Cmd) error { return tx.run(ctx, cmd) }); err != nil {
		return err
	}
	if plan != nil {
		if err := plan.strategy.slots.forgetStoppedCheckout(plan.root); err != nil {
			return fmt.Errorf("worktree removed; stopped intent cleanup failed: %w", err)
		}
	}
	return nil
}

func (sm *SlotManager) forgetStoppedCheckout(root string) error {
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
	if _, _, err := checkoutRecord(records, root); err != nil {
		return err
	}
	kept := make([]SlotInfo, 0, len(records))
	for _, r := range records {
		if r.CheckoutPath == root {
			if r.Slot != 0 {
				return fmt.Errorf("active reservation appeared during removal")
			}
			continue
		}
		kept = append(kept, r)
	}
	return sm.writeCheckoutRecords(f, kept)
}
