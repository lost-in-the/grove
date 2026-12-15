package docker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestCheckoutReservations(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	checkout := filepath.Join(root, "sample")
	slot, err := sm.allocateCheckout(checkout, nil)
	if err != nil || slot != 1 {
		t.Fatalf("allocate: %d %v", slot, err)
	}
	if err := sm.rememberCheckout(checkout, slot, 0); err != nil {
		t.Fatal(err)
	}
	active, err := sm.ListActive()
	if err != nil || len(active) != 0 {
		t.Fatalf("stopped intent occupies slot: %v %v", active, err)
	}
	records, err := sm.readCheckoutRecords()
	if err != nil || len(records) != 1 || records[0].CheckoutPath != checkout {
		t.Fatalf("lost intent: %v %v", records, err)
	}
	legacy, err := sm.readSlotsLocked()
	if err != nil || len(legacy) != 0 {
		t.Fatalf("stopped intent leaked into legacy ledger: %+v, %v", legacy, err)
	}
	other := filepath.Join(root, "other")
	if n, err := sm.allocateCheckout(other, nil); err != nil || n != 1 {
		t.Fatalf("slot not freed: %d %v", n, err)
	}
	if n, err := sm.allocateCheckout(checkout, nil); err != nil || n != 2 {
		t.Fatalf("restart: %d %v", n, err)
	}
	if err := sm.rememberCheckout(checkout, 1, 0); err == nil {
		t.Fatal("stale teardown changed reservation")
	}
}

func TestCheckoutReservationCollision(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	a := filepath.Join(root, "one", "same")
	b := filepath.Join(root, "two", "same")
	if _, err := sm.allocateCheckout(a, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.allocateCheckout(b, nil); err == nil {
		t.Fatal("basename collision accepted")
	}
	if _, err := sm.allocateCheckout(a, map[int]bool{1: true}); err == nil {
		t.Fatal("conflicting active slot silently replaced")
	}
}

func TestCheckoutRecordRejectsAmbiguity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample")
	cases := [][]SlotInfo{
		{{Slot: 1, Worktree: "sample", CheckoutPath: root}, {Slot: 1, Worktree: "other"}},
		{{Slot: 1, Worktree: "sample"}, {Slot: 2, Worktree: "sample"}},
		{{Slot: 1, Worktree: "sample", CheckoutPath: filepath.Join(t.TempDir(), "sample")}},
		{{Slot: 0, Worktree: "sample"}},
	}
	for i, records := range cases {
		if _, _, err := checkoutRecord(records, root); err == nil {
			t.Fatalf("case %d accepted ambiguous records", i)
		}
	}
}

func TestCheckoutIntentCorruptionBlocksAllocation(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	checkout := filepath.Join(root, "sample")
	if _, err := sm.allocateCheckout(checkout, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sm.slotsFile+".intents", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.allocateCheckout(checkout, nil); err == nil {
		t.Fatal("corrupt intent ignored")
	}
	active, err := sm.ListActive()
	if err != nil || len(active) != 1 || active[0].Slot != 1 {
		t.Fatal("active reservation damaged")
	}
}

func TestCheckoutLifecycleUnassignedProjectBlocksFallback(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := newTestAgentConfigWithSlots(t, "sample", root)
	fake := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nif [ \"$1\" = ps ]; then\n if [ \"$3\" = --format ]; then echo 'sample-agent-1|" + root + "|running'; fi\n exit 0\nfi\nexit 1\n"
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("GROVE_AGENT_MODE", "")
	p := New()
	if err := p.Init(cfg); err != nil {
		t.Fatal(err)
	}
	if err := p.UpCheckout(context.Background(), root, true); err == nil {
		t.Fatal("unknown runtime fell back to shared up")
	}
	if err := p.DownCheckout(context.Background(), root); err == nil {
		t.Fatal("unknown runtime fell back to shared down")
	}
	if _, err := os.Stat(agentSlotsFile(cfg.Plugins.Docker.External)); !os.IsNotExist(err) {
		t.Fatal("unknown ownership created a reservation")
	}
}

func TestCheckoutFailedStartupKeepsReservation(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := newTestAgentConfigWithSlots(t, "sample", root)
	cfg.Plugins.Docker.External.Agent.Network = "missing-network"
	if err := os.MkdirAll(filepath.Join(root, "agent-stacks"), 0755); err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nif [ \"$1\" = ps ]; then exit 0; fi\nexit 1\n"
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	p := New()
	p.SetIsolated(true)
	if err := p.Init(cfg); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := p.UpCheckout(context.Background(), root, true); err == nil {
			t.Fatal("expected failed startup")
		}
		active, err := ListActiveSlots(cfg)
		if err != nil || len(active) != 1 || active[0].Slot != 1 || active[0].CheckoutPath != root {
			t.Fatalf("lost reservation: %+v, %v", active, err)
		}
	}
	if err := p.DownCheckout(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	active, err := ListActiveSlots(cfg)
	if err != nil || len(active) != 0 {
		t.Fatalf("cleanup: %+v %v", active, err)
	}
}

func TestValidateCheckoutProjectSidecarSubdirectory(t *testing.T) {
	composeRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(composeRoot, "agent-stacks"), 0755); err != nil {
		t.Fatal(err)
	}
	owner, err := filepath.EvalSymlinks(testhelper.SetupRailsFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	ownerSubdir := filepath.Join(owner, "app")
	ownerGit := filepath.Join(owner, ".git")
	nestedRepo := filepath.Join(owner, "nested")
	nestedSubdir := filepath.Join(nestedRepo, "app")
	foreign, err := filepath.EvalSymlinks(testhelper.SetupRailsFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	foreignSubdir := filepath.Join(foreign, "app")
	plainRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plainSubdir := filepath.Join(plainRoot, "app")
	for _, dir := range []string{ownerSubdir, nestedSubdir, foreignSubdir, plainSubdir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", nestedRepo).CombinedOutput(); err != nil {
		t.Fatalf("git init nested repo: %v (%s)", err, string(out))
	}

	makeContainer := func(service string, mounts ...runtimeMount) runtimeContainer {
		c := runtimeContainer{ID: service + "-1", Mounts: mounts}
		c.Config.Labels = map[string]string{
			"com.docker.compose.project":             "sample-agent-1",
			"com.docker.compose.project.working_dir": composeRoot,
			"com.docker.compose.service":             service,
		}
		return c
	}

	tests := []struct {
		name       string
		root       string
		mountDests map[string]string
		containers []runtimeContainer
		wantErr    bool
	}{
		{
			name: "managed root plus unmanaged same-checkout subdir at /app",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "bind", Source: ownerSubdir, Destination: "/app"}),
			},
			wantErr: false,
		},
		{
			name: "managed exact root without sidecars passes even on plain dir",
			root: plainRoot,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: plainRoot, Destination: "/app"}),
			},
			wantErr: false,
		},
		{
			name: "unmanaged sidecar mounting nested foreign git repo subdir at /app refused",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "bind", Source: nestedSubdir, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name: "unmanaged sidecar mounting subdir with unresolved git identity refused",
			root: plainRoot,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: plainRoot, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "bind", Source: plainSubdir, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name: "managed service mounting subdir at /app refused",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: ownerSubdir, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name:       "configured per-service root mounting subdir refused",
			root:       owner,
			mountDests: map[string]string{"helper": "/app"},
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("helper", runtimeMount{Type: "bind", Source: ownerSubdir, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name: "unmanaged sidecar mounting foreign subdir at /app refused",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "bind", Source: foreignSubdir, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name: "unmanaged sidecar mounting owner .git at /app refused",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "bind", Source: ownerGit, Destination: "/app"}),
			},
			wantErr: true,
		},
		{
			name: "unmanaged sidecar mounting tmpfs at /app refused",
			root: owner,
			containers: []runtimeContainer{
				makeContainer("app", runtimeMount{Type: "bind", Source: owner, Destination: "/app"}),
				makeContainer("asset_watcher", runtimeMount{Type: "tmpfs", Destination: "/app"}),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newTestAgentConfigWithSlots(t, "sample", composeRoot)
			cfg.Plugins.Docker.External.MountDests = tt.mountDests
			s := newAgentExternalStrategy(cfg)
			err := validateCheckoutProject(context.Background(), tt.containers, tt.root, s)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateCheckoutProject() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
