//go:build !windows

package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestReconcileExplicitUnmanagedRoot(t *testing.T) {
	for _, scenario := range []string{"valid", "unused", "global-only", "nonblocking", "subtree", "foreign", "unresolved", "overlay", "no-managed-owner"} {
		t.Run(scenario, func(t *testing.T) {
			f := newReconciliationFixture(t)
			owner := f.worktree(t, "actual")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			cfgPath := filepath.Join(f.repo, ".grove", "config.toml")
			cfg, _ := os.ReadFile(cfgPath)
			before, e := captureReconciliation(context.Background(), f.repo)
			if e != nil {
				t.Fatal(e)
			}
			membership := func(s *reconcileSnapshot) string {
				b, _ := json.Marshal([][]string{s.cfg.Plugins.Docker.External.Services, s.cfg.Plugins.Docker.External.Agent.Services})
				return string(b)
			}
			target := "/app"
			if scenario == "unused" {
				target = "/unused"
			}
			addition := "mount_dests = { helper = \"" + target + "\" }\n"
			if scenario == "global-only" {
				addition = ""
			}
			if scenario == "nonblocking" {
				addition = "non_blocking_services = [\"helper\"]\n"
			}
			testhelper.WriteFile(t, cfgPath, strings.Replace(string(cfg), "env_var =", addition+"env_var =", 1))
			app := f.container("historical-agent-1", owner, "app-id", true)
			helper := f.container("historical-agent-1", owner, "helper-id", false)
			helper.Config.Labels["com.docker.compose.service"] = "helper"
			helper.Mounts = append(helper.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux/agent"})
			switch scenario {
			case "subtree":
				helper.Mounts[0].Source = filepath.Join(owner, "app")
			case "foreign":
				helper.Mounts[0].Source = f.worktree(t, "foreign")
			case "unresolved":
				helper.Mounts[0].Source = filepath.Join(t.TempDir(), "missing")
			case "overlay":
				helper.Mounts[1].Destination = "/app/cache"
			}
			cs := []runtimeContainer{app, helper}
			if scenario == "no-managed-owner" {
				cs = []runtimeContainer{helper}
			}
			f.containers(t, cs...)
			after, e := captureReconciliation(context.Background(), f.repo)
			if e != nil {
				t.Fatal(e)
			}
			if membership(before) != membership(after) {
				t.Fatal("lifecycle membership changed")
			}
			defaultResult := resolveContainers(owner, "helper", "/app", cs)
			mappedResult := resolveContainers(owner, "helper", lifecycleMountTarget(after.cfg.Plugins.Docker.External, "helper"), cs)
			if target == "/app" {
				a, _ := json.Marshal(defaultResult)
				b, _ := json.Marshal(mappedResult)
				if string(a) != string(b) {
					t.Fatal("default /app resolve changed")
				}
			}
			p := f.diagnose(t)
			if scenario == "valid" {
				actionKind(t, p, "hold_conflict")
			} else if len(p.Actions) != 0 {
				t.Fatalf("unsafe %s accepted", scenario)
			}
		})
	}
}

func TestReconcileExplicitRootChangedPlan(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(map[bool]string{false: "fresh", true: "pending"}[pending], func(t *testing.T) {
			f := newReconciliationFixture(t)
			owner := f.worktree(t, "actual")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			cfgPath := filepath.Join(f.repo, ".grove", "config.toml")
			cfg, _ := os.ReadFile(cfgPath)
			mapped := strings.Replace(string(cfg), "env_var =", "mount_dests = { helper = \"/app\" }\nenv_var =", 1)
			testhelper.WriteFile(t, cfgPath, mapped)
			c := f.container("historical-agent-1", owner, "helper", true)
			c.Config.Labels["com.docker.compose.service"] = "helper"
			c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"})
			f.containers(t, f.container("historical-agent-1", owner, "app", true), c)
			p := f.diagnose(t)
			a := actionKind(t, p, "hold_conflict")
			if pending {
				_, e := applyReconciliation(context.Background(), f.repo, p, []string{a.ID}, func(at string) error {
					if at == "pending" {
						return os.ErrClosed
					}
					return nil
				})
				if e == nil {
					t.Fatal("missing interruption")
				}
			}
			testhelper.WriteFile(t, cfgPath, strings.Replace(mapped, `helper = "/app"`, `helper = "/unused"`, 1))
			ledger, _ := os.ReadFile(f.ledger)
			reg := filepath.Join(os.Getenv("HOME"), ".config/grove/lifecycle/claims.json")
			registry, _ := os.ReadFile(reg)
			if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID}); e == nil {
				t.Fatal("changed root target accepted")
			}
			after, _ := os.ReadFile(f.ledger)
			afterReg, _ := os.ReadFile(reg)
			if string(ledger) != string(after) || string(registry) != string(afterReg) {
				t.Fatal("protection changed")
			}
		})
	}
}
