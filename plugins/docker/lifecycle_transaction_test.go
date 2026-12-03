//go:build !windows

package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lost-in-the/grove/internal/config"
)

func TestLifecycleClaimsSurviveInterruptedLocalWrite(t *testing.T) {
	pool := t.TempDir()
	a := newTestAgentConfigWithSlots(t, "sample-a", pool)
	b := newTestAgentConfigWithSlots(t, "sample-b", pool)
	a.Plugins.Docker.External.Agent.TemplatePath = "one/template.yml"
	b.Plugins.Docker.External.Agent.TemplatePath = "two/template.yml"
	for _, dir := range []string{"one", "two"} {
		if err := os.MkdirAll(filepath.Join(pool, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	rootA, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rootB, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := beginLifecycle(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.claim(rootA, 1); err != nil {
		t.Fatal(err)
	}
	first.close() // interruption before project-local ledger write
	second, err := beginLifecycle(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	slot, err := second.allocate(rootB, nil)
	if err != nil || slot != 2 {
		t.Fatalf("failed claim reused: %d %v", slot, err)
	}
	second.close()
	retry, err := beginLifecycle(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	defer retry.close()
	if err := retry.restore(rootA); err != nil {
		t.Fatal(err)
	}
	active, err := ListActiveSlots(a)
	if err != nil || len(active) != 1 || active[0].Slot != 1 || active[0].CheckoutPath != rootA {
		t.Fatalf("restore: %+v %v", active, err)
	}
	if err := retry.release(rootA, 2); err == nil {
		t.Fatal("released changed allocation")
	}
}

func TestLifecyclePoolAliasesAndNamespaceConflict(t *testing.T) {
	root := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "sample", root)
	alias := filepath.Join(t.TempDir(), "pool-alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	cfg.Plugins.Docker.External.Agent.PoolPath = alias
	first, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if first.pool != canonical {
		t.Fatal("pool alias not canonical")
	}
	owner := filepath.Join(canonical, "checkout-a")
	if err := first.claim(owner, 1); err != nil {
		t.Fatal(err)
	}
	first.close()
	cfg.Plugins.Docker.External.Agent.PoolPath = t.TempDir()
	second, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	if err := second.claim(filepath.Join(canonical, "checkout-b"), 1); err == nil {
		t.Fatal("cross-pool compose namespace stolen")
	}
}

func TestLifecycleWaitingCanCancel(t *testing.T) {
	cfg := newTestAgentConfigWithSlots(t, "sample", t.TempDir())
	first, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if second, err := beginLifecycle(ctx, cfg); err == nil {
		second.close()
		t.Fatal("waiting lock ignored cancellation")
	}
}

func TestLifecycleCorruptRegistryFailsClosed(t *testing.T) {
	cfg := newTestAgentConfigWithSlots(t, "sample", t.TempDir())
	first, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	file := first.file
	first.close()
	for _, invalid := range []string{"{", "{}", "null", `{"version":1}`, `{"version":1,"claims":null}`, `{"version":2,"claims":[]}`} {
		if err := os.WriteFile(file, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if second, err := beginLifecycle(context.Background(), cfg); err == nil {
			second.close()
			t.Fatalf("corrupt registry accepted: %s", invalid)
		}
	}
}

func TestLifecycleConflictingRegistryFailsClosed(t *testing.T) {
	cfg := newTestAgentConfigWithSlots(t, "sample", t.TempDir())
	first, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	file := first.file
	pool, ledger := first.pool, first.ledger
	first.close()
	claim := lifecycleClaim{Pool: pool, Slot: 1, Project: "sample-agent-1", Checkout: filepath.Join(pool, "checkout"), Ledger: ledger}
	for _, kind := range []string{"pool-slot", "namespace", "checkout", "noncanonical"} {
		t.Run(kind, func(t *testing.T) {
			other := claim
			other.Checkout = filepath.Join(pool, "other")
			switch kind {
			case "pool-slot":
				other.Project = "other-agent-1"
			case "namespace":
				other.Slot = 2
			case "checkout":
				other = claim
				other.Slot = 2
				other.Project = "sample-agent-2"
			case "noncanonical":
				other.Slot = 2
				other.Project = "sample-agent-2"
				other.Checkout = pool + "/alias/../other"
			}
			data, err := json.Marshal(lifecycleRegistry{Version: 1, Claims: []lifecycleClaim{claim, other}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if tx, err := beginLifecycle(context.Background(), cfg); err == nil {
				tx.close()
				t.Fatal("conflicting registry accepted")
			}
		})
	}
}

func TestLifecyclePoolOverrideCoordinatesDifferentRoots(t *testing.T) {
	pool := t.TempDir()
	a := newTestAgentConfigWithSlots(t, "sample-a", t.TempDir())
	b := newTestAgentConfigWithSlots(t, "sample-b", t.TempDir())
	alias := filepath.Join(t.TempDir(), "pool")
	if err := os.Symlink(pool, alias); err != nil {
		t.Fatal(err)
	}
	a.Plugins.Docker.External.Agent.PoolPath = pool
	b.Plugins.Docker.External.Agent.PoolPath = alias
	for i, cfg := range []*config.Config{a, b} {
		if err := os.MkdirAll(filepath.Dir(buildSlotManager(cfg).slotsFile), 0755); err != nil {
			t.Fatal(err)
		}
		tx, err := beginLifecycle(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		slot, err := tx.allocate(root, nil)
		tx.close()
		if err != nil || slot != i+1 {
			t.Fatalf("shared pool allocation: %d %v", slot, err)
		}
	}
}
