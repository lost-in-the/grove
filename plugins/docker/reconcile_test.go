//go:build !windows

package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestReconcileSelectionDoesNotReleaseRetryClaims(t *testing.T) {
	p := ReconcilePlan{SchemaVersion: 1, Actions: []ReconcileAction{
		{ID: "orphan", Kind: "retire_intent", Proven: true},
		{ID: "retry", Kind: "release_empty_reservation"},
		{ID: "historical", Kind: "hold_conflict"},
		{ID: "hold", Kind: "retire_hold"},
	}}
	got, err := selectReconcileActions(p, []string{"proven"})
	if err != nil || len(got) != 1 || got[0].ID != "orphan" {
		t.Fatalf("selection: %+v %v", got, err)
	}
	for _, selection := range [][]string{{"tampered"}, {"proven", "retry"}, {"retry", "retry"}} {
		if _, err := selectReconcileActions(p, selection); err == nil {
			t.Fatalf("accepted selection %v", selection)
		}
	}
}

type reconciliationFixture struct{ repo, pool, ledger, inventory string }

func newReconciliationFixture(t *testing.T) reconciliationFixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GROVE_CONFIG", "")
	t.Setenv("GROVE_AGENT_MODE", "")
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	repo := testhelper.SetupRailsFixture(t)
	pool, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, filepath.Join(repo, ".grove", "config.toml"), fmt.Sprintf(`project_name = "sample"
[mux]
backend = "off"
[plugins.docker]
mode = "external"
[plugins.docker.external]
path = %q
env_var = "APP_DIR"
mount_dest = "/app"
services = ["app"]
[plugins.docker.external.agent]
enabled = true
services = ["app"]
max_slots = 5
template_path = "stacks/template.yml"
`, pool))
	testhelper.WriteFile(t, filepath.Join(pool, "stacks", "template.yml"), "services: {}\n")
	ledger := filepath.Join(pool, "stacks", ".slots.json")
	testhelper.WriteFile(t, ledger, "[]")
	testhelper.WriteFile(t, ledger+".intents", "[]")
	fake := t.TempDir()
	inventory := filepath.Join(fake, "inventory")
	testhelper.WriteFile(t, inventory, "[]")
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), `#!/bin/sh
case "$1" in
 ps) if [ "$FAIL_QUERY" = 1 ]; then exit 1; fi; cat "$RECONCILE_IDS";;
 inspect) cat "$RECONCILE_INVENTORY";;
 *) exit 1;;
esac
`)
	if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, inventory+".ids", "")
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RECONCILE_INVENTORY", inventory)
	t.Setenv("RECONCILE_IDS", inventory+".ids")
	return reconciliationFixture{repo, pool, ledger, inventory}
}
func (f reconciliationFixture) records(t *testing.T, active, intents []SlotInfo) {
	t.Helper()
	for i, rs := range [][]SlotInfo{active, intents} {
		if rs == nil {
			rs = []SlotInfo{}
		}
		b, e := json.Marshal(rs)
		if e != nil {
			t.Fatal(e)
		}
		p := f.ledger
		if i == 1 {
			p += ".intents"
		}
		testhelper.WriteFile(t, p, string(b))
	}
}
func (f reconciliationFixture) worktree(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(filepath.Dir(f.repo), name)
	testhelper.RunGit(t, f.repo, "worktree", "add", "-b", name, p)
	p, e := filepath.EvalSymlinks(p)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func (f reconciliationFixture) containers(t *testing.T, cs ...runtimeContainer) {
	t.Helper()
	if cs == nil {
		cs = []runtimeContainer{}
	}
	// Model actual inspect structures, including mount channels absent from Mounts.
	objects := make([]map[string]any, 0, len(cs))
	for _, c := range cs {
		data, _ := json.Marshal(c)
		var object map[string]any
		_ = json.Unmarshal(data, &object)
		if c.Mounts == nil {
			object["Mounts"] = []any{}
		}
		object["Config"].(map[string]any)["Volumes"] = nil
		object["HostConfig"] = map[string]any{"Tmpfs": nil, "Binds": nil, "Mounts": nil, "VolumesFrom": nil, "MaskedPaths": nil, "ReadonlyPaths": nil, "Devices": nil}
		objects = append(objects, object)
	}
	b, e := json.Marshal(objects)
	if e != nil {
		t.Fatal(e)
	}
	testhelper.WriteFile(t, f.inventory, string(b))
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	testhelper.WriteFile(t, f.inventory+".ids", strings.Join(ids, "\n"))
}
func (f reconciliationFixture) container(project, root, id string, running bool) runtimeContainer {
	c := runtimeContainer{ID: id}
	c.Config.Labels = map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": filepath.Dir(f.ledger)}
	c.Mounts = []runtimeMount{{Type: "bind", Source: root, Destination: "/app"}}
	c.State.Running = running
	c.State.Status = "exited"
	if running {
		c.State.Status = "running"
	}
	return c
}
func (f reconciliationFixture) diagnose(t *testing.T) ReconcilePlan {
	t.Helper()
	p, e := DiagnoseReconciliation(context.Background(), f.repo)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func actionKind(t *testing.T, p ReconcilePlan, kind string) ReconcileAction {
	t.Helper()
	for _, a := range p.Actions {
		if a.Kind == kind {
			return a
		}
	}
	t.Fatalf("missing %s: %+v", kind, p)
	return ReconcileAction{}
}

func TestReconcileReadOnlyAndProvenBoundary(t *testing.T) {
	f := newReconciliationFixture(t)
	root := f.worktree(t, "retry")
	f.records(t, []SlotInfo{{1, "retry", root}}, nil)
	before, _ := os.ReadFile(f.ledger)
	p := f.diagnose(t)
	a := actionKind(t, p, "release_empty_reservation")
	if a.Proven {
		t.Fatal("retry claim is not stale")
	}
	registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle")
	if _, e := os.Stat(registry); !os.IsNotExist(e) {
		t.Fatal("diagnosis created lifecycle directory")
	}
	result, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"})
	if e != nil || result.State != "nothing_selected" {
		t.Fatalf("%+v %v", result, e)
	}
	after, _ := os.ReadFile(f.ledger)
	if !bytes.Equal(before, after) {
		t.Fatal("proven released retry reservation")
	}
	if _, statErr := os.Stat(filepath.Join(registry, "claims.json")); !os.IsNotExist(statErr) {
		t.Fatal("no-op upgraded registry")
	}
	result, e = ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID})
	if e != nil || result.State != "applied" {
		t.Fatalf("%+v %v", result, e)
	}
	afterPlan := f.diagnose(t)
	if len(afterPlan.Evidence.Reservations) != 0 || len(afterPlan.Evidence.Intents) != 1 {
		t.Fatal("individual release lost intent")
	}
}

func TestReconcileHoldsDoNotGrantOwnership(t *testing.T) {
	f := newReconciliationFixture(t)
	one := f.worktree(t, "actual-one")
	two := f.worktree(t, "actual-two")
	retry := f.worktree(t, "retry")
	f.records(t, []SlotInfo{{1, "old-name", ""}, {2, "actual-two", ""}, {3, "retry", retry}}, nil)
	f.containers(t, f.container("sample-agent-1", one, "one", true), f.container("historical-agent-2", two, "two", false))
	p := f.diagnose(t)
	var ids []string
	for _, a := range p.Actions {
		if a.Kind == "hold_conflict" {
			if a.Proven {
				t.Fatal("hold must be selected individually")
			}
			ids = append(ids, a.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("%+v", p)
	}
	if _, e := ApplyReconciliation(context.Background(), f.repo, p, ids); e != nil {
		t.Fatal(e)
	}
	cfg, e := config.LoadFromGroveDir(filepath.Join(f.repo, ".grove"))
	if e != nil {
		t.Fatal(e)
	}
	tx, e := beginLifecycle(context.Background(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.close()
	if len(tx.registry.Holds) != 2 {
		t.Fatal("missing holds")
	}
	if claimErr := tx.addClaim(one, 1); claimErr == nil {
		t.Fatal("hold promoted to ownership")
	}
	if !tx.held(2, "sample-agent-2") || !tx.held(99, "historical-agent-2") {
		t.Fatal("both namespaces must be excluded")
	}
	caller := f.worktree(t, "caller")
	slot, e := tx.allocate(caller, nil)
	if e != nil || slot != 4 {
		t.Fatalf("allocated %d: %v", slot, e)
	}
	tx.close()
	tx.lock = nil
	f.containers(t)
	p = f.diagnose(t)
	var retirement []string
	for _, a := range p.Actions {
		if a.Kind == "retire_hold" {
			if a.Proven {
				t.Fatal("hold retirement is not proven selection")
			}
			retirement = append(retirement, a.ID)
		}
	}
	if len(retirement) != 2 {
		t.Fatal("missing individual retirement")
	}
	if _, e := ApplyReconciliation(context.Background(), f.repo, p, retirement); e != nil {
		t.Fatal(e)
	}
}

func TestReconcileRecoveryAtEveryWriteBoundary(t *testing.T) {
	for _, boundary := range []string{"pending", "intents", "active_truncated", "active_prefix", "active", "committed"} {
		t.Run(boundary, func(t *testing.T) {
			f := newReconciliationFixture(t)
			missing := filepath.Join(filepath.Dir(f.repo), "removed")
			f.records(t, nil, []SlotInfo{{0, "removed", missing}})
			p := f.diagnose(t)
			_, e := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
				if stage == boundary {
					return fmt.Errorf("interrupted")
				}
				return nil
			})
			if e == nil {
				t.Fatal("missing interruption")
			}
			diagnosed := f.diagnose(t)
			cfg, e := config.LoadFromGroveDir(filepath.Join(f.repo, ".grove"))
			if e != nil {
				t.Fatal(e)
			}
			if boundary != "committed" {
				if diagnosed.Pending == nil {
					t.Fatal("lost pending guard")
				}
				if tx, beginErr := beginLifecycle(context.Background(), cfg); beginErr == nil {
					tx.close()
					t.Fatal("mutation ignored pending reconciliation")
				}
				if _, applyErr := ApplyReconciliation(context.Background(), f.repo, p, []string{p.Actions[0].ID}); applyErr == nil {
					t.Fatal("changed selection resumed pending transaction")
				}
			}
			result, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"})
			if e != nil {
				t.Fatal(e)
			}
			if boundary == "committed" && result.State != "already_applied" {
				t.Fatal(result)
			}
			result, e = ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"})
			if e != nil || result.State != "already_applied" {
				t.Fatalf("idempotence: %+v %v", result, e)
			}
			if len(f.diagnose(t).Evidence.Intents) != 0 {
				t.Fatal("intent not retired")
			}
		})
	}
}

func TestReconcileRejectsChangedEvidenceAndTampering(t *testing.T) {
	for _, change := range []string{"git", "config", "runtime", "tamper-action", "tamper-scope", "corrupt-unrelated", "daemon"} {
		t.Run(change, func(t *testing.T) {
			f := newReconciliationFixture(t)
			missing := filepath.Join(filepath.Dir(f.repo), "removed")
			f.records(t, nil, []SlotInfo{{0, "removed", missing}})
			p := f.diagnose(t)
			before, _ := os.ReadFile(f.ledger + ".intents")
			switch change {
			case "git":
				f.worktree(t, "new-checkout")
			case "config":
				file := filepath.Join(f.repo, ".grove", "config.toml")
				b, _ := os.ReadFile(file)
				testhelper.WriteFile(t, file, string(b)+"\n# changed\n")
			case "runtime":
				f.containers(t, f.container("sentinel", f.repo, "sentinel", true))
			case "tamper-action":
				p.Actions[0].Kind = "release_empty_reservation"
				p.ID = ""
				p.ID = reconcileHash(p)
			case "tamper-scope":
				p.Scope.Ledger = filepath.Join(t.TempDir(), "not-authorized")
				p.ID = ""
				p.ID = reconcileHash(p)
			case "corrupt-unrelated":
				testhelper.WriteFile(t, filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json"), `{"version":1,"claims":[{}]}`)
			case "daemon":
				t.Setenv("FAIL_QUERY", "1")
			}
			if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); e == nil {
				t.Fatal("accepted changed plan")
			}
			after, _ := os.ReadFile(f.ledger + ".intents")
			if !bytes.Equal(before, after) {
				t.Fatal("refused plan changed metadata")
			}
		})
	}
}
func TestReconcilePendingChangedSafetyRetainsProtection(t *testing.T) {
	f := newReconciliationFixture(t)
	missing := filepath.Join(filepath.Dir(f.repo), "removed")
	f.records(t, nil, []SlotInfo{{0, "removed", missing}})
	p := f.diagnose(t)
	_, e := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
		if stage == "intents" {
			return fmt.Errorf("interrupted")
		}
		return nil
	})
	if e == nil {
		t.Fatal("expected interruption")
	}
	registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
	before, _ := os.ReadFile(registry)
	f.containers(t, f.container("sentinel", f.repo, "sentinel", true))
	if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); e == nil || !strings.Contains(e.Error(), "safety evidence changed") {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(registry)
	if !bytes.Equal(before, after) {
		t.Fatal("changed safety discarded pending protection")
	}
	f.containers(t)
	if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); e != nil {
		t.Fatal(e)
	}
}

func TestReconcileRelevanceAndDisjointChurn(t *testing.T) {
	f := newReconciliationFixture(t)
	missing := filepath.Join(filepath.Dir(f.repo), "removed")
	f.records(t, nil, []SlotInfo{{0, "removed", missing}})
	other := testhelper.SetupRailsFixture(t)
	c := f.container("independent", other, "unrelated-one", false)
	delete(c.Config.Labels, "com.docker.compose.project.working_dir")
	delete(c.Config.Labels, "com.docker.compose.service")
	f.containers(t, c)
	// A supplied Git location override cannot rewrite either witness identity.
	t.Setenv("GIT_DIR", filepath.Join(f.repo, ".git"))
	t.Setenv("GIT_WORK_TREE", f.repo)
	t.Setenv("GIT_COMMON_DIR", filepath.Join(f.repo, ".git"))
	p := f.diagnose(t)
	if len(p.Actions) != 1 || len(p.Evidence.Runtimes) != 0 {
		t.Fatal("independent incomplete group was not proved disjoint")
	}
	c.ID = "unrelated-two"
	c.State.Restarting = true
	f.containers(t, c)
	next := f.diagnose(t)
	if p.ID != next.ID {
		t.Fatal("proved disjoint churn invalidated plan")
	}
	_, e := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
		if stage == "pending" {
			return fmt.Errorf("interrupted")
		}
		return nil
	})
	if e == nil {
		t.Fatal("no interruption")
	}
	c.ID = "unrelated-three"
	f.containers(t, c)
	if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); e != nil {
		t.Fatal(e)
	}
}

func TestReconcileFormerDisjointEvidenceInvalidatesPlans(t *testing.T) {
	for _, pending := range []bool{false, true} {
		for _, change := range []string{"bind", "namespace", "git-identity", "new-member"} {
			t.Run(fmt.Sprintf("pending=%v/%s", pending, change), func(t *testing.T) {
				f := newReconciliationFixture(t)
				missing := filepath.Join(filepath.Dir(f.repo), "removed")
				f.records(t, nil, []SlotInfo{{0, "removed", missing}})
				other := testhelper.SetupRailsFixture(t)
				c := f.container("independent", other, "one", false)
				delete(c.Config.Labels, "com.docker.compose.project.working_dir")
				f.containers(t, c)
				p := f.diagnose(t)
				if pending {
					_, e := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
						if stage == "intents" {
							return fmt.Errorf("interrupted")
						}
						return nil
					})
					if e == nil {
						t.Fatal("no interruption")
					}
				}
				registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
				before, _ := os.ReadFile(registry)
				switch change {
				case "bind":
					c.Mounts[0].Source = f.repo
					f.containers(t, c)
				case "namespace":
					c.Config.Labels["com.docker.compose.project"] = "sample-agent-1"
					f.containers(t, c)
				case "git-identity":
					if e := os.Rename(filepath.Join(other, ".git"), filepath.Join(other, "saved-git")); e != nil {
						t.Fatal(e)
					}
					testhelper.WriteFile(t, filepath.Join(other, ".git"), "gitdir: "+filepath.Join(f.repo, ".git")+"\n")
				case "new-member":
					second := c
					second.ID = "two"
					second.Mounts = []runtimeMount{{Type: "bind", Source: f.repo, Destination: "/app"}}
					f.containers(t, c, second)
				}
				if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); e == nil {
					t.Fatal("changed relevance accepted")
				}
				after, _ := os.ReadFile(registry)
				if !bytes.Equal(before, after) {
					t.Fatal("changed relevance discarded protection")
				}
			})
		}
	}
}

func TestReconcileMissingLabelsRemainOccupancy(t *testing.T) {
	for _, kind := range []string{"namespace", "slot", "bind", "transitional", "malformed", "unresolved", "uninspectable", "linked-alias"} {
		t.Run(kind, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "retry")
			f.records(t, []SlotInfo{{1, "retry", root}}, nil)
			other := testhelper.SetupRailsFixture(t)
			c := f.container("independent", other, "one", false)
			delete(c.Config.Labels, "com.docker.compose.project.working_dir")
			switch kind {
			case "namespace":
				c.Config.Labels["com.docker.compose.project"] = "sample-agent-1"
			case "slot":
				c.Config.Labels["com.docker.compose.project"] = "another-agent-1"
			case "bind":
				c.Mounts[0].Source = root
			case "transitional":
				c.Config.Labels["com.docker.compose.project"] = "sample-agent-1"
				c.State.Restarting = true
			case "malformed":
				c.Mounts[0].Source = "relative"
			case "unresolved":
				c.Mounts[0].Source = filepath.Join(other, "missing")
			case "uninspectable":
				t.Setenv("FAIL_QUERY", "1")
			case "linked-alias":
				alias := filepath.Join(t.TempDir(), "alias")
				if e := os.Symlink(root, alias); e != nil {
					t.Fatal(e)
				}
				c.Mounts[0].Source = alias
			}
			f.containers(t, c)
			p, e := DiagnoseReconciliation(context.Background(), f.repo)
			if e == nil && len(p.Actions) > 0 {
				t.Fatalf("incomplete relevant evidence allowed action: %s", kind)
			}
		})
	}
}

func TestReconcileRelatedBindPreservesReservation(t *testing.T) {
	f := newReconciliationFixture(t)
	root := f.worktree(t, "retry")
	child := filepath.Join(root, "nested")
	if err := os.Mkdir(child, 0755); err != nil {
		t.Fatal(err)
	}
	f.records(t, []SlotInfo{{1, "retry", root}}, nil)
	c := f.container("non-slot-runtime", child, "related", false)
	f.containers(t, c)
	p := f.diagnose(t)
	if len(p.Actions) != 0 || len(p.Blocked) == 0 {
		t.Fatal("related bind allowed reservation release")
	}
}

func TestReconcilePendingConfigGitAndJournalChanges(t *testing.T) {
	for _, change := range []string{"config", "git", "journal"} {
		t.Run(change, func(t *testing.T) {
			f := newReconciliationFixture(t)
			f.records(t, nil, []SlotInfo{{0, "removed", filepath.Join(filepath.Dir(f.repo), "removed")}})
			p := f.diagnose(t)
			_, err := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
				if stage == "pending" {
					return fmt.Errorf("interrupted")
				}
				return nil
			})
			if err == nil {
				t.Fatal("missing interruption")
			}
			registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
			switch change {
			case "config":
				file := filepath.Join(f.repo, ".grove", "config.toml")
				b, _ := os.ReadFile(file)
				testhelper.WriteFile(t, file, string(b)+"\n# changed\n")
			case "git":
				f.worktree(t, "new-registration")
			case "journal":
				b, _ := os.ReadFile(registry)
				var r lifecycleRegistry
				if err := json.Unmarshal(b, &r); err != nil {
					t.Fatal(err)
				}
				r.Pending.After[1].Data = []byte("[ ]\n")
				b, _ = json.Marshal(r)
				testhelper.WriteFile(t, registry, string(b))
			}
			before, _ := os.ReadFile(registry)
			if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); err == nil {
				t.Fatal("changed pending safety accepted")
			}
			after, _ := os.ReadFile(registry)
			if !bytes.Equal(before, after) {
				t.Fatal("pending protection changed")
			}
		})
	}
}

func TestReconcilePendingBlocksCoordinatedEntrypoints(t *testing.T) {
	f := newReconciliationFixture(t)
	f.records(t, nil, []SlotInfo{{0, "removed", filepath.Join(filepath.Dir(f.repo), "removed")}})
	plan := f.diagnose(t)
	_, err := applyReconciliation(context.Background(), f.repo, plan, []string{"proven"}, func(stage string) error {
		if stage == "pending" {
			return fmt.Errorf("interrupted")
		}
		return nil
	})
	if err == nil {
		t.Fatal("missing interruption")
	}
	cfg, err := config.LoadFromGroveDir(filepath.Join(f.repo, ".grove"))
	if err != nil {
		t.Fatal(err)
	}
	p := New()
	p.cfg = cfg
	p.strategy = newExternalStrategy(cfg)
	removed := false
	calls := []struct {
		name string
		run  func() error
	}{
		{"up", func() error { return p.UpCheckout(context.Background(), f.repo, true) }},
		{"down", func() error { return p.DownCheckout(context.Background(), f.repo) }},
		{"restart", func() error { return p.RestartCheckout(context.Background(), f.repo, []string{"app"}) }},
		{"exec", func() error { return p.execCheckout(context.Background(), f.repo, "app", "true", nil) }},
		{"remove", func() error {
			return RemoveCheckout(context.Background(), cfg, f.repo, func(func(*exec.Cmd) error) error { removed = true; return nil })
		}},
	}
	for _, call := range calls {
		if err := call.run(); err == nil || !strings.Contains(err.Error(), "pending reconciliation") {
			t.Fatalf("%s: %v", call.name, err)
		}
	}
	if removed {
		t.Fatal("pending reconciliation allowed removal")
	}
}

func TestReconcileIncoherentInventoryRefusesDiagnosis(t *testing.T) {
	f := newReconciliationFixture(t)
	f.records(t, nil, []SlotInfo{{0, "removed", filepath.Join(filepath.Dir(f.repo), "removed")}})
	c := f.container("sample-agent-1", f.repo, "same-id", true)
	f.containers(t, c)
	c.State.Running = false
	c.State.Status = "exited"
	b, _ := os.ReadFile(f.inventory)
	var alternate []map[string]any
	_ = json.Unmarshal(b, &alternate)
	alternate[0]["State"] = c.State
	b, _ = json.Marshal(alternate)
	testhelper.WriteFile(t, f.inventory+".alternate", string(b))
	script := `#!/bin/sh
case "$1" in
 ps) cat "$RECONCILE_IDS";;
 inspect)
  if [ -f "$RECONCILE_INVENTORY.toggle" ]; then
   rm "$RECONCILE_INVENTORY.toggle"
   cat "$RECONCILE_INVENTORY.alternate"
  else
   touch "$RECONCILE_INVENTORY.toggle"
   cat "$RECONCILE_INVENTORY"
  fi;;
 *) exit 1;;
esac
`
	testhelper.WriteFile(t, filepath.Join(filepath.Dir(f.inventory), "docker"), script)
	if _, err := DiagnoseReconciliation(context.Background(), f.repo); err == nil || !strings.Contains(err.Error(), "incoherent") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle")); !os.IsNotExist(err) {
		t.Fatal("diagnosis created lifecycle state")
	}
}

func TestReconcileCorruptHistoryRefused(t *testing.T) {
	f := newReconciliationFixture(t)
	f.records(t, nil, []SlotInfo{{0, "removed", filepath.Join(filepath.Dir(f.repo), "removed")}})
	p := f.diagnose(t)
	if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"}); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
	b, _ := os.ReadFile(registry)
	var r lifecycleRegistry
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	r.History[0].Actions[0].ID = "substituted"
	b, _ = json.Marshal(r)
	testhelper.WriteFile(t, registry, string(b))
	if _, err := DiagnoseReconciliation(context.Background(), f.repo); err == nil {
		t.Fatal("corrupt history accepted")
	}
}

func TestReconcileRegistrationDiagnostics(t *testing.T) {
	for _, scenario := range []string{"root-probe-failure", "root-mismatch", "common-mismatch"} {
		t.Run(scenario, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "registered")
			if scenario == "root-mismatch" {
				root = filepath.Join(f.repo, "nested-registration")
				testhelper.RunGit(t, f.repo, "worktree", "add", "-b", "nested-registration", root)
			}
			if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "saved-git")); err != nil {
				t.Fatal(err)
			}
			if scenario == "common-mismatch" {
				other := testhelper.SetupRailsFixture(t)
				if err := os.Rename(filepath.Join(other, ".git"), filepath.Join(root, ".git")); err != nil {
					t.Fatal(err)
				}
			}
			before, err := reconcileGitOutput(context.Background(), f.repo, "worktree", "list", "--porcelain", "-z")
			if err != nil {
				t.Fatal(err)
			}
			ledger, _ := os.ReadFile(f.ledger)
			// Failure must occur before Docker discovery, and identify this registration.
			t.Setenv("FAIL_QUERY", "1")
			_, err = DiagnoseReconciliation(context.Background(), f.repo)
			want := map[string]string{"root-probe-failure": "git root probe failed", "root-mismatch": "git root mismatch", "common-mismatch": "git common-directory mismatch"}[scenario]
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", root)) || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: %v", scenario, err)
			}
			if scenario == "root-mismatch" && !strings.Contains(err.Error(), fmt.Sprintf("%q", f.repo)) {
				t.Fatal("missing observed root")
			}
			after, e := reconcileGitOutput(context.Background(), f.repo, "worktree", "list", "--porcelain", "-z")
			if e != nil || !bytes.Equal(before, after) {
				t.Fatal("diagnosis changed registrations")
			}
			current, _ := os.ReadFile(f.ledger)
			if !bytes.Equal(ledger, current) {
				t.Fatal("diagnosis changed reservation metadata")
			}
			if _, e := os.Stat(filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle")); !os.IsNotExist(e) {
				t.Fatal("diagnosis created coordination state")
			}
		})
	}
}
