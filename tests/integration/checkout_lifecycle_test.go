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

func TestCheckoutLifecycleFreshProcess(t *testing.T) {
	isolateLifecycleHome(t)
	requireDocker(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	checkout := filepath.Join(filepath.Dir(repo), "sample-linked")
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "linked", checkout)
	sub := filepath.Join(checkout, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	namespace := fmt.Sprintf("grove-life-%x", sha256.Sum256([]byte(repo)))[:30]
	template := filepath.Join(repo, "stacks", "template.yml")
	testhelper.WriteFile(t, template, "services:\n  app:\n    image: alpine:3.22\n    stop_grace_period: 1s\n    command: [sleep, '300']\n    volumes:\n      - type: bind\n        source: ${APP_DIR}\n        target: /checkout-lifecycle\n")
	testhelper.WriteFile(t, filepath.Join(repo, ".grove", "config.toml"), fmt.Sprintf(`
project_name = %q
[mux]
backend = "off"
[plugins.docker]
mode = "external"
[plugins.docker.external]
path = %q
env_var = "APP_DIR"
services = ["app"]
mount_dest = "/checkout-lifecycle"
[plugins.docker.external.agent]
enabled = true
max_slots = 3
services = ["app"]
template_path = "stacks/template.yml"
`, namespace, repo))
	envFile := filepath.Join(repo, ".env")
	testhelper.WriteFile(t, envFile, "APP_DIR="+repo+"\n")
	originalEnv, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	compose := func(project, source string, args ...string) {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Dir = repo
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compose: %v: %s", err, out)
		}
	}
	// Shared stack stays on the main checkout throughout every isolated operation.
	shared := namespace + "-shared"
	compose(shared, repo, "up", "-d")
	t.Cleanup(func() { compose(shared, repo, "down", "--timeout", "1") })
	for _, slot := range []int{1, 2, 3} {
		project := fmt.Sprintf("%s-agent-%d", namespace, slot)
		t.Cleanup(func() { compose(project, checkout, "down", "--timeout", "1") })
	}
	run := func(wantError bool, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = sub
		cmd.Env = append(slotDiscoveryEnv(), "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME="+shared)
		out, err := cmd.CombinedOutput()
		if (err != nil) != wantError {
			t.Fatalf("grove %v: %v: %s", args, err, out)
		}
		return out
	}
	resolve := func(want string) string {
		t.Helper()
		out := run(false, "resolve", "--json", "--service", "app")
		var r docker.RuntimeResolution
		if err := json.Unmarshal(out, &r); err != nil || r.State != want {
			t.Fatalf("resolution: %s", out)
		}
		if r.Runtime != nil {
			return r.Runtime.ContainerID
		}
		return ""
	}
	run(false, "up", "--isolated")
	originalID := resolve("running")
	run(false, "up") // resumes existing reservation without agent mode
	if id := resolve("running"); id != originalID {
		t.Fatal("idempotent up replaced container")
	}
	run(false, "down")
	run(false, "down") // must not fall through to shared teardown
	resolve("missing")
	run(false, "up") // stopped intent resumes isolated mode
	resolve("running")
	ledger := filepath.Join(repo, "stacks", ".slots.json")
	saved, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	// A broken ledger must block both lifecycle commands, not imply shared mode.
	testhelper.WriteFile(t, ledger, "{")
	run(true, "down")
	run(true, "up")
	testhelper.WriteFile(t, ledger, string(saved))
	resolve("running")
	// Unknown Docker state and failed teardown must retain the reservation.
	realDocker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"daemon", "teardown"} {
		t.Run(failure, func(t *testing.T) {
			fake := t.TempDir()
			script := "#!/bin/sh\nexit 1\n"
			if failure == "teardown" {
				script = "#!/bin/sh\nif [ \"$1\" = compose ]; then exit 1; fi\nexec \"$REAL_DOCKER\" \"$@\"\n"
			}
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), script)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("REAL_DOCKER", realDocker)
			t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
			run(true, "down")
			if failure == "daemon" {
				run(true, "up")
			}
			retained, err := os.ReadFile(ledger)
			if err != nil || string(retained) != string(saved) {
				t.Fatal("failure lost or changed reservation")
			}
		})
	}
	resolve("running")
	// Legacy basename-only records can be upgraded from observed mount identity.
	var legacy []docker.SlotInfo
	if err := json.Unmarshal(saved, &legacy); err != nil {
		t.Fatal(err)
	}
	for i := range legacy {
		legacy[i].CheckoutPath = ""
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, ledger, string(raw))
	if err := os.Remove(ledger + ".intents"); err != nil {
		t.Fatal(err)
	}
	run(false, "up")
	// Missing ledger: recover only from unique observed checkout identity.
	testhelper.WriteFile(t, ledger, "[]")
	if err := os.Remove(ledger + ".intents"); err != nil {
		t.Fatal(err)
	}
	run(false, "down")
	run(false, "up")
	resolve("running")
	// Conflicting mount under the expected project is never rewritten/deleted.
	compose(namespace+"-agent-1", repo, "up", "-d")
	run(true, "down")
	run(true, "up")
	compose(namespace+"-agent-1", checkout, "up", "-d")
	resolve("running")
	// Multiple matching projects must not be selected arbitrarily.
	compose(namespace+"-agent-2", checkout, "up", "-d")
	run(true, "down")
	run(true, "up")
	compose(namespace+"-agent-2", checkout, "down", "--timeout", "1")
	// Runtime gone but canonical reservation remains: cleanup/restart are idempotent.
	compose(namespace+"-agent-1", checkout, "down", "--timeout", "1")
	run(false, "down")
	run(false, "down")
	run(false, "up")
	resolve("running")
	run(false, "down")
	// With no checkout-owned isolated intent, down must not target shared.
	noOwner := exec.Command(binary, "down")
	noOwner.Dir = repo
	noOwner.Env = slotDiscoveryEnv()
	if out, err := noOwner.CombinedOutput(); err == nil {
		t.Fatalf("shared fallback accepted: %s", out)
	}
	after, err := os.ReadFile(envFile)
	if err != nil || string(after) != string(originalEnv) {
		t.Fatal("shared env file changed")
	}
	cmd := exec.Command("docker", "compose", "-p", shared, "-f", template, "ps", "-q", "--status", "running")
	cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+repo)
	if out, err := cmd.Output(); err != nil || len(out) == 0 {
		t.Fatal("shared stack was stopped")
	}
}
