//go:build !windows

package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func changeInspect(t *testing.T, f reconciliationFixture, edit func(map[string]any)) {
	t.Helper()
	data, err := os.ReadFile(f.inventory)
	if err != nil {
		t.Fatal(err)
	}
	var objects []map[string]any
	if err := json.Unmarshal(data, &objects); err != nil {
		t.Fatal(err)
	}
	edit(objects[0])
	data, err = json.Marshal(objects)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, f.inventory, string(data))
}

func TestReconcileTopologyExclusion(t *testing.T) {
	for _, kind := range []string{"no-bind", "ordinary-file", "ordinary-directory"} {
		t.Run(kind, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "retry")
			f.records(t, []SlotInfo{{1, "retry", root}}, nil)
			other := t.TempDir()
			c := f.container("independent", other, "other", false)
			c.Config.Labels["com.docker.compose.project.working_dir"] = other
			c.Mounts = nil
			if kind != "no-bind" {
				source := other
				if kind == "ordinary-file" {
					source = filepath.Join(other, "data.conf")
					testhelper.WriteFile(t, source, "fixture")
				}
				c.Mounts = []runtimeMount{{Type: "bind", Source: source, Destination: "/data"}}
			}
			f.containers(t, c)
			p := f.diagnose(t)
			actionKind(t, p, "release_empty_reservation")
			if p.SchemaVersion != 2 {
				t.Fatal("expected schema2")
			}
		})
	}
}

func TestReconcileMetadataAndAuxiliaryHold(t *testing.T) {
	for _, kind := range []string{"common-directory", "auxiliary", "both"} {
		t.Run(kind, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "actual")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			c := f.container("historical-agent-1", root, "one", true)
			if kind != "auxiliary" {
				c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(f.repo, ".git"), Destination: "/metadata"})
			}
			if kind != "common-directory" {
				c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "absent", "agent"), Destination: "/aux/agent"})
			}
			f.containers(t, c)
			p := f.diagnose(t)
			a := actionKind(t, p, "hold_conflict")
			if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReconcileTmpfsTopology(t *testing.T) {
	for _, target := range []string{"/app", "/", "/app/cache"} {
		t.Run(target, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "actual")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			f.containers(t, f.container("historical-agent-1", root, "one", true))
			changeInspect(t, f, func(o map[string]any) {
				o["HostConfig"].(map[string]any)["Tmpfs"] = map[string]string{target: "rw,size=65536"}
			})
			p, err := DiagnoseReconciliation(context.Background(), f.repo)
			if target == "/app/cache" {
				if err != nil {
					t.Fatal(err)
				}
				actionKind(t, p, "hold_conflict")
			} else if err == nil && len(p.Actions) != 0 {
				t.Fatal("overlapping tmpfs ignored")
			}
		})
	}
}

func TestReconcileRejectsIncompleteTopology(t *testing.T) {
	for _, field := range []string{"Mounts", "HostConfig", "Binds"} {
		t.Run(field, func(t *testing.T) {
			f := newReconciliationFixture(t)
			root := f.worktree(t, "actual")
			f.containers(t, f.container("sample-agent-1", root, "one", true))
			changeInspect(t, f, func(o map[string]any) {
				if field == "Binds" {
					delete(o["HostConfig"].(map[string]any), field)
				} else {
					delete(o, field)
				}
			})
			if _, err := DiagnoseReconciliation(context.Background(), f.repo); err == nil {
				t.Fatal("missing inspection became empty topology")
			}
		})
	}
}

func TestReconcileTopologyRefusals(t *testing.T) {
	for _, change := range []string{"aux-root", "aux-parent", "aux-child", "aux-unknown-service", "known-unknown-service", "foreign-child", "foreign-child-alias", "metadata-child", "metadata-root", "tmpfs-configured-root", "tmpfs-options", "invalid-tmpfs-map", "bind-declaration", "volume-declaration", "inherited-malformed", "null-mounts", "inspection-wrong-id", "masked-root", "readonly-parent", "device-root", "invalid-configured-tmpfs"} {
		t.Run(change, func(t *testing.T) {
			f := newReconciliationFixture(t)
			owner := f.worktree(t, "actual")
			foreign := f.worktree(t, "other")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			c := f.container("historical-agent-1", owner, "one", true)
			extra := runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"}
			switch change {
			case "aux-root":
				extra.Destination = "/app"
			case "aux-parent":
				extra.Destination = "/"
			case "aux-child":
				extra.Destination = "/app/cache"
			case "aux-unknown-service", "known-unknown-service":
				c.Config.Labels["com.docker.compose.service"] = "unconfigured"
				if change == "known-unknown-service" {
					extra.Source = owner
					c.Mounts = append(c.Mounts, extra)
				}
			case "foreign-child", "foreign-child-alias":
				extra.Destination = "/app/data"
				extra.Source = filepath.Join(foreign, "data")
				testhelper.WriteFile(t, filepath.Join(extra.Source, "file"), "fixture")
				if change == "foreign-child-alias" {
					alias := filepath.Join(t.TempDir(), "alias")
					if e := os.Symlink(extra.Source, alias); e != nil {
						t.Fatal(e)
					}
					extra.Source = alias
				}
			case "metadata-child":
				extra.Source = filepath.Join(f.repo, ".git")
				extra.Destination = "/app/.git"
			case "metadata-root":
				extra.Source = filepath.Join(f.repo, ".git")
				extra.Destination = "/app"
			}
			if change[:3] == "aux" || change == "foreign-child" || change == "foreign-child-alias" || change == "metadata-child" || change == "metadata-root" {
				c.Mounts = append(c.Mounts, extra)
			}
			f.containers(t, c)
			changeInspect(t, f, func(o map[string]any) {
				h := o["HostConfig"].(map[string]any)
				switch change {
				case "masked-root":
					h["MaskedPaths"] = []string{"/app"}
				case "readonly-parent":
					h["ReadonlyPaths"] = []string{"/"}
				case "device-root":
					h["Devices"] = []any{map[string]any{"PathOnHost": "/dev/null", "PathInContainer": "/app", "CgroupPermissions": "r"}}
				case "invalid-configured-tmpfs":
					h["Mounts"] = []any{map[string]any{"Type": "tmpfs", "Target": "/app/cache", "TmpfsOptions": map[string]any{"SizeBytes": -1}}}
				case "tmpfs-configured-root":
					h["Mounts"] = []any{map[string]any{"Type": "tmpfs", "Target": "/app", "TmpfsOptions": map[string]any{"SizeBytes": 65536}}}
				case "tmpfs-options":
					h["Tmpfs"] = map[string]any{"/cache": 42}
				case "invalid-tmpfs-map":
					h["Tmpfs"] = []any{}
				case "bind-declaration":
					h["Binds"] = []string{"/unrelated:/other:ro"}
				case "volume-declaration":
					o["Config"].(map[string]any)["Volumes"] = map[string]any{"/unobserved": map[string]any{}}
				case "inherited-malformed":
					h["VolumesFrom"] = []string{""}
				case "null-mounts":
					o["Mounts"] = nil
				case "inspection-wrong-id":
					o["Id"] = "substituted"
				}
			})
			p, e := DiagnoseReconciliation(context.Background(), f.repo)
			if e == nil && len(p.Actions) > 0 {
				t.Fatalf("accepted %s", change)
			}
		})
	}
}

func TestReconcileTopologyChangesProtectPending(t *testing.T) {
	for _, pending := range []bool{false, true} {
		for _, change := range []string{"source-resolves", "tmpfs-target", "tmpfs-options", "foreign-child", "namespace", "new-member", "git-config", "configured-target"} {
			t.Run(fmt.Sprintf("pending=%v/%s", pending, change), func(t *testing.T) {
				f := newReconciliationFixture(t)
				owner := f.worktree(t, "actual")
				foreign := f.worktree(t, "foreign")
				f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
				source := filepath.Join(t.TempDir(), "missing")
				c := f.container("historical-agent-1", owner, "one", true)
				c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: source, Destination: "/aux/agent"})
				f.containers(t, c)
				changeInspect(t, f, func(o map[string]any) {
					o["HostConfig"].(map[string]any)["Tmpfs"] = map[string]string{"/app/cache": "size=65536"}
				})
				p := f.diagnose(t)
				a := actionKind(t, p, "hold_conflict")
				selection := []string{a.ID}
				if pending {
					_, e := applyReconciliation(context.Background(), f.repo, p, selection, func(at string) error {
						if at == "pending" {
							return fmt.Errorf("injected interruption")
						}
						return nil
					})
					if e == nil {
						t.Fatal("missing interruption")
					}
				}
				switch change {
				case "source-resolves":
					testhelper.WriteFile(t, source, "ordinary file")
				case "tmpfs-target":
					changeInspect(t, f, func(o map[string]any) {
						o["HostConfig"].(map[string]any)["Tmpfs"] = map[string]string{"/app": "size=65536"}
					})
				case "tmpfs-options":
					changeInspect(t, f, func(o map[string]any) {
						o["HostConfig"].(map[string]any)["Tmpfs"] = map[string]string{"/app/cache": "size=131072"}
					})
				case "foreign-child":
					c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: foreign, Destination: "/app/data"})
					f.containers(t, c)
				case "namespace":
					c.Config.Labels["com.docker.compose.project"] = "other-agent-1"
					f.containers(t, c)
				case "new-member":
					other := f.container("historical-agent-1", foreign, "two", false)
					f.containers(t, c, other)
				case "configured-target":
					cfgPath := filepath.Join(f.repo, ".grove", "config.toml")
					cfg, err := os.ReadFile(cfgPath)
					if err != nil {
						t.Fatal(err)
					}
					testhelper.WriteFile(t, cfgPath, strings.ReplaceAll(string(cfg), `mount_dest = "/app"`, `mount_dest = "/different"`))
				case "git-config":
					testhelper.RunGit(t, f.repo, "worktree", "lock", foreign)
				}
				before, _ := os.ReadFile(f.ledger)
				registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
				regBefore, _ := os.ReadFile(registry)
				if _, e := ApplyReconciliation(context.Background(), f.repo, p, selection); e == nil {
					t.Fatal("stale topology accepted")
				}
				after, _ := os.ReadFile(f.ledger)
				regAfter, _ := os.ReadFile(registry)
				if !bytes.Equal(before, after) || !bytes.Equal(regBefore, regAfter) {
					t.Fatal("refusal mutated protection")
				}
			})
		}
	}
}

func TestReconcileAuxiliaryCannotReleaseCapacity(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	retry := f.worktree(t, "retry")
	f.records(t, []SlotInfo{{1, "historical-name", ""}, {2, "retry", retry}}, nil)
	c := f.container("historical-agent-1", owner, "one", false)
	c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"})
	f.containers(t, c)
	p := f.diagnose(t)
	a := actionKind(t, p, "hold_conflict")
	for _, candidate := range p.Actions {
		if candidate.Kind != "hold_conflict" {
			t.Fatal("auxiliary absence released capacity")
		}
	}
	s, e := captureReconciliation(context.Background(), f.repo)
	if e != nil {
		t.Fatal(e)
	}
	record := SlotInfo{2, "retry", retry}
	bad := ReconcileAction{Kind: "release_empty_reservation", Record: &record}
	if _, e := prepareReconciliation(s, p, []ReconcileAction{a, bad}, []string{a.ID, "bad"}, "invalid", "invalid"); e == nil {
		t.Fatal("mixed invalid batch accepted")
	}
	if _, e := os.Stat(filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")); !os.IsNotExist(e) {
		t.Fatal("invalid batch created pending")
	}
}

func TestReconcileVerifiedCommonIdentityNotBasename(t *testing.T) {
	f := newReconciliationFixture(t)
	common := filepath.Join(f.repo, ".git")
	owner := f.worktree(t, "actual")
	f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
	alias := filepath.Join(t.TempDir(), "metadata-alias")
	if e := os.Symlink(common, alias); e != nil {
		t.Fatal(e)
	}
	c := f.container("historical-agent-1", owner, "one", true)
	c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: alias, Destination: "/metadata"})
	f.containers(t, c)
	p := f.diagnose(t)
	actionKind(t, p, "hold_conflict")
	found := false
	for _, g := range p.Evidence.Classification {
		for _, m := range g.MountEvidence {
			found = found || m.Role == "git_metadata" && m.GitCommon == common
		}
	}
	if !found {
		t.Fatal("canonical common identity not retained")
	}
}

func TestReconcileAuxiliaryRecoveryEveryBoundary(t *testing.T) {
	for _, boundary := range []string{"pending", "intents", "active_truncated", "active_prefix", "active", "committed"} {
		t.Run(boundary, func(t *testing.T) {
			f := newReconciliationFixture(t)
			owner := f.worktree(t, "actual")
			f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
			c := f.container("historical-agent-1", owner, "one", true)
			c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"})
			f.containers(t, c)
			p := f.diagnose(t)
			a := actionKind(t, p, "hold_conflict")
			if _, e := applyReconciliation(context.Background(), f.repo, p, []string{a.ID}, func(stage string) error {
				if stage == boundary {
					return fmt.Errorf("interruption")
				}
				return nil
			}); e == nil {
				t.Fatal("no interruption")
			}
			if _, e := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID}); e != nil {
				t.Fatal(e)
			}
			r, e := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID})
			if e != nil || r.State != "already_applied" {
				t.Fatalf("retry %+v %v", r, e)
			}
			after := f.diagnose(t)
			if len(after.Evidence.Holds) != 1 || len(after.Evidence.Reservations) != 0 {
				t.Fatal("lost non-owning protection")
			}
		})
	}
}

func TestReconcileNoBindReclassificationAndChurn(t *testing.T) {
	for _, pending := range []bool{false, true} {
		for _, change := range []string{"disjoint-churn", "bind", "namespace", "member", "stack"} {
			t.Run(fmt.Sprintf("pending=%v/%s", pending, change), func(t *testing.T) {
				f := newReconciliationFixture(t)
				f.records(t, nil, []SlotInfo{{0, "gone", filepath.Join(filepath.Dir(f.repo), "gone")}})
				other := t.TempDir()
				c := f.container("independent", other, "one", false)
				c.Mounts = nil
				c.Config.Labels["com.docker.compose.project.working_dir"] = other
				f.containers(t, c)
				p := f.diagnose(t)
				actionKind(t, p, "retire_intent")
				if pending {
					_, e := applyReconciliation(context.Background(), f.repo, p, []string{"proven"}, func(stage string) error {
						if stage == "pending" {
							return fmt.Errorf("interrupted")
						}
						return nil
					})
					if e == nil {
						t.Fatal("no interruption")
					}
				}
				switch change {
				case "disjoint-churn":
					c.ID = "replacement"
					c.State.Running = true
					c.State.Status = "running"
					f.containers(t, c)
				case "bind":
					c.Mounts = []runtimeMount{{Type: "bind", Source: f.repo, Destination: "/app"}}
					f.containers(t, c)
				case "namespace":
					c.Config.Labels["com.docker.compose.project"] = "sample-agent-1"
					f.containers(t, c)
				case "member":
					second := c
					second.ID = "two"
					second.Mounts = []runtimeMount{{Type: "bind", Source: f.repo, Destination: "/app"}}
					f.containers(t, c, second)
				case "stack":
					c.Config.Labels["com.docker.compose.project.working_dir"] = filepath.Dir(f.ledger)
					f.containers(t, c)
				}
				_, e := ApplyReconciliation(context.Background(), f.repo, p, []string{"proven"})
				if change == "disjoint-churn" && e != nil {
					t.Fatal(e)
				}
				if change != "disjoint-churn" && e == nil {
					t.Fatal("new relevant group accepted")
				}
			})
		}
	}
}

// The source observer uses independently probed common identity, even for Git
// administration outside the standard project layout; this is not a claim that
// Grove configuration discovery supports arbitrary --separate-git-dir layouts.
func TestReconcileCommonObserverNonstandardAdministration(t *testing.T) {
	repo := testhelper.SetupRailsFixture(t)
	common := filepath.Join(t.TempDir(), "administration")
	testhelper.RunGit(t, repo, "init", "--separate-git-dir", common)
	verified, err := reconcileGitPath(context.Background(), repo, "--git-common-dir")
	if err != nil {
		t.Fatal(err)
	}
	s := &reconcileSnapshot{scope: reconcileScope{Common: verified}}
	fact := s.observeSource(context.Background(), verified)
	if fact.State != "known" || fact.Role != "git_metadata" || fact.Common != verified {
		t.Fatal(fact)
	}
}

func TestReconcileAuxiliaryRequiresExplicitTarget(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	f.records(t, []SlotInfo{{1, "historical-name", ""}}, nil)
	c := f.container("historical-agent-1", owner, "one", true)
	c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"})
	f.containers(t, c)
	config := filepath.Join(f.repo, ".grove", "config.toml")
	b, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, config, strings.ReplaceAll(string(b), "mount_dest = \"/app\"\n", ""))
	p := f.diagnose(t)
	if len(p.Actions) != 0 {
		t.Fatal("implicit target granted auxiliary exception")
	}
}

func TestReconcileInspectionOptionalChannelsAndMountOrder(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	c := f.container("historical-agent-1", owner, "one", true)
	c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: f.repo, Destination: "/metadata"})
	f.containers(t, c)
	changeInspect(t, f, func(o map[string]any) { h := o["HostConfig"].(map[string]any); delete(h, "Tmpfs"); delete(h, "Mounts") })
	a, e := captureReconciliation(context.Background(), f.repo)
	if e != nil {
		t.Fatal(e)
	}
	changeInspect(t, f, func(o map[string]any) { m := o["Mounts"].([]any); m[0], m[1] = m[1], m[0] })
	b, e := captureReconciliation(context.Background(), f.repo)
	if e != nil {
		t.Fatal(e)
	}
	if snapshotHash(a) != snapshotHash(b) {
		t.Fatal("mount enumeration changed safety")
	}
}

func TestReconcileAbsentSourceBounds(t *testing.T) {
	base := t.TempDir()
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(filepath.Join(base, "absent"), alias); err != nil {
		t.Fatal(err)
	}
	loop := filepath.Join(base, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	testhelper.WriteFile(t, file, "fixture")
	for _, source := range []string{alias, filepath.Join(alias, "child"), loop, filepath.Join(file, "child"), "relative"} {
		if _, ok := absentReconcileSource(source); ok {
			t.Fatalf("unsafe absent source accepted: %s", source)
		}
	}
	if _, ok := absentReconcileSource(filepath.Join(base, "missing", "agent")); !ok {
		t.Fatal("narrow ENOENT refused")
	}
}
