//go:build integration && !windows

package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lost-in-the/grove/internal/testhelper"
	"github.com/lost-in-the/grove/plugins/docker"
)

type transactionProcess struct {
	cmd    *exec.Cmd
	output *os.File
	done   chan error
}

// waitTransaction waits for an observable synchronization event, not a guessed delay.
func waitTransaction(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if ready() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("transaction synchronization timed out")
		case <-tick.C:
		}
	}
}

func startTransaction(t *testing.T, binary, repo string, env []string, args ...string) *transactionProcess {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = repo
	cmd.Env = env
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	p := &transactionProcess{cmd: cmd, output: out, done: make(chan error, 1)}
	go func() { p.done <- cmd.Wait(); cancel() }()
	t.Cleanup(func() { cancel(); _ = out.Close() })
	return p
}

func (p *transactionProcess) text() string {
	b, _ := os.ReadFile(p.output.Name())
	return string(b)
}

func finishTransaction(t *testing.T, p *transactionProcess, wantError bool) {
	t.Helper()
	select {
	case err := <-p.done:
		if (err != nil) != wantError {
			t.Fatalf("transaction error=%v: %s", err, p.text())
		}
	case <-time.After(45 * time.Second):
		t.Fatal("transaction did not finish")
	}
}

func transactionConfig(t *testing.T, repo, root, project, template string) {
	t.Helper()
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
mount_dest = "/transaction-checkout"
[plugins.docker.external.agent]
enabled = true
max_slots = 5
services = ["app"]
template_path = %q
`, project, root, template))
}

func transactionSlot(t *testing.T, root, template string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.Dir(template), ".slots.json"))
	if err != nil {
		t.Fatal(err)
	}
	var slots []docker.SlotInfo
	if err := json.Unmarshal(data, &slots); err != nil || len(slots) != 1 {
		t.Fatalf("slots: %s (%v)", data, err)
	}
	return slots[0].Slot
}

func TestLifecycleTransactionSerializesSeparateLedgers(t *testing.T) {
	for _, scenario := range []string{"success", "compose-failure", "parent-killed"} {
		t.Run(scenario, func(t *testing.T) {
			binary := buildGroveBinary(t)
			root := t.TempDir()
			home := t.TempDir()
			gate := t.TempDir()
			fake := t.TempDir()
			script := `#!/bin/sh
case "$1" in
 context) echo unix:///test/docker.sock; exit 0;;
 ps) exit 0;;
 compose)
  project=""
  previous=""
  for argument in "$@"; do
   if [ "$previous" = "-p" ]; then project="$argument"; fi
   previous="$argument"
  done
  touch "$TEST_GATE/$project"
  while [ ! -f "$TEST_GATE/release" ]; do sleep 0.01; done
  if [ "$TEST_FAIL" = 1 ]; then exit 1; fi
  exit 0;;
esac
exit 1
`
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), script)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
				t.Fatal(err)
			}
			a, b := testhelper.SetupRailsFixture(t), testhelper.SetupRailsFixture(t)
			transactionConfig(t, a, root, "sample-a", "one/template.yml")
			transactionConfig(t, b, root, "sample-b", "two/template.yml")
			for _, dir := range []string{"one", "two"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			env := append(slotDiscoveryEnv(), "HOME="+home, "TEST_GATE="+gate, "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKER_HOST=unix:///test/docker.sock", "DOCKER_CONTEXT=")
			release := func() { testhelper.WriteFile(t, filepath.Join(gate, "release"), "") }
			t.Cleanup(release)
			firstEnv := append([]string(nil), env...)
			if scenario == "compose-failure" {
				firstEnv = append(firstEnv, "TEST_FAIL=1")
			}
			first := startTransaction(t, binary, a, firstEnv, "up", "--isolated")
			waitTransaction(t, func() bool { _, err := os.Stat(filepath.Join(gate, "sample-a-agent-1")); return err == nil })
			if scenario == "parent-killed" {
				if err := first.cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				finishTransaction(t, first, true)
			}
			second := startTransaction(t, binary, b, env, "up", "--isolated")
			waitTransaction(t, func() bool {
				entries, _ := os.ReadDir(gate)
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), "sample-b-agent-") {
						return true
					}
				}
				return strings.Contains(second.text(), "Waiting for another Grove lifecycle operation")
			})
			entered := false
			entries, _ := os.ReadDir(gate)
			for _, e := range entries {
				entered = entered || strings.HasPrefix(e.Name(), "sample-b-agent-")
			}
			release()
			if scenario != "parent-killed" {
				finishTransaction(t, first, scenario == "compose-failure")
			}
			finishTransaction(t, second, false)
			if entered {
				t.Error("second Compose entered while first transaction was held")
			}
			if aSlot, bSlot := transactionSlot(t, root, "one/template.yml"), transactionSlot(t, root, "two/template.yml"); aSlot == bSlot {
				t.Fatalf("separate ledgers claimed the same slot %d", aSlot)
			}
			if bytes.Contains([]byte(second.text()), []byte("panic")) {
				t.Fatal("unexpected panic")
			}
		})
	}
}

func TestLifecycleTransactionRealDocker(t *testing.T) {
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	realDocker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	pool := t.TempDir()
	namespace := fmt.Sprintf("grove-tx-%x", sha256.Sum256([]byte(pool)))[:28]
	wrapper := t.TempDir()
	script := `#!/bin/sh
if [ "$TEST_DAEMON_FAIL" = 1 ]; then exit 1; fi
if [ "$1" = compose ]; then
 action=""
 for argument in "$@"; do
  case "$argument" in up|down) action="$argument";; esac
 done
 if [ "$TEST_FAIL_COMPOSE" = 1 ] && [ "$action" = up ]; then exit 1; fi
 if [ -n "$TEST_GATE" ] && [ "$action" = "$TEST_ACTION" ]; then
  touch "$TEST_GATE/entered"
  while [ ! -f "$TEST_GATE/release" ]; do sleep 0.01; done
 fi
fi
exec "$REAL_DOCKER" "$@"
`
	testhelper.WriteFile(t, filepath.Join(wrapper, "docker"), script)
	if err := os.Chmod(filepath.Join(wrapper, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	env := append(slotDiscoveryEnv(), "REAL_DOCKER="+realDocker, "PATH="+wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	repos := []string{testhelper.SetupRailsFixture(t), testhelper.SetupRailsFixture(t), testhelper.SetupRailsFixture(t)}
	templates := []string{"one/template.yml", "two/template.yml", "three/template.yml"}
	projects := []string{namespace + "-a", namespace + "-b", namespace + "-c"}
	for i := range repos {
		transactionConfig(t, repos[i], pool, projects[i], templates[i])
		testhelper.WriteFile(t, filepath.Join(pool, templates[i]), fmt.Sprintf("services:\n  app:\n    image: alpine:3.22\n    container_name: %s-slot-${AGENT_SLOT}\n    stop_grace_period: 1s\n    command: [sleep, '300']\n    volumes:\n      - type: bind\n        source: ${APP_DIR}\n        target: /transaction-checkout\n", namespace))
	}
	compose := func(project, source string, slot int, args ...string) {
		t.Helper()
		cmd := exec.Command(realDocker, append([]string{"compose", "-p", project, "-f", filepath.Join(pool, templates[0])}, args...)...)
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source, fmt.Sprintf("AGENT_SLOT=%d", slot))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compose: %v: %s", err, out)
		}
	}
	sentinel := namespace + "-sentinel"
	compose(sentinel, t.TempDir(), 99, "up", "-d")
	t.Cleanup(func() { compose(sentinel, pool, 99, "down", "--timeout", "1") })
	for _, project := range projects {
		for slot := 1; slot <= 5; slot++ {
			t.Cleanup(func() { compose(fmt.Sprintf("%s-agent-%d", project, slot), pool, slot, "down", "--timeout", "1") })
		}
	}
	run := func(i int, wantError bool, extra []string, args ...string) {
		t.Helper()
		process := startTransaction(t, binary, repos[i], append(append([]string(nil), env...), extra...), args...)
		finishTransaction(t, process, wantError)
	}
	resolve := func(i int, want string) string {
		t.Helper()
		cmd := exec.Command(binary, "resolve", "--json", "--service", "app")
		cmd.Dir = repos[i]
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		var r docker.RuntimeResolution
		if err := json.Unmarshal(out, &r); err != nil || r.State != want {
			t.Fatalf("runtime: %s", out)
		}
		if r.Runtime != nil {
			return r.Runtime.ContainerID
		}
		return ""
	}
	contend := func(firstRepo, secondRepo int, firstArgs, secondArgs []string, killParent bool) {
		t.Helper()
		gate := t.TempDir()
		release := func() { testhelper.WriteFile(t, filepath.Join(gate, "release"), "") }
		t.Cleanup(release)
		firstEnv := append(append([]string(nil), env...), "TEST_GATE="+gate, "TEST_ACTION="+firstArgs[0])
		first := startTransaction(t, binary, repos[firstRepo], firstEnv, firstArgs...)
		waitTransaction(t, func() bool { _, err := os.Stat(filepath.Join(gate, "entered")); return err == nil })
		if killParent {
			if err := first.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			finishTransaction(t, first, true)
		}
		second := startTransaction(t, binary, repos[secondRepo], env, secondArgs...)
		waitTransaction(t, func() bool { return strings.Contains(second.text(), "Waiting for another Grove lifecycle operation") })
		release()
		if !killParent {
			finishTransaction(t, first, false)
		}
		finishTransaction(t, second, false)
	}
	// Separate project namespaces and ledgers, same resource pool and pinned names.
	contend(0, 1, []string{"up", "--isolated"}, []string{"up", "--isolated"}, false)
	if a, b := transactionSlot(t, pool, templates[0]), transactionSlot(t, pool, templates[1]); a != 1 || b != 2 {
		t.Fatalf("slots %d, %d", a, b)
	}
	aID, bID := resolve(0, "running"), resolve(1, "running")
	// Same checkout concurrent up is serialized and leaves one unchanged container.
	contend(0, 0, []string{"up"}, []string{"up"}, false)
	if resolve(0, "running") != aID {
		t.Fatal("same-checkout startup replaced runtime")
	}
	// Up/down contention releases only that checkout's claim.
	contend(0, 0, []string{"up"}, []string{"down"}, false)
	resolve(0, "missing")
	if resolve(1, "running") != bID {
		t.Fatal("other checkout allocation changed")
	}
	// A failed Compose start keeps slot 1 unavailable to a third independent ledger.
	run(0, true, []string{"TEST_FAIL_COMPOSE=1"}, "up")
	run(2, false, nil, "up", "--isolated")
	if n := transactionSlot(t, pool, templates[2]); n != 3 {
		t.Fatalf("failed reservation was reused: slot %d", n)
	}
	run(0, false, nil, "up")
	aID = resolve(0, "running")
	// Hard-kill the parent while Compose is gated. Its child must retain the lock.
	contend(0, 1, []string{"up"}, []string{"up"}, true)
	run(0, false, nil, "up")
	if resolve(0, "running") != aID || resolve(1, "running") != bID {
		t.Fatal("interruption stole or duplicated ownership")
	}
	// Unknown daemon state cannot release claims or mutate a sentinel.
	run(0, true, []string{"TEST_DAEMON_FAIL=1"}, "down")
	if resolve(0, "running") != aID {
		t.Fatal("daemon error changed ownership")
	}
	// Neither corrupt shared state nor duplicate ownership can authorize mutation.
	claimsFile := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
	claims, err := os.ReadFile(claimsFile)
	if err != nil {
		t.Fatal(err)
	}
	var registry struct {
		Version int               `json:"version"`
		Claims  []json.RawMessage `json:"claims"`
	}
	if err := json.Unmarshal(claims, &registry); err != nil || len(registry.Claims) == 0 {
		t.Fatal("missing shared claims")
	}
	registry.Claims = append(registry.Claims, registry.Claims[0])
	conflicting, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"{", string(conflicting)} {
		testhelper.WriteFile(t, claimsFile, invalid)
		run(0, true, nil, "up")
		run(0, true, nil, "down")
		if resolve(0, "running") != aID || resolve(1, "running") != bID {
			t.Fatal("invalid registry changed runtime identity")
		}
	}
	testhelper.WriteFile(t, claimsFile, string(claims))
	for i := range repos {
		run(i, false, nil, "down")
	}
	check := exec.Command(realDocker, "inspect", "--format", "{{.State.Running}}", namespace+"-slot-99")
	if out, err := check.Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		t.Fatal("sentinel changed")
	}
}
