package docker

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/lost-in-the/grove/internal/config"
)

// newTestAgentConfigWithSlots builds an agent-mode config (like
// newTestAgentConfig) whose external.path is composePath, so tests can
// control the exact directory that appears in fake docker occupancy output
// and compare it against what grove resolves.
func newTestAgentConfigWithSlots(t *testing.T, projectName, composePath string) *config.Config {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	enabled := true
	return &config.Config{
		ProjectName: projectName,
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     composePath,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app"},
						TemplatePath: "agent-stacks/template.yml",
						URLPattern:   "http://localhost:{slot}",
					},
				},
			},
		},
	}
}

func writeFakeDocker(t *testing.T, lines ...string) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}

	script := "#!/bin/sh\n"
	for _, l := range lines {
		script += "echo '" + l + "'\n"
	}
	script += "exit 0\n"

	fakeDockerDir := t.TempDir()
	fakeDockerPath := fakeDockerDir + "/docker"
	if err := os.WriteFile(fakeDockerPath, []byte(script), 0755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}

	origPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeDockerDir+":"+origPath)
}

func TestListStackSlots_NotConfigured(t *testing.T) {
	cfg := &config.Config{
		ProjectName: "myapp",
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     t.TempDir(),
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
				},
			},
		},
	}

	if _, err := ListStackSlots(cfg); err == nil {
		t.Error("ListStackSlots() expected error when agent stack isn't configured")
	}
}

func TestListStackSlots_EmptyDockerKeepsReservationStopped(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	slotsFile := filepath.Join(composePath, "agent-stacks", ".slots.json")
	_ = os.MkdirAll(filepath.Dir(slotsFile), 0755)
	sm := NewSlotManager(slotsFile, 3)
	if _, err := sm.Allocate("myapp-feature-x"); err != nil {
		t.Fatalf("Allocate() error = %v", err)
	}

	// A successful empty query keeps the reservation without claiming it is running.
	writeFakeDocker(t) // no lines: empty docker ps output, still "succeeds"

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %v, want 1 entry", slots)
	}
	if slots[0].Running {
		t.Error("empty Docker result must not imply running")
	}
	if slots[0].Worktree != "myapp-feature-x" || slots[0].Foreign {
		t.Errorf("ListStackSlots()[0] = %+v, want local attribution to myapp-feature-x, not foreign", slots[0])
	}
}

func TestListStackSlots_AttributesForeignSlotInsteadOfClaimingIt(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	// This grove project (myapp) has never allocated slot 1 in its own
	// records, but a different grove project's compose stack ("otherapp")
	// already holds it at the same shared compose path — ground truth from
	// docker should surface that instead of silently reporting nothing (#147).
	writeFakeDocker(t, "otherapp-agent-1|"+composePath+"|running")

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %v, want 1 entry", slots)
	}
	got := slots[0]
	if !got.Foreign {
		t.Errorf("ListStackSlots()[0].Foreign = false, want true")
	}
	if got.Project != "otherapp-agent-1" {
		t.Errorf("ListStackSlots()[0].Project = %q, want %q", got.Project, "otherapp-agent-1")
	}
	if got.Worktree != "" {
		t.Errorf("ListStackSlots()[0].Worktree = %q, want empty — slot isn't ours", got.Worktree)
	}
}

func TestListStackSlots_OwnSlotConfirmedByDockerIsNotForeign(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	slotsFile := filepath.Join(composePath, "agent-stacks", ".slots.json")
	_ = os.MkdirAll(filepath.Dir(slotsFile), 0755)
	sm := NewSlotManager(slotsFile, 3)
	if _, err := sm.Allocate("myapp-feature-x"); err != nil { // slot 1
		t.Fatalf("Allocate() error = %v", err)
	}

	// Ground truth agrees: myapp-agent-1 (this project's own naming) holds slot 1.
	writeFakeDocker(t, "myapp-agent-1|"+composePath+"|running")

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %v, want 1 entry", slots)
	}
	got := slots[0]
	if got.Foreign {
		t.Errorf("ListStackSlots()[0].Foreign = true, want false for this project's own slot")
	}
	if got.Worktree != "myapp-feature-x" {
		t.Errorf("ListStackSlots()[0].Worktree = %q, want %q", got.Worktree, "myapp-feature-x")
	}
	if !got.Running {
		t.Errorf("ListStackSlots()[0].Running = false, want true — docker confirms a running container")
	}
}

// TestListStackSlots_StoppedForeignSlotReportsNotRunning confirms a foreign
// slot held only by exited containers is still surfaced (it still blocks
// this project from allocating the slot) but marked Running=false so `grove
// ps` can render it as stopped rather than implying a live stack.
func TestListStackSlots_StoppedForeignSlotReportsNotRunning(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	writeFakeDocker(t, "otherapp-agent-1|"+composePath+"|exited")

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %v, want 1 entry", slots)
	}
	got := slots[0]
	if !got.Foreign {
		t.Errorf("ListStackSlots()[0].Foreign = false, want true")
	}
	if got.Running {
		t.Errorf("ListStackSlots()[0].Running = true, want false — container is exited")
	}
	if got.Project != "otherapp-agent-1" {
		t.Errorf("ListStackSlots()[0].Project = %q, want %q", got.Project, "otherapp-agent-1")
	}
}

// TestListStackSlots_MixedRunningAndExitedForeignSlotReportsRunning confirms
// a foreign compose project with one running and one exited container is
// still reported Running=true — any live container in the project is enough.
func TestListStackSlots_MixedRunningAndExitedForeignSlotReportsRunning(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	writeFakeDocker(t,
		"otherapp-agent-1|"+composePath+"|exited",
		"otherapp-agent-1|"+composePath+"|running",
	)

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %v, want 1 entry", slots)
	}
	if got := slots[0]; !got.Running {
		t.Errorf("ListStackSlots()[0].Running = false, want true — one container in the project is still running")
	}
}

func TestListStackSlots_PreservesCheckoutPathForCanonicalVsLegacy(t *testing.T) {
	composePath := t.TempDir()
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)

	slotsFile := filepath.Join(composePath, "agent-stacks", ".slots.json")
	if err := os.MkdirAll(filepath.Dir(slotsFile), 0755); err != nil {
		t.Fatal(err)
	}
	sm := NewSlotManager(slotsFile, 3)
	checkout := filepath.Join(t.TempDir(), "myapp-canonical")
	if _, err := sm.allocateCheckout(checkout, nil); err != nil {
		t.Fatalf("allocateCheckout() error = %v", err)
	}
	if _, err := sm.Allocate("myapp-legacy"); err != nil {
		t.Fatalf("Allocate() error = %v", err)
	}

	writeFakeDocker(t) // no containers

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 2 {
		t.Fatalf("ListStackSlots() = %+v, want 2 entries", slots)
	}
	if slots[0].CheckoutPath != checkout || slots[0].Containers != 0 {
		t.Errorf("slot 1 = %+v, want CheckoutPath=%q Containers=0", slots[0], checkout)
	}
	if slots[1].CheckoutPath != "" || slots[1].Containers != 0 {
		t.Errorf("slot 2 = %+v, want empty CheckoutPath Containers=0", slots[1])
	}
}

func TestListStackSlots_EmptyReconciliationHoldMarksHeld(t *testing.T) {
	composePath, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := newTestAgentConfigWithSlots(t, "myapp", composePath)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	claimsPath := filepath.Join(home, ".config", "grove", "lifecycle", "claims.json")
	if err := os.MkdirAll(filepath.Dir(claimsPath), 0755); err != nil {
		t.Fatal(err)
	}
	orig := SlotInfo{Slot: 1, Worktree: "myapp-old"}
	hold := reconciliationHold{
		Pool:             composePath,
		Ledger:           filepath.Join(composePath, "agent-stacks", ".slots.json"),
		Slot:             1,
		Projects:         []string{"myapp-agent-1", "legacy-agent-1"},
		ObservedCheckout: filepath.Join(composePath, "myapp-old"),
		ContainerIDs:     []string{"abc123"},
		Original:         orig,
	}
	hold.ID = reconcileHash(hold)
	action := ReconcileAction{
		Kind:   "hold_conflict",
		Record: &orig,
		Hold:   &hold,
	}
	action.ID = reconcileHash(action)
	reg := lifecycleRegistry{
		Version: 2,
		Claims:  []lifecycleClaim{},
		Holds:   []reconciliationHold{hold},
		History: []reconciliationReceipt{
			{
				ID: reconcileHash(struct {
					Input     string
					Selection []string
				}{"hash", []string{action.ID}}),
				InputHash: "hash",
				Selection: []string{action.ID},
				Actions:   []ReconcileAction{action},
			},
		},
	}
	data, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claimsPath, data, 0644); err != nil {
		t.Fatal(err)
	}

	writeFakeDocker(t) // no containers

	slots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots() error = %v", err)
	}
	if len(slots) != 1 {
		t.Fatalf("ListStackSlots() = %+v, want 1 entry", slots)
	}
	got := slots[0]
	if got.Slot != 1 || !got.Foreign || !got.Held || got.Running || got.Project != "" || got.Containers != 0 {
		t.Errorf("slot 1 = %+v, want Foreign=true Held=true Running=false Project=\"\" Containers=0", got)
	}

	writeFakeDocker(t,
		"legacy-agent-1|"+composePath+"|exited",
		"legacy-agent-1|"+composePath+"|exited",
	)
	stoppedSlots, err := ListStackSlots(cfg)
	if err != nil {
		t.Fatalf("ListStackSlots(stopped hold) error = %v", err)
	}
	if len(stoppedSlots) != 1 {
		t.Fatalf("ListStackSlots(stopped hold) = %+v, want 1 entry", stoppedSlots)
	}
	gotStopped := stoppedSlots[0]
	if gotStopped.Slot != 1 || !gotStopped.Foreign || !gotStopped.Held || gotStopped.Running || gotStopped.Project != "legacy-agent-1" || gotStopped.Containers != 2 {
		t.Errorf("stopped held slot 1 = %+v, want Foreign=true Held=true Running=false Project=legacy-agent-1 Containers=2", gotStopped)
	}
}
