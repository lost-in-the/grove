//go:build !windows

package docker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestVerifyLegacyEnrollment(t *testing.T) {
	pool := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "sample", pool)
	cfg.Plugins.Docker.External.Agent.Services = []string{"app"}
	cfg.Plugins.Docker.External.Agent.TemplatePath = "template.yml"
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"running", "stopped", "missing", "wrong-checkout", "wrong-target", "foreign-namespace", "foreign-stack", "ambiguous", "unknown", "unregistered", "ambiguous-worktree"} {
		t.Run(scenario, func(t *testing.T) {
			record := SlotInfo{Slot: 1, Worktree: filepath.Base(root)}
			roots := map[string][]string{record.Worktree: {root}}
			c := runtimeContainer{ID: "sample-container"}
			c.Config.Labels = map[string]string{"com.docker.compose.project": "sample-agent-1", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": pool}
			c.State.Status = "running"
			c.State.Running = true
			c.Mounts = []runtimeMount{{Type: "bind", Source: root, Destination: "/app"}}
			containers := []runtimeContainer{c}
			want := ""
			switch scenario {
			case "stopped":
				containers[0].State.Running = false
				containers[0].State.Status = "exited"
			case "missing":
				containers = nil
				want = "no verified runtime"
			case "wrong-checkout":
				containers[0].Mounts[0].Source = t.TempDir()
				want = "no verified runtime"
			case "wrong-target":
				containers[0].Mounts[0].Destination = "/other"
				want = "no verified runtime"
			case "foreign-namespace":
				containers[0].Config.Labels["com.docker.compose.project"] = "historical-agent-1"
				want = "expected"
			case "foreign-stack":
				containers[0].Config.Labels["com.docker.compose.project.working_dir"] = t.TempDir()
				want = "unverified stack directory"
			case "ambiguous":
				containers = append(containers, c)
				want = "ambiguous"
			case "unknown":
				containers[0].State.Paused = true
				want = "unknown"
			case "unregistered":
				roots = nil
				want = "registered Git worktree"
			case "ambiguous-worktree":
				roots[record.Worktree] = append(roots[record.Worktree], t.TempDir())
				want = "registered Git worktree"
			}
			got, err := verifyLegacyEnrollment(context.Background(), record, roots, containers, newAgentExternalStrategy(cfg))
			if want == "" {
				if err != nil || got != root {
					t.Fatalf("enrollment: %q %v", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("wanted %q, got %v", want, err)
			}
		})
	}
}

func TestLegacyEnrollmentInterruptedWriteRecovery(t *testing.T) {
	repo := testhelper.SetupRailsFixture(t)
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	pool := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "sample", pool)
	cfg.Plugins.Docker.External.Agent.TemplatePath = "template.yml"
	sm := buildSlotManager(cfg)
	raw, err := json.Marshal([]SlotInfo{{Slot: 1, Worktree: filepath.Base(root)}})
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, sm.slotsFile, string(raw))
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.claim(root, 1); err != nil {
		t.Fatal(err)
	}
	tx.close() // durable ownership saved; interrupted before the active metadata write
	intent, err := json.Marshal([]SlotInfo{{Worktree: filepath.Base(root), CheckoutPath: root}})
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, sm.slotsFile+".intents", string(intent))
	retry, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer retry.close()
	// Recovery uses the matching durable claim, even if Docker is now unavailable.
	fake := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := retry.enrollLegacy(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	records, err := sm.ListActive()
	if err != nil || len(records) != 1 || records[0].CheckoutPath != root {
		t.Fatalf("recovered records: %+v %v", records, err)
	}
}

func TestLegacyEnrollmentValidatesWholeBatchBeforeWrites(t *testing.T) {
	repo := testhelper.SetupRailsFixture(t)
	roots := []string{}
	for _, name := range []string{"one", "two"} {
		root := filepath.Join(filepath.Dir(repo), name)
		testhelper.RunGit(t, repo, "worktree", "add", "-b", name, root)
		root, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, root)
	}
	pool := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "sample", pool)
	cfg.Plugins.Docker.External.Agent.TemplatePath = "template.yml"
	cfg.Plugins.Docker.External.Agent.Services = []string{"app"}
	sm := buildSlotManager(cfg)
	canonicalRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]SlotInfo{{Slot: 1, Worktree: "one"}, {Slot: 2, Worktree: "two"}, {Slot: 3, Worktree: filepath.Base(canonicalRepo), CheckoutPath: canonicalRepo}})
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, sm.slotsFile, string(raw))
	container := runtimeContainer{ID: "first"}
	container.Config.Labels = map[string]string{"com.docker.compose.project": "sample-agent-1", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": pool}
	container.State.Status = "running"
	container.State.Running = true
	container.Mounts = []runtimeMount{{Type: "bind", Source: roots[0], Destination: "/app"}}
	data, err := json.Marshal([]runtimeContainer{container})
	if err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(fake, "containers.json"), string(data))
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), `#!/bin/sh
case "$1" in
 context) echo unix:///test/docker.sock;;
 ps) cat "$ENROLLMENT_IDS";;
 inspect) cat "$ENROLLMENT_FIXTURE";;
 *) exit 1;;
esac
`)
	if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ENROLLMENT_FIXTURE", filepath.Join(fake, "containers.json"))
	testhelper.WriteFile(t, filepath.Join(fake, "ids"), "first\n")
	t.Setenv("ENROLLMENT_IDS", filepath.Join(fake, "ids"))
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.close()
	err = tx.enrollLegacy(context.Background(), repo)
	if err == nil || !strings.Contains(err.Error(), "legacy slot 2 (two)") || !strings.Contains(err.Error(), "no verified runtime") {
		t.Fatalf("diagnosis: %v", err)
	}
	if after, err := os.ReadFile(sm.slotsFile); err != nil || string(after) != string(raw) {
		t.Fatal("failed batch changed local ledger")
	}
	if _, err := os.Stat(tx.file); !os.IsNotExist(err) {
		t.Fatal("failed batch persisted partial claims")
	}
	if _, err := os.Stat(sm.slotsFile + ".intents"); !os.IsNotExist(err) {
		t.Fatal("failed batch wrote intent")
	}
	// Fail the local write after both verified claims have been persisted.
	if os.Getuid() == 0 {
		t.Skip("write-denial probe requires an unprivileged user")
	}
	second := container
	second.ID = "second"
	second.Config.Labels = map[string]string{"com.docker.compose.project": "sample-agent-2", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": pool}
	second.Mounts = []runtimeMount{{Type: "bind", Source: roots[1], Destination: "/app"}}
	data, err = json.Marshal([]runtimeContainer{container, second})
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, filepath.Join(fake, "containers.json"), string(data))
	testhelper.WriteFile(t, filepath.Join(fake, "ids"), "first\nsecond\n")
	if err := os.Chmod(pool, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(pool, 0755) })
	err = tx.enrollLegacy(context.Background(), repo)
	if err == nil || !strings.Contains(err.Error(), "shared claims retained") {
		t.Fatalf("write failure: %v", err)
	}
	if len(tx.registry.Claims) != 3 {
		t.Fatal("verified claims lost after local write failure")
	}
	if after, err := os.ReadFile(sm.slotsFile); err != nil || string(after) != string(raw) {
		t.Fatal("failed local write changed ledger")
	}
	if err := os.Chmod(pool, 0755); err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, filepath.Join(fake, "containers.json"), "[]")
	if err := tx.enrollLegacy(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	enrolled, err := sm.ListActive()
	if err != nil || len(enrolled) != 3 || enrolled[0].CheckoutPath != roots[0] || enrolled[1].CheckoutPath != roots[1] || enrolled[2].CheckoutPath != canonicalRepo {
		t.Fatalf("write recovery: %+v %v", enrolled, err)
	}
}

func TestLegacyEnrollmentRejectsReplacedGitCheckout(t *testing.T) {
	repo := testhelper.SetupRailsFixture(t)
	root := filepath.Join(filepath.Dir(repo), "replaced")
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "replaced", root)
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, ".git.saved")); err != nil {
		t.Fatal(err)
	}
	testhelper.RunGit(t, root, "init")
	cfg := newTestAgentConfigWithSlots(t, "sample", t.TempDir())
	cfg.Plugins.Docker.External.Agent.TemplatePath = "template.yml"
	sm := buildSlotManager(cfg)
	testhelper.WriteFile(t, sm.slotsFile, `[{"slot":1,"worktree":"replaced"}]`)
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.close()
	err = tx.enrollLegacy(context.Background(), repo)
	if err == nil || !strings.Contains(err.Error(), "Git repository identity") {
		t.Fatalf("foreign checkout accepted: %v", err)
	}
}

func TestLegacyEnrollmentIntentNeedsDurableProof(t *testing.T) {
	cfg := newTestAgentConfigWithSlots(t, "sample", t.TempDir())
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.close()
	root := filepath.Join(t.TempDir(), "one")
	records := []SlotInfo{{Slot: 1, Worktree: "one"}, {Worktree: "one", CheckoutPath: root}}
	recovered := tx.recoverEnrollmentIntents(records)
	if _, _, err := checkoutRecord(recovered, root); err == nil {
		t.Fatal("basename and intent alone established ownership")
	}
	if err := tx.claim(root, 1); err != nil {
		t.Fatal(err)
	}
	records = append(records, records[1])
	if _, _, err := checkoutRecord(tx.recoverEnrollmentIntents(records), root); err == nil {
		t.Fatal("durable proof hid duplicated intent records")
	}
}
