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

func TestReconcileFreshProcessDockerFixtureView(t *testing.T) { runReconcileDocker(t, true) }
func TestReconcileMixedInventoryDocker(t *testing.T)          { runReconcileDocker(t, false) }

func runReconcileDocker(t *testing.T, fixtureScope bool) {
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	pool, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	namespace := fmt.Sprintf("grove-reconcile-%x", sha256.Sum256([]byte(pool)))[:32]
	historical := namespace + "-old"
	transactionConfig(t, repo, pool, namespace, "stacks/template.yml")
	template := filepath.Join(pool, "stacks", "template.yml")
	testhelper.WriteFile(t, template, "services:\n  app:\n    image: alpine:3.22\n    command: [sh, -c, 'echo reconcile-log; sleep 600']\n    stop_grace_period: 1s\n    labels:\n      org.grove.reconcile-fixture: "+namespace+"\n    volumes:\n      - ${APP_DIR}:/transaction-checkout\n")
	roots := map[string]string{}
	for _, name := range []string{"actual-one", "actual-two", "retry", "caller"} {
		p := filepath.Join(filepath.Dir(repo), name)
		testhelper.RunGit(t, repo, "worktree", "add", "-b", name, p)
		roots[name], err = filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(roots["caller"], "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	one, two, sentinel := namespace+"-agent-1", historical+"-agent-2", namespace+"-sentinel"
	compose := func(project, source string, args ...string) {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("compose: %v %s", e, out)
		}
	}
	for _, project := range []string{one, two, sentinel, namespace + "-agent-4"} {
		t.Cleanup(func() { compose(project, repo, "down", "--timeout", "1") })
	}
	compose(one, roots["actual-one"], "up", "-d")
	compose(two, roots["actual-two"], "up", "-d")
	compose(two, roots["actual-two"], "stop")
	compose(sentinel, repo, "up", "-d")
	identity := func(project string) string {
		t.Helper()
		cmd := exec.Command("docker", "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.State}}", "--filter", "label=com.docker.compose.project="+project)
		b, e := cmd.Output()
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	original := []string{identity(one), identity(two), identity(sentinel)}
	testhelper.WriteFile(t, filepath.Join(roots["actual-one"], "bind-proof"), "same-checkout-filesystem\n")
	proof, proofErr := exec.Command("docker", "exec", strings.Fields(original[0])[0], "cat", "/transaction-checkout/bind-proof").Output()
	if proofErr != nil || string(proof) != "same-checkout-filesystem\n" {
		t.Fatal("daemon and CLI do not share actual checkout bind contents")
	}
	ledger := filepath.Join(pool, "stacks", ".slots.json")
	active := []docker.SlotInfo{{Slot: 1, Worktree: "historical-name"}, {Slot: 2, Worktree: "actual-two"}, {Slot: 3, Worktree: "retry", CheckoutPath: roots["retry"]}}
	data, _ := json.Marshal(active)
	testhelper.WriteFile(t, ledger, string(data))
	intents := []docker.SlotInfo{{Slot: 0, Worktree: "caller", CheckoutPath: roots["caller"]}, {Slot: 0, Worktree: "removed", CheckoutPath: filepath.Join(filepath.Dir(repo), "removed")}}
	data, _ = json.Marshal(intents)
	testhelper.WriteFile(t, ledger+".intents", string(data))
	envFile := filepath.Join(pool, ".env")
	testhelper.WriteFile(t, envFile, "APP_DIR=unchanged\n")
	realDocker, e := exec.LookPath("docker")
	if e != nil {
		t.Fatal(e)
	}
	wrapper := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(wrapper, "docker"), `#!/bin/sh
if [ "$1" = inspect ] && [ -n "$RECONCILE_GATE" ] && [ ! -f "$RECONCILE_GATE/release" ]; then
 touch "$RECONCILE_GATE/entered"
 while [ ! -f "$RECONCILE_GATE/release" ]; do sleep 0.01; done
fi
if [ "$1" = inspect ] && [ "$RECONCILE_FAIL_INSPECT" = 1 ]; then exit 1; fi
if [ "$1" = ps ] && [ "$RECONCILE_FIXTURE_FILTER" = 1 ]; then
 exec "$REAL_DOCKER" "$@" --filter "label=org.grove.reconcile-fixture=$RECONCILE_FIXTURE"
fi
exec "$REAL_DOCKER" "$@"
`)
	if e := os.Chmod(filepath.Join(wrapper, "docker"), 0755); e != nil {
		t.Fatal(e)
	}
	if fixtureScope {
		t.Setenv("RECONCILE_FIXTURE_FILTER", "1")
	} else {
		t.Setenv("RECONCILE_FIXTURE_FILTER", "")
	}
	t.Setenv("REAL_DOCKER", realDocker)
	t.Setenv("RECONCILE_FIXTURE", namespace)
	t.Setenv("PATH", wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	env := append(slotDiscoveryEnv(), "AGENT_SLOT=88", "COMPOSE_PROJECT_NAME="+sentinel, "GROVE_LOG="+filepath.Join(os.Getenv("HOME"), "should-not-be-written.log"))
	run := func(bin, dir string, extra []string, fail bool, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(append([]string(nil), env...), extra...)
		out, e := cmd.CombinedOutput()
		if (e != nil) != fail {
			t.Fatalf("grove %v: %v %s", args, e, out)
		}
		return out
	}
	// Hash the entire isolated home/config/exclude/ledger surface, including file
	// names, so creating a lock/log/cache is observable even if contents are empty.
	readOnlyBytes := func() string {
		t.Helper()
		hash := sha256.New()
		for _, p := range []string{os.Getenv("HOME"), filepath.Join(repo, ".grove"), filepath.Join(repo, ".git", "info"), pool} {
			e := filepath.WalkDir(p, func(path string, d os.DirEntry, e error) error {
				if os.IsNotExist(e) {
					return nil
				}
				if e != nil {
					return e
				}
				if !d.IsDir() {
					b, e := os.ReadFile(path)
					if e != nil {
						return e
					}
					fmt.Fprintf(hash, "%s\x00%s\x00", path, b)
				}
				return nil
			})
			if e != nil {
				t.Fatal(e)
			}
		}
		return fmt.Sprintf("%x", hash.Sum(nil))
	}
	createIncomplete := func(project, source string) string {
		t.Helper()
		cmd := exec.Command(realDocker, "create", "--label", "com.docker.compose.project="+project, "--mount", "type=bind,source="+source+",target=/app", "alpine:3.22", "sleep", "600")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		id := strings.TrimSpace(string(out))
		t.Cleanup(func() {
			if exec.Command(realDocker, "inspect", id).Run() != nil {
				return
			}
			if out, err := exec.Command(realDocker, "rm", "-f", id).CombinedOutput(); err != nil {
				t.Errorf("fixture cleanup: %v %s", err, out)
			}
		})
		return id
	}
	independentID := ""
	if !fixtureScope {
		independentID = createIncomplete(namespace+"-independent", testhelper.SetupRailsFixture(t))
	}
	before := readOnlyBytes()
	raw := run(binary, sub, nil, false, "reconcile", "--json", "--check-update")
	if readOnlyBytes() != before {
		t.Fatal("diagnosis wrote locks/state/logging/migration/cache")
	}
	var plan docker.ReconcilePlan
	if e := json.Unmarshal(raw, &plan); e != nil {
		t.Fatal(e)
	}
	var selection []string
	for _, a := range plan.Actions {
		if a.Kind == "hold_conflict" {
			if a.Proven {
				t.Fatal("historical hold included in proven")
			}
			selection = append(selection, a.ID)
		}
	}
	if report := os.Getenv("GROVE_TEST_RECONCILE_DIAGNOSIS"); report != "" {
		if err := os.WriteFile(report, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if fixtureScope && len(selection) != 2 {
		t.Fatalf("missing historical actions: count=%d", len(selection))
	}
	planFile := filepath.Join(t.TempDir(), "plan.json")
	testhelper.WriteFile(t, planFile, string(raw))
	// Ordinary startup remains blocked before explicit reconciliation.
	run(binary, sub, nil, true, "up", "--isolated")
	// Startup may write zero-slot intent. Generate the exact plan again afterwards.
	raw = run(binary, sub, nil, false, "reconcile", "--json")
	if e := json.Unmarshal(raw, &plan); e != nil {
		t.Fatal(e)
	}
	selection = nil
	for _, a := range plan.Actions {
		if a.Kind == "hold_conflict" {
			selection = append(selection, a.ID)
		}
	}
	testhelper.WriteFile(t, planFile, string(raw))
	if !fixtureScope {
		// Unfiltered mixed inventory: incomplete project members must retain positive
		// namespace/slot/bind occupancy instead of disappearing from ownership checks.
		for _, kind := range []string{"namespace", "slot", "bind", "transitional", "uncertain"} {
			project := one
			source := roots["actual-one"]
			if kind == "slot" {
				project = namespace + "-different-agent-1"
			}
			if kind == "bind" {
				project = namespace + "-bound"
			}
			expectedClassification := "relevant"
			if kind == "uncertain" {
				project, source = namespace+"-uncertain", t.TempDir()
				expectedClassification = "uncertain"
			}
			id := createIncomplete(project, source)
			if kind == "transitional" {
				if out, err := exec.Command(realDocker, "start", id).CombinedOutput(); err != nil {
					t.Fatalf("start: %v %s", err, out)
				}
				if out, err := exec.Command(realDocker, "pause", id).CombinedOutput(); err != nil {
					t.Fatalf("pause: %v %s", err, out)
				}
			}
			evidence := run(binary, sub, nil, false, "reconcile", "--json")
			var blocked docker.ReconcilePlan
			if err := json.Unmarshal(evidence, &blocked); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, observation := range blocked.Evidence.Classification {
				if observation.Project == project && observation.Classification == expectedClassification && len(observation.Problems) > 0 {
					found = true
				}
			}
			if !found {
				t.Fatalf("incomplete %s group lost relevant occupancy", kind)
			}
			for _, a := range blocked.Actions {
				if a.Kind == "hold_conflict" && a.Record.Slot == 1 {
					t.Fatalf("incomplete %s group allowed set-aside", kind)
				}
			}
			if out, err := exec.Command(realDocker, "rm", "-f", id).CombinedOutput(); err != nil {
				t.Fatalf("remove fixture: %v %s", err, out)
			}
		}
		run(binary, sub, []string{"RECONCILE_FAIL_INSPECT=1"}, true, "reconcile", "--json")
		// A genuinely disjoint group's state change cannot invalidate the saved plan.
		if out, err := exec.Command(realDocker, "start", independentID).CombinedOutput(); err != nil {
			t.Fatalf("disjoint churn: %v %s", err, out)
		}
		churn := run(binary, sub, nil, false, "reconcile", "--json")
		var unchanged docker.ReconcilePlan
		if err := json.Unmarshal(churn, &unchanged); err != nil {
			t.Fatal(err)
		}
		if unchanged.ID != plan.ID {
			t.Fatal("provably disjoint churn invalidated plan")
		}
		for _, observation := range unchanged.Evidence.Classification {
			for _, id := range observation.IDs {
				if id == independentID {
					t.Fatal("independent incomplete project not proved disjoint")
				}
			}
		}
		if len(selection) != 2 {
			if len(plan.Blocked) == 0 {
				t.Fatal("missing actions without actionable uncertainty")
			}
			ledgerBefore, _ := os.ReadFile(ledger)
			intentBefore, _ := os.ReadFile(ledger + ".intents")
			run(binary, sub, nil, true, "reconcile", "--json", "--apply", planFile, "--select", "unavailable-action")
			// Explicit apply may create coordination files, but must preserve the ledger.
			ledgerAfter, _ := os.ReadFile(ledger)
			intentAfter, _ := os.ReadFile(ledger + ".intents")
			if string(ledgerBefore) != string(ledgerAfter) || string(intentBefore) != string(intentAfter) {
				t.Fatal("refusal changed reservations/intent")
			}
			for i, project := range []string{one, two, sentinel} {
				if identity(project) != original[i] {
					t.Fatal("refusal changed fixture runtime")
				}
			}
			if b, err := os.ReadFile(envFile); err != nil || string(b) != "APP_DIR=unchanged\n" {
				t.Fatal("refusal changed shared env")
			}
			t.Run("unfiltered_application", func(t *testing.T) {
				t.Skip("NOT PROVEN: ambient uncertain project groups block application; current-daemon diagnosis/refusal and mixed classification passed")
			})
			return
		}
	}
	// Gate apply's Docker inspection while holding lifecycle coordination.
	gate := t.TempDir()
	t.Cleanup(func() { testhelper.WriteFile(t, filepath.Join(gate, "release"), "") })
	applyEnv := append(append([]string(nil), env...), "PATH="+wrapper+string(os.PathListSeparator)+os.Getenv("PATH"), "REAL_DOCKER="+realDocker, "RECONCILE_GATE="+gate)
	applying := startTransaction(t, binary, sub, applyEnv, "reconcile", "--json", "--apply", planFile, "--select", strings.Join(selection, ","))
	waitTransaction(t, func() bool { _, e := os.Stat(filepath.Join(gate, "entered")); return e == nil })
	startup := startTransaction(t, binary, sub, env, "up", "--isolated")
	waitTransaction(t, func() bool { return strings.Contains(startup.text(), "Waiting for another Grove lifecycle operation") })
	testhelper.WriteFile(t, filepath.Join(gate, "release"), "")
	finishTransaction(t, applying, false)
	finishTransaction(t, startup, false)
	var slots []docker.SlotInfo
	data, e = os.ReadFile(ledger)
	if e != nil {
		t.Fatal(e)
	}
	if e := json.Unmarshal(data, &slots); e != nil {
		t.Fatal(e)
	}
	slot := 0
	for _, r := range slots {
		if r.CheckoutPath == roots["caller"] {
			slot = r.Slot
		}
	}
	if slot != 4 {
		t.Fatalf("holds or canonical retry reservation reused: %s", data)
	}
	for i, p := range []string{one, two, sentinel} {
		if identity(p) != original[i] {
			t.Fatal("reconciliation/startup changed existing occupant")
		}
	}
	if data, e := os.ReadFile(envFile); e != nil || string(data) != "APP_DIR=unchanged\n" {
		t.Fatal("shared env changed")
	}
	// Actual old coordinated binaries must refuse the upgraded registry. These
	// optional pins are supplied by the local acceptance runner, never installed.
	for _, pin := range []struct{ variable, revision string }{{"GROVE_TEST_P0_BINARY", "b18a0c11f7103155b1a7e6ce65e506cb348153ed"}, {"GROVE_TEST_P1_BINARY", "6d6d43175684c0bae471fd8947d21651b0ab610b"}} {
		old := os.Getenv(pin.variable)
		if old == "" {
			t.Logf("compatibility binary %s absent; separate acceptance required", pin.variable)
			continue
		}
		info, e := exec.Command("go", "version", "-m", old).Output()
		if e != nil || !strings.Contains(string(info), "vcs.revision="+pin.revision) || !strings.Contains(string(info), "vcs.modified=false") {
			t.Fatal("compatibility binary is not the requested clean pin")
		}
		registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
		frozen := func() string {
			b, _ := os.ReadFile(ledger)
			c, _ := os.ReadFile(ledger + ".intents")
			r, _ := os.ReadFile(registry)
			return string(b) + string(c) + string(r) + identity(namespace+"-agent-4")
		}
		prior := frozen()
		for _, args := range [][]string{{"up", "--isolated"}, {"down"}} {
			out := run(old, sub, nil, true, args...)
			if !strings.Contains(string(out), "unsupported lifecycle claim version") {
				t.Fatalf("old binary failed for wrong reason: %s", out)
			}
		}
		if frozen() != prior {
			t.Fatal("old binary changed v2 metadata/runtime")
		}
	}
	// Current read-only entrypoints must neither reconcile nor create runtime state.
	before = readOnlyBytes()
	run(binary, sub, nil, false, "resolve", "--json", "--service", "app")
	run(binary, sub, nil, false, "logs", "app", "--follow=false")
	run(binary, sub, nil, false, "ps", "--json")
	if readOnlyBytes() != before {
		t.Fatal("read-only entrypoint mutated metadata")
	}
	// Protected historical and current namespaces remain unavailable across pools.
	for _, prefix := range []string{namespace, historical} {
		other := testhelper.SetupRailsFixture(t)
		otherPool := t.TempDir()
		transactionConfig(t, other, otherPool, prefix, "stacks/template.yml")
		testhelper.WriteFile(t, filepath.Join(otherPool, "stacks", "template.yml"), "services: {}\n")
		otherLedger := filepath.Join(otherPool, "stacks", ".slots.json")
		// Fill all numbers except the protected one using valid canonical reservations.
		held := 1
		if prefix == historical {
			held = 2
		}
		var records []docker.SlotInfo
		for n := 1; n <= 5; n++ {
			if n == held {
				continue
			}
			p := filepath.Join(filepath.Dir(other), fmt.Sprintf("retry-%d", n))
			testhelper.RunGit(t, other, "worktree", "add", "-b", fmt.Sprintf("retry-%d", n), p)
			records = append(records, docker.SlotInfo{Slot: n, Worktree: filepath.Base(p), CheckoutPath: p})
		}
		b, _ := json.Marshal(records)
		testhelper.WriteFile(t, otherLedger, string(b))
		// Any other namespace collision also fails closed before Compose, and the
		// held slot itself cannot be adopted or reused from the differently rooted pool.
		out := run(binary, other, nil, true, "up", "--isolated")
		if !strings.Contains(string(out), "hold") && !strings.Contains(string(out), "no slots available") {
			t.Fatalf("namespace exclusion failed for another reason: %s", out)
		}
	}
	run(binary, sub, nil, false, "down")
	for i, p := range []string{one, two, sentinel} {
		if identity(p) != original[i] {
			t.Fatal("sentinel/foreign occupant changed")
		}
	}
}
