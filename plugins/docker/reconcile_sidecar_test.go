//go:build !windows

package docker

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestReconcileVMHostServiceSocketAllowsOtherSlotActions(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	retry := f.worktree(t, "retry")
	gone := filepath.Join(filepath.Dir(f.repo), "app-gone")
	f.records(t, []SlotInfo{
		{Slot: 1, Worktree: "historical-name"},
		{Slot: 2, Worktree: "retry", CheckoutPath: retry},
	}, []SlotInfo{
		{Slot: 0, Worktree: "app-gone", CheckoutPath: gone},
	})
	c := f.container("historical-agent-1", owner, "one", true)
	c.Mounts = append(c.Mounts, runtimeMount{
		Type:        "bind",
		Source:      "/run/host-services/ssh-auth.sock",
		Destination: "/ssh/ssh_auth_sock",
	})
	f.containers(t, c)

	p := f.diagnose(t)
	hold := actionKind(t, p, "hold_conflict")
	release := actionKind(t, p, "release_empty_reservation")
	retire := actionKind(t, p, "retire_intent")

	foundVM := false
	for _, g := range p.Evidence.Classification {
		for _, m := range g.MountEvidence {
			if m.Source == "/run/host-services/ssh-auth.sock" {
				foundVM = true
				if m.SourceState != "vm_host_service" || m.Role != "vm_host_service" {
					t.Fatalf("unexpected VM host-service mount evidence: %+v", m)
				}
			}
		}
	}
	if !foundVM {
		t.Fatal("expected vm_host_service mount evidence to be recorded")
	}

	if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{hold.ID, release.ID, retire.ID}); err != nil {
		t.Fatalf("ApplyReconciliation failed: %v", err)
	}
}

func TestReconcileVMHostServiceSocketDisjointProject(t *testing.T) {
	f := newReconciliationFixture(t)
	retry := f.worktree(t, "retry")
	f.records(t, []SlotInfo{{Slot: 1, Worktree: "retry", CheckoutPath: retry}}, nil)
	other := t.TempDir()
	c := f.container("independent", other, "other", true)
	c.Config.Labels["com.docker.compose.project.working_dir"] = other
	c.Mounts = []runtimeMount{
		{Type: "bind", Source: other, Destination: "/data"},
		{Type: "bind", Source: "/run/host-services/ssh-auth.sock", Destination: "/ssh/ssh_auth_sock"},
	}
	f.containers(t, c)

	p := f.diagnose(t)
	actionKind(t, p, "release_empty_reservation")
}

func TestReconcileForeignGitMetadataBindDoesNotBlock(t *testing.T) {
	f := newReconciliationFixture(t)
	retry := f.worktree(t, "retry")
	f.records(t, []SlotInfo{{Slot: 1, Worktree: "retry", CheckoutPath: retry}}, nil)
	otherRepo := testhelper.SetupRailsFixture(t)
	c := f.container("other-agent-2", otherRepo, "other-2", false)
	c.Config.Labels["com.docker.compose.project.working_dir"] = f.pool
	c.Mounts = []runtimeMount{
		{Type: "bind", Source: otherRepo, Destination: "/app"},
		{Type: "bind", Source: filepath.Join(otherRepo, ".git"), Destination: "/other/.git"},
		{Type: "bind", Source: "/run/host-services/ssh-auth.sock", Destination: "/ssh/ssh_auth_sock"},
	}
	f.containers(t, c)

	p := f.diagnose(t)
	actionKind(t, p, "release_empty_reservation")
}

func TestReconcileVMHostServiceSocketRefusals(t *testing.T) {
	cases := []struct {
		name   string
		source string
		dest   string
	}{
		{"equal-target", "/run/host-services/ssh-auth.sock", "/app"},
		{"ancestor-target", "/run/host-services/ssh-auth.sock", "/"},
		{"descendant-target", "/run/host-services/ssh-auth.sock", "/app/ssh.sock"},
		{"desktop-mnt-not-allowed", "/run/desktop/mnt/host/c/repo", "/aux/repo"},
		{"nested-not-allowed", "/run/host-services/nested/ssh-auth.sock", "/aux/sock"},
		{"empty-stem-not-allowed", "/run/host-services/.sock", "/aux/sock"},
		{"non-socket-not-allowed", "/run/host-services/not-a-socket", "/aux/file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newReconciliationFixture(t)
			owner := f.worktree(t, "actual")
			retry := f.worktree(t, "retry")
			f.records(t, []SlotInfo{
				{Slot: 1, Worktree: "actual", CheckoutPath: owner},
				{Slot: 2, Worktree: "retry", CheckoutPath: retry},
			}, nil)
			c := f.container("app-agent-1", owner, "one", true)
			if tc.dest == "/app" {
				c.Mounts = []runtimeMount{{Type: "bind", Source: tc.source, Destination: tc.dest}}
			} else {
				c.Mounts = append(c.Mounts, runtimeMount{Type: "bind", Source: tc.source, Destination: tc.dest})
			}
			f.containers(t, c)

			p := f.diagnose(t)
			for _, a := range p.Actions {
				if a.Kind == "release_empty_reservation" {
					t.Fatalf("case %s should not allow release_empty_reservation, got %+v", tc.name, a)
				}
			}
		})
	}
}

func TestReconcileHoldWithZeroBindAndSubdirectorySidecars(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	appSubdir := filepath.Join(owner, "app")
	specSubdir := filepath.Join(owner, "spec", "components")
	cacheSubdir := filepath.Join(owner, "tmp", "cache")
	for _, dir := range []string{appSubdir, specSubdir, cacheSubdir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	helperDir := filepath.Join(f.pool, "agent-stacks", "bin")
	if err := os.MkdirAll(helperDir, 0755); err != nil {
		t.Fatal(err)
	}

	f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)

	app := f.container("historical-agent-1", owner, "app-1", true)
	app.Mounts = append(app.Mounts,
		runtimeMount{Type: "bind", Source: filepath.Join(f.repo, ".git"), Destination: "/metadata"},
		runtimeMount{Type: "bind", Source: helperDir, Destination: "/slot-tools"},
		runtimeMount{Type: "bind", Source: cacheSubdir, Destination: "/app/tmp/cache"},
		runtimeMount{Type: "bind", Source: "/run/host-services/ssh-auth.sock", Destination: "/ssh/ssh_auth_sock"},
		runtimeMount{Type: "tmpfs", Destination: "/app/tmp"},
	)

	redis := f.container("historical-agent-1", owner, "redis-1", true)
	redis.Config.Labels["com.docker.compose.service"] = "slot_redis"
	redis.Mounts = nil

	watcher := f.container("historical-agent-1", owner, "watcher-1", true)
	watcher.Config.Labels["com.docker.compose.service"] = "asset_watcher"
	watcher.Mounts = []runtimeMount{
		{Type: "bind", Source: appSubdir, Destination: "/project/app"},
		{Type: "bind", Source: specSubdir, Destination: "/project/spec"},
	}

	f.containers(t, app, redis, watcher)
	changeInspect(t, f, func(obj map[string]any) {
		hc := obj["HostConfig"].(map[string]any)
		hc["MaskedPaths"] = []string{"/proc/kcore"}
		hc["ReadonlyPaths"] = []string{"/proc/bus"}
	})

	p := f.diagnose(t)
	a := actionKind(t, p, "hold_conflict")
	if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID}); err != nil {
		t.Fatalf("ApplyReconciliation failed: %v", err)
	}
}

func TestReconcileHoldWithUnmanagedSubdirectoryAtDefaultTarget(t *testing.T) {
	f := newReconciliationFixture(t)
	owner := f.worktree(t, "actual")
	appSubdir := filepath.Join(owner, "app")
	if err := os.MkdirAll(appSubdir, 0755); err != nil {
		t.Fatal(err)
	}

	f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)

	app := f.container("historical-agent-1", owner, "app-1", true)

	watcher := f.container("historical-agent-1", owner, "watcher-1", true)
	watcher.Config.Labels["com.docker.compose.service"] = "asset_watcher"
	watcher.Mounts = []runtimeMount{
		{Type: "bind", Source: appSubdir, Destination: "/app"},
	}

	f.containers(t, app, watcher)

	p := f.diagnose(t)
	a := actionKind(t, p, "hold_conflict")
	if _, err := ApplyReconciliation(context.Background(), f.repo, p, []string{a.ID}); err != nil {
		t.Fatalf("ApplyReconciliation failed: %v", err)
	}
}

func TestReconcileHoldSidecarRefusals(t *testing.T) {
	t.Run("foreign-subdirectory-bind", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		foreign := f.worktree(t, "other")
		foreignSubdir := filepath.Join(foreign, "app")
		if err := os.MkdirAll(foreignSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{{Type: "bind", Source: foreignSubdir, Destination: "/project/app"}}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected foreign subdirectory sidecar to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-ancestor-overlay", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{
			{Type: "bind", Source: appSubdir, Destination: "/project/app"},
			{Type: "tmpfs", Destination: "/project"},
		}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar ancestor overlay to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-only-without-managed-owner", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{{Type: "bind", Source: appSubdir, Destination: "/project/app"}}
		f.containers(t, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar-only stack without managed root owner to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-unresolved-arbitrary-absent-bind", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{
			{Type: "bind", Source: appSubdir, Destination: "/project/app"},
			{Type: "bind", Source: filepath.Join(t.TempDir(), "missing"), Destination: "/aux"},
		}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar with arbitrary absent bind to be refused, got %+v", p.Actions)
		}
	})

	t.Run("managed-outside-foreign-checkout-bind", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		foreign := f.worktree(t, "other")
		testhelper.WriteFile(t, filepath.Join(foreign, "secret.txt"), "x")
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		app.Mounts = append(app.Mounts, runtimeMount{Type: "bind", Source: foreign, Destination: "/other-checkout"})
		f.containers(t, app)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected managed container binding foreign checkout outside target to be refused, got %+v", p.Actions)
		}
	})

	t.Run("foreign-subdirectory-at-default-target", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		foreign := f.worktree(t, "other")
		foreignSubdir := filepath.Join(foreign, "app")
		if err := os.MkdirAll(foreignSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{{Type: "bind", Source: foreignSubdir, Destination: "/app"}}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected foreign subdirectory sidecar at /app to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-ancestor-overlay-at-default-target", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{
			{Type: "bind", Source: appSubdir, Destination: "/app"},
			{Type: "tmpfs", Destination: "/"},
		}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar ancestor overlay at /app to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-only-at-default-target", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{{Type: "bind", Source: appSubdir, Destination: "/app"}}
		f.containers(t, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar-only stack at /app without managed root owner to be refused, got %+v", p.Actions)
		}
	})

	t.Run("managed-subdirectory-at-default-target", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		appSubdir := filepath.Join(owner, "app")
		if err := os.MkdirAll(appSubdir, 0755); err != nil {
			t.Fatal(err)
		}
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		app.Mounts = []runtimeMount{{Type: "bind", Source: appSubdir, Destination: "/app"}}
		f.containers(t, app)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected managed service mounting subdirectory at /app to be refused, got %+v", p.Actions)
		}
	})

	t.Run("sidecar-git-metadata-at-default-target", func(t *testing.T) {
		f := newReconciliationFixture(t)
		owner := f.worktree(t, "actual")
		f.records(t, []SlotInfo{{Slot: 1, Worktree: "historical-name"}}, nil)
		app := f.container("historical-agent-1", owner, "app-1", true)
		sidecar := f.container("historical-agent-1", owner, "tw-1", true)
		sidecar.Config.Labels["com.docker.compose.service"] = "asset_watcher"
		sidecar.Mounts = []runtimeMount{{Type: "bind", Source: filepath.Join(owner, ".git"), Destination: "/app"}}
		f.containers(t, app, sidecar)

		p := f.diagnose(t)
		if len(p.Actions) != 0 {
			t.Fatalf("expected sidecar mounting .git at /app to be refused, got %+v", p.Actions)
		}
	})
}
