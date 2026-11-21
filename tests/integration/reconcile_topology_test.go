//go:build integration && !windows

package integration_test

import (
	"bytes"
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
	"golang.org/x/sys/unix"
)

// The pinned predecessor is supplied by the local acceptance runner, never
// downloaded or silently substituted. No daemon is needed for journal guards.
func TestReconcileSchemaCompatibility(t *testing.T) {
	old := os.Getenv("GROVE_TEST_COMPAT_BINARY")
	if old == "" {
		t.Skip("pinned predecessor required")
	}
	candidate := buildGroveBinary(t)
	for _, creatorOld := range []bool{false, true} {
		t.Run(fmt.Sprintf("creator-old=%v", creatorOld), func(t *testing.T) {
			isolateLifecycleHome(t)
			repo := testhelper.SetupRailsFixture(t)
			pool := t.TempDir()
			transactionConfig(t, repo, pool, "sample", "stacks/template.yml")
			testhelper.WriteFile(t, filepath.Join(pool, "stacks", "template.yml"), "services: {}\n")
			ledger := filepath.Join(pool, "stacks", ".slots.json")
			testhelper.WriteFile(t, ledger, "[]")
			data, _ := json.Marshal([]docker.SlotInfo{{Slot: 0, Worktree: "removed", CheckoutPath: filepath.Join(filepath.Dir(repo), "removed")}})
			testhelper.WriteFile(t, ledger+".intents", string(data))
			fake := t.TempDir()
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), "#!/bin/sh\ncase \"$1\" in context) echo unix:///fixture/docker.sock;; ps) exit 0;; *) exit 97;; esac\n")
			if e := os.Chmod(filepath.Join(fake, "docker"), 0755); e != nil {
				t.Fatal(e)
			}
			env := append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKER_HOST=unix:///fixture/docker.sock", "DOCKER_CONTEXT=")
			run := func(bin string, fail bool, args ...string) []byte {
				t.Helper()
				c := exec.Command(bin, args...)
				c.Dir = repo
				c.Env = env
				out, e := c.CombinedOutput()
				if (e != nil) != fail {
					t.Fatalf("%v: %v %s", args, e, out)
				}
				return out
			}
			creator, other := candidate, old
			if creatorOld {
				creator, other = old, candidate
			}
			plan := run(creator, false, "reconcile", "--json")
			file := filepath.Join(t.TempDir(), "plan.json")
			testhelper.WriteFile(t, file, string(plan))
			// Reject cross-model plans before any transaction is pending, too.
			run(other, true, "reconcile", "--apply", file, "--select", "proven")
			lock, e := os.OpenFile(ledger, os.O_RDWR, 0600)
			if e != nil {
				t.Fatal(e)
			}
			defer lock.Close()
			if e := unix.Flock(int(lock.Fd()), unix.LOCK_EX); e != nil {
				t.Fatal(e)
			}
			applying := startTransaction(t, creator, repo, env, "reconcile", "--apply", file, "--select", "proven")
			registry := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json")
			waitTransaction(t, func() bool { b, e := os.ReadFile(registry); return e == nil && bytes.Contains(b, []byte(`"pending"`)) })
			if e := applying.cmd.Process.Kill(); e != nil {
				t.Fatal(e)
			}
			finishTransaction(t, applying, true)
			if e := unix.Flock(int(lock.Fd()), unix.LOCK_UN); e != nil {
				t.Fatal(e)
			}
			fingerprint := func() string {
				t.Helper()
				h := sha256.New()
				for _, p := range []string{registry, ledger, ledger + ".intents"} {
					b, e := os.ReadFile(p)
					if e != nil {
						t.Fatal(e)
					}
					_, _ = h.Write(b)
				}
				return fmt.Sprintf("%x", h.Sum(nil))
			}
			before := fingerprint()
			run(other, true, "reconcile", "--apply", file, "--select", "proven")
			for _, args := range [][]string{{"up", "--isolated"}, {"down"}, {"kick", "app"}} {
				run(other, true, args...)
			}
			diagnosis := run(candidate, false, "reconcile", "--json")
			if !bytes.Contains(diagnosis, []byte(`"pending"`)) {
				t.Fatal("pending not diagnosable")
			}
			if fingerprint() != before {
				t.Fatal("cross-model refusal changed pending protection")
			}
			run(creator, false, "reconcile", "--apply", file, "--select", "proven")
			run(creator, false, "reconcile", "--apply", file, "--select", "proven")
		})
	}
}

// Run on an unfiltered disposable local-socket daemon whose fixture paths are
// shared with this client, but whose auxiliary source is NOT client-visible.
func TestReconcileTopologyUnfilteredDocker(t *testing.T) {
	testReconcileTopologyDocker(t, false)
}
func TestReconcileExplicitRootUnfilteredDocker(t *testing.T) {
	testReconcileTopologyDocker(t, true)
}
func testReconcileTopologyDocker(t *testing.T, explicit bool) {
	aux := os.Getenv("GROVE_TEST_DAEMON_AUX_SOURCE")
	if aux == "" {
		t.Skip("distinct daemon/client auxiliary visibility fixture required")
	}
	if _, e := os.Lstat(aux); !os.IsNotExist(e) {
		t.Fatal("auxiliary source must be absent from CLI filesystem")
	}
	requireDocker(t)
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	old := os.Getenv("GROVE_TEST_COMPAT_BINARY")
	if old == "" {
		t.Fatal("pinned predecessor required for compatibility proof")
	}
	repo := testhelper.SetupRailsFixture(t)
	pool := t.TempDir()
	namespace := fmt.Sprintf("grove-topology-%x", sha256.Sum256([]byte(pool)))[:30]
	transactionConfig(t, repo, pool, namespace, "stacks/template.yml")
	configFile := filepath.Join(repo, ".grove", "config.toml")
	configData, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, configFile, strings.ReplaceAll(string(configData), `mount_dest = "/transaction-checkout"`, `mount_dest = "/transaction-checkout/app"`))
	common := filepath.Join(repo, ".git")
	template := filepath.Join(pool, "stacks", "template.yml")
	testhelper.WriteFile(t, template, fmt.Sprintf("services:\n  app:\n    image: alpine:3.22\n    command: [sleep, '600']\n    stop_grace_period: 1s\n    tmpfs:\n      - /transaction-checkout/app/cache:rw,size=65536\n    volumes:\n      - ${APP_DIR}:/transaction-checkout/app\n      - %s:/aux/agent\n      - %s:/metadata\n", aux, common))
	if explicit {
		configData, err := os.ReadFile(configFile)
		if err != nil {
			t.Fatal(err)
		}
		testhelper.WriteFile(t, configFile, strings.Replace(string(configData), "env_var =", "mount_dests = { helper = \"/transaction-checkout/app\" }\nenv_var =", 1))
		contents, err := os.ReadFile(template)
		if err != nil {
			t.Fatal(err)
		}
		testhelper.WriteFile(t, template, string(contents)+fmt.Sprintf("  helper:\n    image: alpine:3.22\n    command: [sleep, '600']\n    stop_grace_period: 1s\n    volumes:\n      - ${APP_DIR}:/transaction-checkout/app\n      - %s:/aux/agent\n", aux))
	}
	roots := map[string]string{}
	for _, name := range []string{"actual-one", "actual-two", "caller"} {
		p := filepath.Join(filepath.Dir(repo), name)
		testhelper.RunGit(t, repo, "worktree", "add", "-b", name, p)
		roots[name] = p
	}
	one, two, sentinel := namespace+"-agent-1", namespace+"-historical-agent-2", namespace+"-sentinel"
	compose := func(project, source string, args ...string) {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", template}, args...)...)
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+source)
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("compose %v: %v %s", args, e, b)
		}
	}
	for _, project := range []string{one, two, sentinel, namespace + "-agent-3"} {
		t.Cleanup(func() { compose(project, repo, "down", "--timeout", "1") })
	}
	compose(one, roots["actual-one"], "up", "-d")
	compose(two, roots["actual-two"], "up", "-d")
	compose(two, roots["actual-two"], "stop")
	compose(sentinel, repo, "up", "-d")
	identity := func(project string) string {
		t.Helper()
		b, e := exec.Command("docker", "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.State}}", "--filter", "label=com.docker.compose.project="+project).Output()
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	before := []string{identity(one), identity(two), identity(sentinel)}
	testhelper.WriteFile(t, filepath.Join(roots["actual-one"], "bind-proof"), "matching-checkout")
	content, e := exec.Command("docker", "exec", strings.Fields(before[0])[0], "cat", "/transaction-checkout/app/bind-proof").Output()
	if e != nil || string(content) != "matching-checkout" {
		t.Fatal("checkout bind filesystem mismatch")
	}
	// --mount refuses a nonexistent daemon source; successful creation proves that
	// source is daemon-visible. Its contents are never used for ownership.
	independent := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(independent, "ordinary.conf"), "fixture")
	create := func(project string, extra ...string) string {
		t.Helper()
		args := []string{"create", "--label", "com.docker.compose.project=" + project, "--label", "com.docker.compose.service=helper", "--label", "com.docker.compose.project.working_dir=" + independent}
		args = append(args, extra...)
		args = append(args, "alpine:3.22", "sleep", "600")
		b, e := exec.Command("docker", args...).Output()
		if e != nil {
			t.Fatal(e)
		}
		id := strings.TrimSpace(string(b))
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
		return id
	}
	create(namespace+"-image-only", "--tmpfs", "/data:rw,size=65536")
	create(namespace+"-ordinary-file", "--mount", "type=bind,source="+filepath.Join(independent, "ordinary.conf")+",target=/data.conf")
	ledger := filepath.Join(pool, "stacks", ".slots.json")
	records := []docker.SlotInfo{{Slot: 1, Worktree: "historical-name"}, {Slot: 2, Worktree: "actual-two"}}
	b, _ := json.Marshal(records)
	testhelper.WriteFile(t, ledger, string(b))
	b, _ = json.Marshal([]docker.SlotInfo{{Slot: 0, Worktree: "caller", CheckoutPath: roots["caller"]}})
	testhelper.WriteFile(t, ledger+".intents", string(b))
	envFile := filepath.Join(pool, ".env")
	testhelper.WriteFile(t, envFile, "APP_DIR=unchanged\n")
	env := append(slotDiscoveryEnv(), "AGENT_SLOT=77", "COMPOSE_PROJECT_NAME="+sentinel)
	run := func(bin, root string, fail bool, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = root
		cmd.Env = env
		b, e := cmd.CombinedOutput()
		if (e != nil) != fail {
			t.Fatalf("grove %v: %v %s", args, e, b)
		}
		return b
	}
	planData := run(binary, roots["caller"], false, "reconcile", "--json")
	var plan docker.ReconcilePlan
	if e := json.Unmarshal(planData, &plan); e != nil {
		t.Fatal(e)
	}
	if plan.SchemaVersion != 2 || plan.Evidence.ModelVersion != 2 {
		t.Fatal("not model2")
	}
	var selected []string
	for _, a := range plan.Actions {
		if a.Kind == "hold_conflict" {
			selected = append(selected, a.ID)
		}
	}
	if len(selected) != 2 {
		t.Fatalf("missing holds: %s", planData)
	}
	tmpfsSeen, auxSeen := false, false
	for _, g := range plan.Evidence.Classification {
		for _, m := range g.MountEvidence {
			tmpfsSeen = tmpfsSeen || m.Channel == "HostConfig.Tmpfs" && m.Relation == "descendant"
			auxSeen = auxSeen || m.Role == "auxiliary_unresolved"
		}
	}
	if !tmpfsSeen || !auxSeen {
		t.Fatal("missing typed tmpfs/auxiliary proof")
	}
	file := filepath.Join(t.TempDir(), "plan.json")
	testhelper.WriteFile(t, file, string(planData))
	selection := strings.Join(selected, ",")
	run(old, roots["caller"], true, "reconcile", "--apply", file, "--select", selection)
	// New same-project membership must invalidate the saved plan, not be filtered.
	control := create(one, "--mount", "type=bind,source="+repo+",target=/transaction-checkout/app")
	run(binary, roots["caller"], true, "reconcile", "--apply", file, "--select", selection)
	if e := exec.Command("docker", "rm", control).Run(); e != nil {
		t.Fatal(e)
	}

	// Actual --tmpfs destinations outside Mounts must block exact and ancestor
	// overlays, including on fresh diagnosis rather than only stale-plan hashes.
	for _, dest := range []string{"/transaction-checkout/app", "/transaction-checkout"} {
		overlay := create(one, "--label", "com.docker.compose.service=app", "--label", "com.docker.compose.project.working_dir="+filepath.Dir(template), "--tmpfs", dest+":rw,size=65536")
		fresh := run(binary, roots["caller"], false, "reconcile", "--json")
		var blocked docker.ReconcilePlan
		if e := json.Unmarshal(fresh, &blocked); e != nil {
			t.Fatal(e)
		}
		for _, a := range blocked.Actions {
			if a.Kind == "hold_conflict" && a.Record.Slot == 1 {
				t.Fatal("tmpfs overlap granted hold")
			}
		}
		run(binary, roots["caller"], true, "reconcile", "--apply", file, "--select", selection)
		if e := exec.Command("docker", "rm", overlay).Run(); e != nil {
			t.Fatal(e)
		}
	}
	// Gate the apply's inspection while it holds lifecycle coordination.
	realDocker, e := exec.LookPath("docker")
	if e != nil {
		t.Fatal(e)
	}
	wrapper := t.TempDir()
	gate := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(wrapper, "docker"), "#!/bin/sh\nif [ \"$1\" = inspect ] && [ -n \"$TOPOLOGY_GATE\" ] && [ ! -f \"$TOPOLOGY_GATE/release\" ]; then touch \"$TOPOLOGY_GATE/entered\"; while [ ! -f \"$TOPOLOGY_GATE/release\" ]; do sleep 0.01; done; fi\nexec \"$TOPOLOGY_DOCKER\" \"$@\"\n")
	if e := os.Chmod(filepath.Join(wrapper, "docker"), 0755); e != nil {
		t.Fatal(e)
	}
	applyEnv := append(append([]string(nil), env...), "PATH="+wrapper+string(os.PathListSeparator)+os.Getenv("PATH"), "TOPOLOGY_GATE="+gate, "TOPOLOGY_DOCKER="+realDocker)
	applying := startTransaction(t, binary, roots["caller"], applyEnv, "reconcile", "--apply", file, "--select", selection)
	waitTransaction(t, func() bool { _, e := os.Stat(filepath.Join(gate, "entered")); return e == nil })
	startup := startTransaction(t, binary, roots["caller"], env, "up")
	select {
	case <-startup.done:
		t.Fatal("startup bypassed lifecycle transaction")
	case <-time.After(150 * time.Millisecond):
	}
	testhelper.WriteFile(t, filepath.Join(gate, "release"), "ready")
	finishTransaction(t, applying, false)
	finishTransaction(t, startup, false)
	if explicit {
		output, err := exec.Command("docker", "ps", "-a", "--filter", "label=com.docker.compose.project="+namespace+"-agent-3", "--format", `{{.Label "com.docker.compose.service"}}`).Output()
		if err != nil || strings.TrimSpace(string(output)) != "app" {
			t.Fatalf("unmanaged service enrolled: %s %v", output, err)
		}
	}
	run(binary, roots["caller"], false, "reconcile", "--apply", file, "--select", selection)
	run(old, roots["actual-one"], true, "down")
	for i, p := range []string{one, two, sentinel} {
		if identity(p) != before[i] {
			t.Fatal("existing runtime changed")
		}
	}
	run(binary, roots["caller"], false, "down")
	// Completed v2 holds keep their existing semantics for the actual predecessor.
	run(old, roots["caller"], false, "up")
	run(old, roots["caller"], false, "down")
	for i, p := range []string{one, two, sentinel} {
		if identity(p) != before[i] {
			t.Fatal("predecessor changed held/sentinel runtime")
		}
	}
	data, e := os.ReadFile(envFile)
	if e != nil || string(data) != "APP_DIR=unchanged\n" {
		t.Fatal("shared env changed")
	}
}

func TestExplicitRootResolveEquivalent(t *testing.T) {
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	repo := testhelper.SetupRailsFixture(t)
	pool := t.TempDir()
	transactionConfig(t, repo, pool, "sample", "stacks/template.yml")
	cfgPath := filepath.Join(repo, ".grove", "config.toml")
	cfg, e := os.ReadFile(cfgPath)
	if e != nil {
		t.Fatal(e)
	}
	original := strings.ReplaceAll(string(cfg), `mount_dest = "/transaction-checkout"`, ``)
	testhelper.WriteFile(t, cfgPath, original)
	fake := t.TempDir()
	inventory := filepath.Join(fake, "inventory.json")
	testhelper.WriteFile(t, inventory, fmt.Sprintf(`[{"Id":"fixture-id","Config":{"Labels":{"com.docker.compose.project":"shared","com.docker.compose.service":"helper"}},"State":{"Status":"running","Running":true},"Mounts":[{"Type":"bind","Source":%q,"Destination":"/app"}]}]`, repo))
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), "#!/bin/sh\ncase \"$1\" in ps) echo fixture-id;; inspect) cat \"$EXPLICIT_INVENTORY\";; *) exit 97;; esac\n")
	if e := os.Chmod(filepath.Join(fake, "docker"), 0755); e != nil {
		t.Fatal(e)
	}
	run := func() []byte {
		t.Helper()
		cmd := exec.Command(binary, "resolve", "--json", "--service", "helper")
		cmd.Dir = repo
		cmd.Env = append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKER_HOST=unix:///fixture/docker.sock", "DOCKER_CONTEXT=", "EXPLICIT_INVENTORY="+inventory, "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME=stale-agent-99")
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("resolve: %v %s", e, b)
		}
		return b
	}
	before := run()
	testhelper.WriteFile(t, cfgPath, strings.Replace(original, "env_var =", "mount_dests = { helper = \"/app\" }\nenv_var =", 1))
	after := run()
	if !bytes.Equal(before, after) || !bytes.Contains(after, []byte(`"state": "running"`)) {
		t.Fatalf("resolve changed: %s / %s", before, after)
	}
}
