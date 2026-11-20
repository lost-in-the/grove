//go:build integration

package integration_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
	"github.com/lost-in-the/grove/plugins/docker"
)

func TestResolveFreshProcessDocker(t *testing.T) {
	requireDocker(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	linked := filepath.Join(filepath.Dir(repo), "sample-linked")
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "linked", linked)
	slotDiscoveryConfig(t, repo, "stacks/template.yml")
	// A non-default per-service target must be verified and returned.
	f, err := os.OpenFile(filepath.Join(repo, ".grove", "config.toml"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n[plugins.docker.external.mount_dests]\napp = \"/workspace\"\n")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	template := filepath.Join(repo, "stacks", "template.yml")
	compose := func(project, source, target string, args ...string) {
		t.Helper()
		testhelper.WriteFile(t, template, fmt.Sprintf("services:\n  app:\n    image: alpine:3.22\n    command: [sleep, '300']\n    volumes:\n      - type: bind\n        source: %q\n        target: %q\n", source, target))
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Env = slotDiscoveryEnv()
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compose: %v: %s", err, out)
		}
	}
	namespace := fmt.Sprintf("grove-resolve-%x", sha256.Sum256([]byte(repo)))[:32]
	start := func(suffix, source, target string) string {
		p := namespace + suffix
		t.Cleanup(func() { compose(p, source, target, "down", "--timeout", "1") })
		compose(p, source, target, "up", "-d")
		return p
	}
	// Resolve must not rewrite state, excludes, config, or update/log caches.
	before, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	readOnlyHome := t.TempDir()
	dockerConfig := os.Getenv("DOCKER_CONFIG")
	if dockerConfig == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		dockerConfig = filepath.Join(home, ".docker")
	}
	global := filepath.Join(t.TempDir(), "global.toml")
	testhelper.WriteFile(t, global, "")
	resolve := func(dir, want string, stale bool) docker.RuntimeResolution {
		t.Helper()
		cmd := exec.Command(binary, "resolve", "--json", "--service", "app", "--check-update")
		cmd.Dir = dir
		cmd.Env = append(slotDiscoveryEnv(), "GROVE_CONFIG="+global, "GROVE_LOG=1", "HOME="+readOnlyHome, "DOCKER_CONFIG="+dockerConfig)
		if stale {
			cmd.Env = append(cmd.Env, "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME=unrelated-agent-99")
		}
		out, err := cmd.Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				t.Fatalf("resolve: %v: %s", err, ee.Stderr)
			}
			t.Fatal(err)
		}
		var result docker.RuntimeResolution
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("JSON: %s", out)
		}
		if result.SchemaVersion != 1 || result.State != want {
			t.Fatalf("resolve: %s", out)
		}
		return result
	}
	resolve(repo, "missing", false)
	mainProject := start("-main", repo, "/workspace")
	r := resolve(repo, "running", false)
	if r.Checkout.Path != repo || r.Runtime == nil || r.Runtime.MountSource != repo || r.Runtime.ContainerPath != "/workspace" || r.Runtime.ComposeProject != mainProject {
		t.Fatalf("identity: %+v", r)
	}
	resolve(linked, "missing", true) // the main checkout's runtime is never selected
	wrongProject := start("-wrong", linked, "/wrong")
	resolve(linked, "missing", true)
	compose(wrongProject, linked, "/wrong", "down", "--timeout", "1")
	linkedProject := start("-linked", linked, "/workspace")
	sub := filepath.Join(linked, "sub", "deep")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	r = resolve(sub, "running", true)
	if r.Checkout.Path != linked || r.Runtime == nil || r.Runtime.MountSource != linked || r.Runtime.ComposeProject != linkedProject {
		t.Fatalf("linked identity: %+v", r)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(linked, alias); err != nil {
		t.Fatal(err)
	}
	r = resolve(alias, "running", false)
	if r.Checkout.Path != linked {
		t.Fatalf("symlink root = %s", r.Checkout.Path)
	}
	compose(linkedProject, linked, "/workspace", "stop", "--timeout", "1")
	resolve(sub, "stopped", true)
	duplicate := start("-duplicate", linked, "/workspace")
	r = resolve(sub, "ambiguous", true)
	if r.Runtime != nil {
		t.Fatal("ambiguous runtime selected")
	}
	compose(duplicate, linked, "/workspace", "down", "--timeout", "1")
	compose(linkedProject, linked, "/workspace", "down", "--timeout", "1")
	resolve(sub, "missing", true)
	entries, err := os.ReadDir(readOnlyHome)
	if err != nil || len(entries) != 0 {
		t.Fatalf("resolver wrote to home: %v, %v", entries, err)
	}
	after, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil || string(before) != string(after) {
		t.Fatal("resolve changed git excludes")
	}
}

func TestResolveStructuredFailures(t *testing.T) {
	binary := buildGroveBinary(t)
	for _, scenario := range []string{"daemon", "inspect", "invalid-config", "invalid-target", "service-required", "remote"} {
		t.Run(scenario, func(t *testing.T) {
			repo := testhelper.SetupRailsFixture(t)
			fake := t.TempDir()
			script := "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nexit 1\n"
			if scenario == "inspect" {
				script = "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nif [ \"$1\" = ps ]; then echo fake-id; exit 0; fi\nexit 1\n"
			}
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), script)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
				t.Fatal(err)
			}
			if scenario == "invalid-config" {
				testhelper.WriteFile(t, filepath.Join(repo, ".grove", "config.toml"), "invalid = [")
			}
			if scenario == "invalid-target" {
				testhelper.WriteFile(t, filepath.Join(repo, ".grove", "config.toml"), "[plugins.docker.external]\nmount_dest = \"relative\"\n")
			}
			args := []string{"resolve", "--json"}
			if scenario != "service-required" {
				args = append(args, "--service", "app")
			}
			cmd := exec.Command(binary, args...)
			cmd.Dir = repo
			cmd.Env = append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"))
			if scenario == "remote" {
				cmd.Env = append(cmd.Env, "DOCKER_HOST=tcp://example.invalid:2375", "DOCKER_CONTEXT=")
			}
			out, err := cmd.Output()
			ee, ok := err.(*exec.ExitError)
			if !ok || len(out) != 0 {
				t.Fatalf("expected error and empty stdout, got %s, %v", out, err)
			}
			var failure struct {
				Error bool
				Code  int
			}
			if err := json.Unmarshal(ee.Stderr, &failure); err != nil || !failure.Error || failure.Code != ee.ExitCode() {
				t.Fatalf("structured error: %s", ee.Stderr)
			}
		})
	}
}
