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
	"github.com/lost-in-the/grove/plugins/docker"
)

func TestLifecycleLegacyEnrollmentRealDocker(t *testing.T) {
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	realDocker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	repo := testhelper.SetupRailsFixture(t)
	pool := t.TempDir()
	namespace := fmt.Sprintf("grove-enroll-%x", sha256.Sum256([]byte(pool)))[:28]
	template := filepath.Join(pool, "stacks", "template.yml")
	transactionConfig(t, repo, pool, namespace, "stacks/template.yml")
	testhelper.WriteFile(t, template, "services:\n  app:\n    image: alpine:3.22\n    stop_grace_period: 1s\n    command: [sleep, '300']\n    volumes:\n      - type: bind\n        source: ${APP_DIR}\n        target: /transaction-checkout\n")
	roots := []string{}
	for _, name := range []string{"running", "stopped", "new"} {
		root := filepath.Join(filepath.Dir(repo), name)
		testhelper.RunGit(t, repo, "worktree", "add", "-b", name, root)
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, canonical)
	}
	compose := func(project, source string, args ...string) {
		t.Helper()
		cmd := exec.Command(realDocker, append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compose: %v: %s", err, out)
		}
	}
	for slot := 1; slot <= 4; slot++ {
		project := fmt.Sprintf("%s-agent-%d", namespace, slot)
		t.Cleanup(func() { compose(project, repo, "down", "--timeout", "1") })
	}
	sentinel := namespace + "-sentinel"
	t.Cleanup(func() { compose(sentinel, repo, "down", "--timeout", "1") })
	compose(namespace+"-agent-1", roots[0], "up", "-d")
	compose(namespace+"-agent-2", roots[1], "up", "-d")
	compose(namespace+"-agent-2", roots[1], "stop")
	compose(sentinel, t.TempDir(), "up", "-d")
	snapshot := func(project string) string {
		t.Helper()
		cmd := exec.Command(realDocker, "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.State}}", "--filter", "label=com.docker.compose.project="+project)
		if out, err := cmd.Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
		t.Fatal("snapshot failed")
		return ""
	}
	before := []string{snapshot(namespace + "-agent-1"), snapshot(namespace + "-agent-2"), snapshot(sentinel)}
	canonical, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	records := []docker.SlotInfo{
		{Slot: 1, Worktree: filepath.Base(roots[0])},
		{Slot: 2, Worktree: filepath.Base(roots[1])},
		{Slot: 3, Worktree: filepath.Base(canonical), CheckoutPath: canonical},
	}
	ledger := filepath.Join(pool, "stacks", ".slots.json")
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, ledger, string(data))
	intents, err := json.Marshal([]docker.SlotInfo{{Worktree: filepath.Base(roots[2]), CheckoutPath: roots[2]}})
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, ledger+".intents", string(intents))
	envFile := filepath.Join(pool, ".env")
	testhelper.WriteFile(t, envFile, "APP_DIR=unchanged\n")
	wrapper := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(wrapper, "docker"), `#!/bin/sh
if [ "$1" = compose ]; then
 previous=""
 project=""
 for argument in "$@"; do
  if [ "$previous" = -p ]; then project="$argument"; fi
  previous="$argument"
 done
 if [ "$project" != "$ALLOWED_PROJECT" ]; then
  touch "$FORBIDDEN_COMPOSE"
  exit 1
 fi
fi
exec "$REAL_DOCKER" "$@"
`)
	if err := os.Chmod(filepath.Join(wrapper, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(wrapper, "forbidden")
	sub := filepath.Join(roots[2], "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	env := append(slotDiscoveryEnv(), "REAL_DOCKER="+realDocker, "ALLOWED_PROJECT="+namespace+"-agent-4", "FORBIDDEN_COMPOSE="+marker, "PATH="+wrapper+string(os.PathListSeparator)+os.Getenv("PATH"), "AGENT_SLOT=1", "COMPOSE_PROJECT_NAME="+sentinel)
	// Inconsistent historical data remains blocked without enrollment writes.
	originalLedger, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	configFile := filepath.Join(repo, ".grove", "config.toml")
	originalConfig, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"wrong-checkout", "unregistered", "historical-namespace"} {
		t.Run(scenario, func(t *testing.T) {
			changed := append([]docker.SlotInfo(nil), records...)
			switch scenario {
			case "wrong-checkout":
				changed[0].Worktree, changed[1].Worktree = changed[1].Worktree, changed[0].Worktree
			case "unregistered":
				changed[0].Worktree = "absent-checkout"
			case "historical-namespace":
				transactionConfig(t, repo, pool, namespace+"-changed", "stacks/template.yml")
			}
			raw, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			testhelper.WriteFile(t, ledger, string(raw))
			process := startTransaction(t, binary, sub, env, "up", "--isolated")
			finishTransaction(t, process, true)
			if !strings.Contains(process.text(), "cannot enroll legacy slot 1") {
				t.Fatalf("missing slot diagnosis: %s", process.text())
			}
			if after, err := os.ReadFile(ledger); err != nil || string(after) != string(raw) {
				t.Fatal("failed enrollment rewrote ledger")
			}
			claimsFile := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
			if _, err := os.Stat(claimsFile); !os.IsNotExist(err) {
				t.Fatal("failed enrollment wrote shared claims")
			}
			testhelper.WriteFile(t, ledger, string(originalLedger))
			testhelper.WriteFile(t, configFile, string(originalConfig))
		})
	}
	process := startTransaction(t, binary, sub, env, "up", "--isolated")
	finishTransaction(t, process, false)
	data, err = os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &records); err != nil || len(records) != 4 {
		t.Fatalf("reservations: %s", data)
	}
	for _, r := range records {
		if r.CheckoutPath == "" {
			t.Fatal("legacy record not enrolled")
		}
		if r.Slot == 4 && r.CheckoutPath != roots[2] {
			t.Fatal("new allocation misattributed")
		}
	}
	// Simulate interruption after sidecar persistence but before active-ledger
	// conversion, with all exact shared claims already durable. Fresh up repairs
	// metadata before its normal ownership gate and leaves runtime IDs intact.
	newID := snapshot(namespace + "-agent-4")
	for i := range records {
		if records[i].Slot <= 2 {
			records[i].CheckoutPath = ""
		}
	}
	interrupted, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, ledger, string(interrupted))
	retry := startTransaction(t, binary, sub, env, "up")
	finishTransaction(t, retry, false)
	if snapshot(namespace+"-agent-4") != newID {
		t.Fatal("enrollment retry replaced caller runtime")
	}
	data, err = os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if r.CheckoutPath == "" {
			t.Fatal("interrupted metadata not repaired")
		}
	}
	for i, project := range []string{namespace + "-agent-1", namespace + "-agent-2", sentinel} {
		if after := snapshot(project); after != before[i] || after == "" {
			t.Fatalf("existing runtime changed: %s", project)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("enrollment invoked existing project Compose")
	}
	if data, err := os.ReadFile(envFile); err != nil || string(data) != "APP_DIR=unchanged\n" {
		t.Fatal("shared env changed")
	}
}
