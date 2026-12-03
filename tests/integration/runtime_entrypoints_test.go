//go:build integration && !windows

package integration_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestVerifiedRuntimeEntrypointsDocker(t *testing.T) {
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	pool := t.TempDir()
	namespace := fmt.Sprintf("grove-ops-%x", sha256.Sum256([]byte(pool)))[:28]
	transactionConfig(t, repo, pool, namespace, "stacks/template.yml")
	template := filepath.Join(pool, "stacks", "template.yml")
	testhelper.WriteFile(t, template, `services:
  app:
    image: alpine:3.22
    stop_grace_period: 1s
    entrypoint: [sh, -c]
    command:
      - |
        printf '%s\n' '#!/bin/sh' 'exec /bin/sh "$$@"' > /usr/local/bin/bash
        chmod +x /usr/local/bin/bash
        echo checkout-log
        sleep 300
    volumes:
      - type: bind
        source: ${APP_DIR}
        target: /transaction-checkout
`)

	root := filepath.Join(filepath.Dir(repo), "owned")
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "owned", root)
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	compose := func(project, source string, args ...string) {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compose: %v %s", err, out)
		}
	}
	project := namespace + "-agent-1"
	sentinel := namespace + "-sentinel"
	t.Cleanup(func() { compose(project, repo, "down", "--timeout", "1") })
	t.Cleanup(func() { compose(sentinel, repo, "down", "--timeout", "1") })
	compose(project, root, "up", "-d")
	compose(sentinel, t.TempDir(), "up", "-d")
	snapshot := func(project string) string {
		t.Helper()
		cmd := exec.Command("docker", "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.State}}", "--filter", "label=com.docker.compose.project="+project)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	own, safe := snapshot(project), snapshot(sentinel)
	realDocker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := t.TempDir()
	marker := filepath.Join(wrapper, "unsafe")
	testhelper.WriteFile(t, filepath.Join(wrapper, "docker"), `#!/bin/sh
case "$1" in
 exec|restart|logs)
  verified=0
  for argument in "$@"; do if [ "$argument" = "$OWN_CONTAINER_ID" ]; then verified=1; fi; done
  if [ "$verified" != 1 ]; then touch "$UNSAFE_MARKER"; exit 1; fi;;
 compose)
  if [ "$FAIL_DOWN" = 1 ]; then
   for argument in "$@"; do if [ "$argument" = down ]; then exit 1; fi; done
  fi;;
esac
exec "$REAL_DOCKER" "$@"
`)
	if err := os.Chmod(filepath.Join(wrapper, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	env := append(slotDiscoveryEnv(), "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME="+sentinel, "REAL_DOCKER="+realDocker, "OWN_CONTAINER_ID="+strings.Fields(own)[0], "UNSAFE_MARKER="+marker, "PATH="+wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	runAt := func(dir string, fail bool, extra []string, args ...string) string {
		t.Helper()
		if len(args) > 0 && args[0] == "to" && dir == repo {
			testhelper.RunGit(t, repo, "add", "-A", ".grove")
			testhelper.RunGit(t, repo, "commit", "--allow-empty", "-qm", "Configure generic hooks")
		}
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Env = append(append([]string(nil), env...), extra...)
		out, err := cmd.CombinedOutput()
		if (err != nil) != fail {
			t.Fatalf("grove %v: %v %s", args, err, out)
		}
		return string(out)
	}
	envFile := filepath.Join(pool, ".env")
	testhelper.WriteFile(t, envFile, "APP_DIR=unchanged\n")

	run := func(fail bool, args ...string) string { t.Helper(); return runAt(sub, fail, nil, args...) }

	// Lost ledger: unique verified runtime identity still routes read-only logs.
	if out := run(false, "logs", "app", "--follow=false"); !strings.Contains(out, "checkout-log") {
		t.Fatal("wrong logs")
	}
	run(false, "restart", "app")
	if snapshot(project) != own || snapshot(sentinel) != safe {
		t.Fatal("restart retargeted runtime")
	}
	// The same native routes work without any slot/project shell exports.
	staleEnv := append([]string(nil), env...)
	env = nil
	for _, item := range staleEnv {
		if !strings.HasPrefix(item, "AGENT_SLOT=") && !strings.HasPrefix(item, "COMPOSE_PROJECT_NAME=") {
			env = append(env, item)
		}
	}
	freshEnv := append([]string(nil), env...)
	run(false, "logs", "app", "--follow=false")
	run(false, "restart", "app")
	env = staleEnv
	compose(project, root, "stop")
	run(false, "logs", "app", "--follow=false")
	run(true, "restart", "app")
	// Corrupt ownership must not fall back to the shared stack.
	ledger := filepath.Join(pool, "stacks", ".slots.json")
	testhelper.WriteFile(t, ledger, "{")
	run(true, "logs", "app", "--follow=false")
	run(true, "restart", "app")
	if snapshot(sentinel) != safe {
		t.Fatal("sentinel changed")
	}
	// Resume a known stopped runtime and exercise a required typed exec hook.
	testhelper.WriteFile(t, ledger, "[]")
	run(false, "up")
	testhelper.WriteFile(t, filepath.Join(repo, ".grove", "hooks.toml"), `[[hooks.post_switch]]
type = "docker:compose"
mode = "exec"
service = "app"
command = "printf hook-owned"
on_failure = "fail"
`)
	if out := runAt(repo, false, nil, "to", "owned", "--up", "--no-tmux", "--json"); !strings.Contains(out, "hook-owned") {
		t.Fatal("verified exec hook did not run")
	}
	env = freshEnv
	if out := runAt(repo, false, nil, "to", "owned", "--up", "--no-tmux", "--json"); !strings.Contains(out, "hook-owned") {
		t.Fatal("unset-env exec hook did not run")
	}
	// Self-switch uses known ownership and never repoints shared env.
	run(false, "to", "owned", "--up", "--no-tmux", "--json")
	env = staleEnv
	// First allocation on an unrelated target still requires explicit isolated up.
	run(true, "to", filepath.Base(repo), "--up", "--no-tmux", "--json")
	// Unsupported mutation paths visibly refuse instead of invoking raw Compose.
	for _, kind := range []string{"run", "raw"} {
		hook := `[[hooks.post_switch]]
type = "docker:compose"
mode = "run"
service = "app"
command = "true"
on_failure = "fail"
`
		if kind == "raw" {
			hook = `[[hooks.post_switch]]
type = "docker:exec"
container = "ignored-name"
command = "true"
on_failure = "fail"
`
		}
		testhelper.WriteFile(t, filepath.Join(repo, ".grove", "hooks.toml"), hook)
		runAt(repo, true, nil, "to", "owned", "--up", "--no-tmux", "--json")
	}
	if err := os.Remove(filepath.Join(repo, ".grove", "hooks.toml")); err != nil {
		t.Fatal(err)
	}
	// Teardown failure is fatal to removal; its exact reservation and checkout survive.
	before, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	runAt(repo, true, []string{"FAIL_DOWN=1"}, "rm", "owned", "--force", "--keep-branch")
	if _, err := os.Stat(root); err != nil {
		t.Fatal("failed teardown removed checkout")
	}
	if after, err := os.ReadFile(ledger); err != nil || string(after) != string(before) {
		t.Fatal("failed teardown released reservation")
	}
	if snapshot(project) != own {
		t.Fatal("failed teardown changed runtime")
	}
	// Removal must not stop a protected Git-locked checkout either.
	testhelper.RunGit(t, repo, "worktree", "lock", root)
	runAt(repo, true, nil, "rm", "owned", "--force", "--keep-branch")
	if snapshot(project) != own {
		t.Fatal("locked checkout runtime stopped")
	}
	testhelper.RunGit(t, repo, "worktree", "unlock", root)
	// Hold Git removal in flight. Concurrent startup must wait for teardown AND
	// checkout deletion, then fail rather than recreate an orphaned runtime.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, filepath.Join(wrapper, "git"), `#!/bin/sh
if [ "$1" = worktree ] && [ "$2" = remove ] && [ -n "$GIT_REMOVE_GATE" ]; then
 touch "$GIT_REMOVE_GATE/entered"
 while [ ! -f "$GIT_REMOVE_GATE/release" ]; do sleep 0.01; done
fi
exec "$REAL_GIT" "$@"
`)
	if err := os.Chmod(filepath.Join(wrapper, "git"), 0755); err != nil {
		t.Fatal(err)
	}
	env = append(freshEnv, "REAL_GIT="+realGit)
	gate := t.TempDir()
	t.Cleanup(func() { testhelper.WriteFile(t, filepath.Join(gate, "release"), "") })
	removal := startTransaction(t, binary, repo, append(append([]string(nil), env...), "GIT_REMOVE_GATE="+gate), "rm", "owned", "--force", "--keep-branch")
	waitTransaction(t, func() bool { _, err := os.Stat(filepath.Join(gate, "entered")); return err == nil })
	startup := startTransaction(t, binary, sub, env, "up")
	waitTransaction(t, func() bool { return strings.Contains(startup.text(), "Waiting for another Grove lifecycle operation") })
	testhelper.WriteFile(t, filepath.Join(gate, "release"), "")
	finishTransaction(t, removal, false)
	finishTransaction(t, startup, true)
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("checkout survived successful removal")
	}
	if snapshot(project) != "" || snapshot(sentinel) != safe {
		t.Fatal("removal orphaned or retargeted runtime")
	}
	if data, err := os.ReadFile(envFile); err != nil || string(data) != "APP_DIR=unchanged\n" {
		t.Fatal("shared env changed")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("operation used mutable or foreign identity")
	}
}

func TestAutomaticCheckoutLifecycleDocker(t *testing.T) {
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	pool := t.TempDir()
	namespace := fmt.Sprintf("grove-auto-%x", sha256.Sum256([]byte(pool)))[:29]
	transactionConfig(t, repo, pool, namespace, "stacks/template.yml")
	cfgPath := filepath.Join(repo, ".grove", "config.toml")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, cfgPath, strings.Replace(string(data), "[plugins.docker]\n", "[switch]\ncontainer_switch = \"auto\"\n[plugins.docker]\nauto_stop = true\nauto_start = true\n", 1))
	template := filepath.Join(pool, "stacks", "template.yml")
	testhelper.WriteFile(t, template, "services:\n  app:\n    image: alpine:3.22\n    command: [sleep, '300']\n    stop_grace_period: 1s\n    volumes:\n      - ${APP_DIR}:/transaction-checkout\n")
	testhelper.RunGit(t, repo, "add", ".grove/config.toml")
	testhelper.RunGit(t, repo, "rm", "--cached", "--ignore-unmatch", ".grove/state.json")
	testhelper.RunGit(t, repo, "commit", "-qm", "Configure generic stacks")
	root := filepath.Join(filepath.Dir(repo), "second")
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "second", root)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{namespace + "-agent-1", namespace + "-agent-2"} {
		t.Cleanup(func() {
			cmd := exec.Command("docker", "compose", "-p", project, "-f", template, "down", "--timeout", "1")
			cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+repo)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("cleanup: %v %s", err, out)
			}
		})
	}
	run := func(dir string, fail bool, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Env = append(slotDiscoveryEnv(), "AGENT_SLOT=88", "COMPOSE_PROJECT_NAME=unrelated")
		out, err := cmd.CombinedOutput()
		if (err != nil) != fail {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		return string(out)
	}
	identity := func(dir string) string {
		t.Helper()
		cmd := exec.Command(binary, "resolve", "--json", "--service", "app")
		cmd.Dir = dir
		cmd.Env = append(slotDiscoveryEnv(), "AGENT_SLOT=88", "COMPOSE_PROJECT_NAME=unrelated")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var result any
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	// Auto-up cannot create a shared stack when first isolated intent is absent.
	if out := run(repo, true, "new", "fresh", "--up", "--no-tmux", "--json"); !strings.Contains(out, "grove up --isolated") {
		t.Fatal(out)
	}
	run(repo, false, "up", "--isolated")
	run(sub, false, "up", "--isolated")
	second := identity(sub)
	// The previous canonical checkout is stopped, not the stale exported slot.
	run(repo, false, "to", "second", "--no-tmux", "--json")
	if identity(sub) != second || !strings.Contains(identity(repo), `"state":"missing"`) {
		t.Fatal("switch retargeted runtime")
	}
	// Self-switch must not stop/recreate its own runtime.
	run(sub, false, "to", "second", "--no-tmux", "--json")
	if identity(sub) != second {
		t.Fatal("self-switch replaced runtime")
	}
	// Switching back resumes remembered intent and stops only the source tree.
	run(sub, false, "to", filepath.Base(repo), "--no-tmux", "--json")
	if !strings.Contains(identity(repo), `"state":"running"`) || !strings.Contains(identity(sub), `"state":"missing"`) {
		t.Fatal("automatic lifecycle did not follow actual checkouts")
	}
	run(repo, false, "down")
}
