package docker

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/hooks"
)

func newTestAgentConfig(t *testing.T) *config.Config {
	t.Helper()
	tmpDir := t.TempDir()
	enabled := true
	return &config.Config{
		ProjectName: "myapp",
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     tmpDir,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app", "app_worker"},
						TemplatePath: "agent-stacks/template.yml",
						URLPattern:   "https://agent-{slot}--app.example.com",
					},
				},
			},
		},
	}
}

func TestAgentExternalStrategy_OnPreSwitch(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	ctx := &hooks.Context{Worktree: "test"}
	if err := s.OnPreSwitch(ctx); err != nil {
		t.Errorf("OnPreSwitch() error = %v, want nil", err)
	}
}

// captureStdout replaces os.Stdout with a pipe, runs f, then restores os.Stdout
// and returns everything written to it as a string.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("captureStdout: os.Pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	f()

	if err := w.Close(); err != nil {
		t.Fatalf("captureStdout: close write end: %v", err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("captureStdout: copy: %v", err)
	}
	return buf.String()
}

func TestAgentExternalStrategy_OnPostSwitch_EmptyPath(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	t.Setenv("GROVE_SHELL", "1")
	out := captureStdout(t, func() {
		ctx := &hooks.Context{Worktree: "test"} // WorktreePath intentionally empty
		if err := s.OnPostSwitch(ctx); err != nil {
			t.Errorf("OnPostSwitch() error = %v, want nil", err)
		}
	})
	if out != "" {
		t.Errorf("OnPostSwitch with empty WorktreePath emitted %q, want nothing", out)
	}
}

// captureStderr replaces os.Stderr with a pipe, runs f, then restores it and
// returns everything written.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("captureStderr: os.Pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = orig }()

	f()

	if err := w.Close(); err != nil {
		t.Fatalf("captureStderr: close write end: %v", err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("captureStderr: copy: %v", err)
	}
	return buf.String()
}

// switchWithNoSlot runs OnPostSwitch for a worktree with no allocated slot and
// returns what reached stdout and stderr.
func switchWithNoSlot(t *testing.T, s *agentExternalStrategy, wtPath string) (stdout, stderr string) {
	t.Helper()
	t.Setenv("GROVE_SHELL", "1")
	stderr = captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			ctx := &hooks.Context{Worktree: filepath.Base(wtPath), WorktreePath: wtPath}
			if err := s.OnPostSwitch(ctx); err != nil {
				t.Errorf("OnPostSwitch() error = %v, want nil", err)
			}
		})
	})
	return stdout, stderr
}

func TestAgentExternalStrategy_OnPostSwitch_NoSlot_WarnsStackNotBroughtHere(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)
	envPath := filepath.Join(cfg.Plugins.Docker.External.Path, ".env")
	if err := os.WriteFile(envPath, []byte("APP_DIR=./myapp-main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout, stderr := switchWithNoSlot(t, s, "/tmp/myapp-feature")

	if stdout != "" {
		t.Errorf("stdout = %q, want nothing (stdout may carry JSON or shell directives)", stdout)
	}
	for _, want := range []string{
		"agent mode: 'myapp-feature' has no isolated stack",
		"The stack was not brought here (it is on 'myapp-main')",
		"grove up --isolated",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q, got:\n%s", want, stderr)
		}
	}
}

func TestAgentExternalStrategy_OnPostSwitch_NoSlot_SharedStackAlreadyOnWorktree(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)
	envPath := filepath.Join(cfg.Plugins.Docker.External.Path, ".env")
	if err := os.WriteFile(envPath, []byte("APP_DIR=./myapp-feature\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wtPath := filepath.Join(cfg.Plugins.Docker.External.Path, "myapp-feature")

	stdout, stderr := switchWithNoSlot(t, s, wtPath)

	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
	if !strings.Contains(stderr, "the stack is already on 'myapp-feature'") {
		t.Errorf("stderr should say the shared stack already serves this worktree, got:\n%s", stderr)
	}
	if strings.Contains(stderr, "not brought here") || strings.Contains(stderr, "grove up") {
		t.Errorf("stderr must not warn when the shared stack already matches, got:\n%s", stderr)
	}
}

func TestAgentExternalStrategy_OnPostSwitch_NoSlot_EnvFileUnset(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	_, stderr := switchWithNoSlot(t, s, "/tmp/myapp-feature")

	if !strings.Contains(stderr, "not brought here") || !strings.Contains(stderr, "grove up --isolated") {
		t.Errorf("stderr should still warn when the env file has no value, got:\n%s", stderr)
	}
	if strings.Contains(stderr, "(it is on") {
		t.Errorf("stderr should not name a configured worktree when none is known, got:\n%s", stderr)
	}
}

func TestAgentSlotsFile_AbsoluteTemplatePath(t *testing.T) {
	cfg := newTestAgentConfig(t)
	tmplDir := t.TempDir()
	cfg.Plugins.Docker.External.Agent.TemplatePath = filepath.Join(tmplDir, "template.yml")

	want := filepath.Join(tmplDir, ".slots.json")
	if got := newAgentExternalStrategy(cfg).slots.slotsFile; got != want {
		t.Errorf("strategy slots file = %q, want %q", got, want)
	}
	if got := buildSlotManager(cfg).slotsFile; got != want {
		t.Errorf("buildSlotManager slots file = %q, want %q", got, want)
	}
}

func TestHasActiveAgentSlot_AbsoluteTemplatePath(t *testing.T) {
	cfg := newTestAgentConfig(t)
	tmplDir := t.TempDir()
	cfg.Plugins.Docker.External.Agent.TemplatePath = filepath.Join(tmplDir, "template.yml")

	if _, err := NewSlotManager(filepath.Join(tmplDir, ".slots.json"), 3).Allocate("myapp-feature"); err != nil {
		t.Fatal(err)
	}
	if !HasActiveAgentSlot(cfg, "/tmp/myapp-feature") {
		t.Error("HasActiveAgentSlot should read the ledger next to an absolute template_path")
	}
}

func TestAgentExternalStrategy_OnPostSwitch_CorruptedSlotsFile(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	// Write a malformed JSON file at the slots path so FindSlot returns an error.
	if err := os.MkdirAll(filepath.Dir(s.slots.slotsFile), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(s.slots.slotsFile, []byte("{not valid json"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	t.Setenv("GROVE_SHELL", "1")

	// Capture stderr — the warning goes there, not stdout.
	origStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stderr = w
	defer func() { os.Stderr = origStderr }()

	stdoutOut := captureStdout(t, func() {
		ctx := &hooks.Context{
			Worktree:     "myapp-feature",
			WorktreePath: "/tmp/myapp-feature",
		}
		if err := s.OnPostSwitch(ctx); err != nil {
			t.Errorf("OnPostSwitch() error = %v, want nil (should not block switch)", err)
		}
	})

	if err := w.Close(); err != nil {
		t.Fatalf("close stderr write end: %v", err)
	}
	var stderrBuf bytes.Buffer
	if _, err := io.Copy(&stderrBuf, r); err != nil {
		t.Fatalf("read stderr: %v", err)
	}

	if stdoutOut != "" {
		t.Errorf("OnPostSwitch with corrupted slots file emitted stdout %q, want nothing", stdoutOut)
	}
	if !strings.Contains(stderrBuf.String(), "could not read agent slots") {
		t.Errorf("expected 'could not read agent slots' warning on stderr, got %q", stderrBuf.String())
	}
}

func TestAgentExternalStrategy_OnPostSwitch_WithSlot(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	// The slots file lives under <compose-path>/agent-stacks/.slots.json — ensure
	// that directory exists before calling Allocate.
	_ = os.MkdirAll(filepath.Dir(s.slots.slotsFile), 0755)

	// Pre-allocate a slot for the worktree
	wtName := "myapp-feature"
	slot, err := s.slots.Allocate(wtName)
	if err != nil {
		t.Fatalf("Allocate() error = %v", err)
	}

	t.Setenv("GROVE_SHELL", "1")
	out := captureStdout(t, func() {
		ctx := &hooks.Context{
			Worktree:     wtName,
			WorktreePath: "/tmp/" + wtName,
		}
		if err := s.OnPostSwitch(ctx); err != nil {
			t.Errorf("OnPostSwitch() error = %v, want nil", err)
		}
	})

	wantProject := fmt.Sprintf("env:COMPOSE_PROJECT_NAME=myapp-agent-%d\n", slot)
	wantEnvVar := fmt.Sprintf("env:APP_DIR=/tmp/%s\n", wtName)
	if !strings.Contains(out, wantProject) {
		t.Errorf("OnPostSwitch missing %q in output: %q", wantProject, out)
	}
	if !strings.Contains(out, wantEnvVar) {
		t.Errorf("OnPostSwitch missing %q in output: %q (env_var should be emitted alongside COMPOSE_PROJECT_NAME for manual docker compose calls)", wantEnvVar, out)
	}
}

func TestAgentExternalStrategy_Up_EmitsEnvDirective(t *testing.T) {
	writeFakeDocker(t)
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	// Create the slots directory so Allocate can write the slots file.
	_ = os.MkdirAll(filepath.Dir(s.slots.slotsFile), 0755)

	t.Setenv("GROVE_SHELL", "1")
	worktreePath := "/tmp/myapp-up-test"

	// Fake Docker confirms empty occupancy and accepts startup; verify the
	// shell directives emitted for the allocated slot.
	out := captureStdout(t, func() {
		_ = s.Up(worktreePath, true)
	})

	if !strings.Contains(out, "env:COMPOSE_PROJECT_NAME=myapp-agent-") {
		t.Errorf("Up() stdout = %q, want env:COMPOSE_PROJECT_NAME=myapp-agent-N line", out)
	}
	if !strings.Contains(out, "env:APP_DIR=/tmp/myapp-up-test") {
		t.Errorf("Up() stdout = %q, want env:APP_DIR=<worktreePath> line", out)
	}
}

// TestAgentExternalStrategy_Up_ReportsForeignSlotConflict simulates the race
// where another grove project's compose stack claims a slot in the gap
// between grove's pre-allocation occupancy check and the actual
// `docker compose up` call (#147). The fake `docker` binary reports no
// occupants on the first `ps` query (the pre-check), fails the `compose up`
// invocation (simulating a container-name conflict), then reports the
// conflicting project on the second `ps` query (the post-failure re-check).
// Up() should surface the holder's compose project name instead of the raw
// daemon error, and release the now-stale local slot record.
func TestAgentExternalStrategy_Up_ReportsForeignSlotConflict(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}

	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)
	_ = os.MkdirAll(filepath.Dir(s.slots.slotsFile), 0755)

	composePath := filepath.Dir(s.resolveTemplatePaths()[0])
	stateFile := filepath.Join(t.TempDir(), "ps-calls")

	fakeDockerDir := t.TempDir()
	fakeDockerScript := `#!/bin/sh
if [ "$1" = "ps" ]; then
  if [ ! -f "` + stateFile + `" ]; then
    touch "` + stateFile + `"
    exit 0
  fi
  echo 'otherapp-agent-1|` + composePath + `|running'
  exit 0
fi
if [ "$1" = "compose" ]; then
  echo "docker: container name already in use" >&2
  exit 1
fi
exit 0
`
	fakeDockerPath := fakeDockerDir + "/docker"
	if err := os.WriteFile(fakeDockerPath, []byte(fakeDockerScript), 0755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}
	origPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeDockerDir+":"+origPath)
	t.Setenv("GROVE_SHELL", "1")

	worktreePath := "/tmp/myapp-conflict-test"
	err := s.Up(worktreePath, true)
	if err == nil {
		t.Fatal("Up() expected error, got nil")
	}
	if !strings.Contains(err.Error(), "otherapp-agent-1") {
		t.Errorf("Up() error = %v, want it to name the holding compose project", err)
	}
	if !strings.Contains(err.Error(), "slot 1") {
		t.Errorf("Up() error = %v, want it to name the slot number", err)
	}

	slot, findErr := s.slots.FindSlot(filepath.Base(worktreePath))
	if findErr != nil {
		t.Fatalf("FindSlot() error = %v", findErr)
	}
	if slot != 0 {
		t.Errorf("FindSlot() after conflict = %d, want 0 (stale allocation released)", slot)
	}
}

func TestAgentExternalStrategy_OnPostCreate_NoPaths(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	ctx := &hooks.Context{Worktree: "test"}
	if err := s.OnPostCreate(ctx); err != nil {
		t.Errorf("OnPostCreate() with no paths error = %v, want nil", err)
	}
}

func TestAgentExternalStrategy_ComposeProjectName(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	tests := []struct {
		name string
		slot int
		want string
	}{
		{"slot 1", 1, "myapp-agent-1"},
		{"slot 5", 5, "myapp-agent-5"},
		{"slot 0 ephemeral", 0, "myapp-agent-ephemeral"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := s.composeProjectName(tt.slot)
			if got != tt.want {
				t.Errorf("composeProjectName(%d) = %q, want %q", tt.slot, got, tt.want)
			}
		})
	}
}

func TestAgentExternalStrategy_ComposeProjectName_DefaultProject(t *testing.T) {
	cfg := newTestAgentConfig(t)
	cfg.ProjectName = ""
	s := newAgentExternalStrategy(cfg)

	got := s.composeProjectName(2)
	want := "grove-agent-2"
	if got != want {
		t.Errorf("composeProjectName(2) with empty project = %q, want %q", got, want)
	}
}

func TestAgentExternalStrategy_ResolveTemplatePaths(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	// Relative path should be joined with compose path
	got := s.resolveTemplatePaths()
	if len(got) != 1 {
		t.Fatalf("resolveTemplatePaths() returned %d paths, want 1", len(got))
	}
	if !strings.HasSuffix(got[0], "agent-stacks/template.yml") {
		t.Errorf("resolveTemplatePaths()[0] = %q, want suffix 'agent-stacks/template.yml'", got[0])
	}

	// Absolute path should be returned as-is
	s.agent.TemplatePath = "/abs/path/template.yml"
	got = s.resolveTemplatePaths()
	if len(got) != 1 || got[0] != "/abs/path/template.yml" {
		t.Errorf("resolveTemplatePaths() = %v, want ['/abs/path/template.yml']", got)
	}
}

func TestAgentExternalStrategy_ResolveTemplatePaths_WithOverlays(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	// Mix of relative and absolute overlays.
	s.agent.TemplatePath = "agent-stacks/template.yml"
	s.agent.TemplateOverlays = []string{
		"agent-stacks/dev.yml",
		"/abs/overlay.yml",
	}

	got := s.resolveTemplatePaths()
	if len(got) != 3 {
		t.Fatalf("resolveTemplatePaths() returned %d paths, want 3 (base + 2 overlays)", len(got))
	}
	if !strings.HasSuffix(got[0], "agent-stacks/template.yml") {
		t.Errorf("base path = %q, want suffix 'agent-stacks/template.yml'", got[0])
	}
	if !strings.HasSuffix(got[1], "agent-stacks/dev.yml") {
		t.Errorf("overlay[0] = %q, want suffix 'agent-stacks/dev.yml'", got[1])
	}
	if got[2] != "/abs/overlay.yml" {
		t.Errorf("overlay[1] = %q, want '/abs/overlay.yml'", got[2])
	}
}

func TestAgentExternalStrategy_AgentEnv(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	tests := []struct {
		name     string
		path     string
		slot     int
		wantLen  int
		wantSlot string
	}{
		{"with slot", "/tmp/wt", 2, 2, "AGENT_SLOT=2"},
		{"without slot", "/tmp/wt", 0, 1, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := s.agentEnv(tt.path, tt.slot)
			if len(env) != tt.wantLen {
				t.Errorf("agentEnv() returned %d vars, want %d", len(env), tt.wantLen)
			}
			if env[0] != "APP_DIR=/tmp/wt" {
				t.Errorf("agentEnv()[0] = %q, want APP_DIR=/tmp/wt", env[0])
			}
			if tt.wantSlot != "" && len(env) > 1 && env[1] != tt.wantSlot {
				t.Errorf("agentEnv()[1] = %q, want %q", env[1], tt.wantSlot)
			}
		})
	}
}

// initSlotGitRepo creates a small git repo with a commit on the given branch
// and returns its path, following the convention in internal/git/branch_test.go.
func initSlotGitRepo(t *testing.T, branchName string) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command %v failed: %v\n%s", args, err, out)
		}
	}

	run("git", "init", "-b", branchName)
	run("git", "commit", "--allow-empty", "-m", "init")

	return dir
}

func TestAgentExternalStrategy_AgentEnv_GitMetadata_Disabled(t *testing.T) {
	cfg := newTestAgentConfig(t)
	s := newAgentExternalStrategy(cfg)

	repoPath := initSlotGitRepo(t, "main")

	env := s.agentEnv(repoPath, 1)
	for _, e := range env {
		if strings.HasPrefix(e, "GROVE_SLOT_GIT_SHA=") || strings.HasPrefix(e, "GROVE_SLOT_GIT_BRANCH=") {
			t.Errorf("agentEnv() included %q, want no git metadata when export_git_metadata is unset", e)
		}
	}
}

func TestAgentExternalStrategy_AgentEnv_GitMetadata_Enabled(t *testing.T) {
	cfg := newTestAgentConfig(t)
	enabled := true
	cfg.Plugins.Docker.External.Agent.ExportGitMetadata = &enabled
	s := newAgentExternalStrategy(cfg)

	repoPath := initSlotGitRepo(t, "feature-branch")

	shaOut, err := exec.Command("git", "-C", repoPath, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("failed to resolve test repo HEAD: %v", err)
	}
	wantSHA := strings.TrimSpace(string(shaOut))

	env := s.agentEnv(repoPath, 1)

	var gotSHA, gotBranch string
	var sawSHA, sawBranch bool
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "GROVE_SLOT_GIT_SHA="); ok {
			gotSHA, sawSHA = v, true
		}
		if v, ok := strings.CutPrefix(e, "GROVE_SLOT_GIT_BRANCH="); ok {
			gotBranch, sawBranch = v, true
		}
	}

	if !sawSHA {
		t.Fatal("agentEnv() missing GROVE_SLOT_GIT_SHA")
	}
	if gotSHA != wantSHA {
		t.Errorf("GROVE_SLOT_GIT_SHA = %q, want %q", gotSHA, wantSHA)
	}
	if !sawBranch {
		t.Fatal("agentEnv() missing GROVE_SLOT_GIT_BRANCH")
	}
	if gotBranch != "feature-branch" {
		t.Errorf("GROVE_SLOT_GIT_BRANCH = %q, want %q", gotBranch, "feature-branch")
	}
}

func TestAgentExternalStrategy_AgentEnv_GitMetadata_DetachedHEAD(t *testing.T) {
	cfg := newTestAgentConfig(t)
	enabled := true
	cfg.Plugins.Docker.External.Agent.ExportGitMetadata = &enabled
	s := newAgentExternalStrategy(cfg)

	repoPath := initSlotGitRepo(t, "main")
	if out, err := exec.Command("git", "-C", repoPath, "checkout", "--detach", "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("failed to detach HEAD: %v\n%s", err, out)
	}

	env := s.agentEnv(repoPath, 1)

	var sawSHA bool
	var gotBranch string
	var sawBranch bool
	for _, e := range env {
		if strings.HasPrefix(e, "GROVE_SLOT_GIT_SHA=") {
			sawSHA = true
		}
		if v, ok := strings.CutPrefix(e, "GROVE_SLOT_GIT_BRANCH="); ok {
			gotBranch, sawBranch = v, true
		}
	}

	if !sawSHA {
		t.Error("agentEnv() missing GROVE_SLOT_GIT_SHA on detached HEAD")
	}
	if !sawBranch {
		t.Error("agentEnv() missing GROVE_SLOT_GIT_BRANCH key on detached HEAD")
	}
	if gotBranch != "" {
		t.Errorf("GROVE_SLOT_GIT_BRANCH = %q on detached HEAD, want empty", gotBranch)
	}
}

func TestAgentExternalStrategy_AgentEnv_GitMetadata_NonGitPath(t *testing.T) {
	cfg := newTestAgentConfig(t)
	enabled := true
	cfg.Plugins.Docker.External.Agent.ExportGitMetadata = &enabled
	s := newAgentExternalStrategy(cfg)

	// Not a git repo at all — must degrade gracefully, not error/panic.
	nonRepo := t.TempDir()

	env := s.agentEnv(nonRepo, 1)

	var sawSHA, sawBranch bool
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "GROVE_SLOT_GIT_SHA="); ok {
			sawSHA = true
			if v != "" {
				t.Errorf("GROVE_SLOT_GIT_SHA = %q for non-git path, want empty", v)
			}
		}
		if v, ok := strings.CutPrefix(e, "GROVE_SLOT_GIT_BRANCH="); ok {
			sawBranch = true
			if v != "" {
				t.Errorf("GROVE_SLOT_GIT_BRANCH = %q for non-git path, want empty", v)
			}
		}
	}
	if !sawSHA || !sawBranch {
		t.Error("agentEnv() should still emit GROVE_SLOT_GIT_SHA/BRANCH keys (empty) for a non-git path")
	}
}

func TestAgentComposeCommand(t *testing.T) {
	cmd := agentComposeCommand("/tmp/compose", []string{"/tmp/compose/template.yml"}, "myapp-agent-1", []string{"APP_DIR=/app"}, "up", "-d", "app")

	if cmd.Dir != "/tmp/compose" {
		t.Errorf("cmd.Dir = %q, want /tmp/compose", cmd.Dir)
	}

	wantArgs := []string{"docker", "compose", "-f", "/tmp/compose/template.yml", "-p", "myapp-agent-1", "up", "-d", "app"}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("cmd.Args length = %d, want %d: %v", len(cmd.Args), len(wantArgs), cmd.Args)
	}
	for i, want := range wantArgs {
		if cmd.Args[i] != want {
			t.Errorf("cmd.Args[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}
}

func TestAgentComposeCommand_MultipleTemplates(t *testing.T) {
	cmd := agentComposeCommand(
		"/tmp/compose",
		[]string{"/tmp/compose/base.yml", "/tmp/compose/overlay-a.yml", "/tmp/compose/overlay-b.yml"},
		"myapp-agent-1",
		nil,
		"up", "-d",
	)

	wantArgs := []string{
		"docker", "compose",
		"-f", "/tmp/compose/base.yml",
		"-f", "/tmp/compose/overlay-a.yml",
		"-f", "/tmp/compose/overlay-b.yml",
		"-p", "myapp-agent-1",
		"up", "-d",
	}
	if len(cmd.Args) != len(wantArgs) {
		t.Fatalf("cmd.Args = %v, want %v", cmd.Args, wantArgs)
	}
	for i, want := range wantArgs {
		if cmd.Args[i] != want {
			t.Errorf("cmd.Args[%d] = %q, want %q", i, cmd.Args[i], want)
		}
	}
}

func TestAgentComposeCommand_WithEnv(t *testing.T) {
	cmd := agentComposeCommand("/tmp", []string{"/tmp/template.yml"}, "test-agent-1", []string{"FOO=bar"}, "up")
	if len(cmd.Env) == 0 {
		t.Error("Expected env vars to be set")
	}
}

func TestAgentComposeCommand_WithoutEnv(t *testing.T) {
	cmd := agentComposeCommand("/tmp", []string{"/tmp/template.yml"}, "test-agent-1", nil, "up")
	if !strings.Contains(strings.Join(cmd.Env, "\n"), "GROVE_CHECKOUT_DOMAIN=") {
		t.Fatal("routing environment was not cleared")
	}
}

func TestResolveComposePath(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"absolute path unchanged", "/tmp/shared-infra"},
		{"tilde path resolved", "~/shared-infra"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveComposePath(tt.path)
			if strings.HasPrefix(got, "~") {
				t.Errorf("resolveComposePath(%q) = %q, should not start with ~", tt.path, got)
			}
			if tt.path == "/tmp/shared-infra" && got != "/tmp/shared-infra" {
				t.Errorf("resolveComposePath(%q) = %q, want %q", tt.path, got, tt.path)
			}
		})
	}
}

func TestIsAgentMode(t *testing.T) {
	enabled := true
	disabled := false

	tests := []struct {
		name   string
		envVal string
		cfg    *config.Config
		want   bool
	}{
		{
			name:   "env not set",
			envVal: "",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
						External: &config.ExternalComposeConfig{
							Agent: &config.AgentStackConfig{Enabled: &enabled},
						},
					},
				},
			},
			want: false,
		},
		{
			name:   "env set and agent enabled",
			envVal: "1",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
						External: &config.ExternalComposeConfig{
							Agent: &config.AgentStackConfig{Enabled: &enabled},
						},
					},
				},
			},
			want: true,
		},
		{
			name:   "any non-empty env value counts, matching config",
			envVal: "true",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
						External: &config.ExternalComposeConfig{
							Agent: &config.AgentStackConfig{Enabled: &enabled},
						},
					},
				},
			},
			want: true,
		},
		{
			name:   "env set but agent disabled",
			envVal: "1",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
						External: &config.ExternalComposeConfig{
							Agent: &config.AgentStackConfig{Enabled: &disabled},
						},
					},
				},
			},
			want: false,
		},
		{
			name:   "env set but no agent config",
			envVal: "1",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode:     "external",
						External: &config.ExternalComposeConfig{},
					},
				},
			},
			want: false,
		},
		{
			name:   "env set but no external config",
			envVal: "1",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
					},
				},
			},
			want: false,
		},
		{
			name:   "env set but agent enabled is nil",
			envVal: "1",
			cfg: &config.Config{
				Plugins: config.PluginsConfig{
					Docker: config.DockerPluginConfig{
						Mode: "external",
						External: &config.ExternalComposeConfig{
							Agent: &config.AgentStackConfig{},
						},
					},
				},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envVal != "" {
				t.Setenv("GROVE_AGENT_MODE", tt.envVal)
			} else {
				t.Setenv("GROVE_AGENT_MODE", "")
			}
			got := isAgentMode(tt.cfg)
			if got != tt.want {
				t.Errorf("isAgentMode() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPlugin_InitAgentExternalStrategy(t *testing.T) {
	t.Setenv("GROVE_AGENT_MODE", "1")

	tmpDir := t.TempDir()
	enabled := true

	plugin := New()
	cfg := &config.Config{
		ProjectsDir: "/tmp/projects",
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     tmpDir,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app"},
						TemplatePath: "agent-stacks/template.yml",
					},
				},
			},
		},
	}

	_ = plugin.Init(cfg)

	if plugin.strategy == nil && plugin.enabled {
		t.Error("Strategy should be set when plugin is enabled")
	}

	if plugin.enabled {
		if _, ok := plugin.strategy.(*agentExternalStrategy); !ok {
			t.Errorf("Agent mode should use agentExternalStrategy, got %T", plugin.strategy)
		}
	}
}

func TestPlugin_InitExternalStrategy_NotAgentMode(t *testing.T) {
	t.Setenv("GROVE_AGENT_MODE", "")

	tmpDir := t.TempDir()
	enabled := true

	plugin := New()
	cfg := &config.Config{
		ProjectsDir: "/tmp/projects",
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     tmpDir,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app"},
						TemplatePath: "agent-stacks/template.yml",
					},
				},
			},
		},
	}

	_ = plugin.Init(cfg)

	if plugin.enabled {
		if _, ok := plugin.strategy.(*externalStrategy); !ok {
			t.Errorf("Without GROVE_AGENT_MODE, should use externalStrategy, got %T", plugin.strategy)
		}
	}
}

func TestPlugin_SetIsolated(t *testing.T) {
	t.Setenv("GROVE_AGENT_MODE", "")

	tmpDir := t.TempDir()
	enabled := true

	plugin := New()
	cfg := &config.Config{
		ProjectsDir: "/tmp/projects",
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     tmpDir,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app"},
						TemplatePath: "agent-stacks/template.yml",
					},
				},
			},
		},
	}

	plugin.SetIsolated(true)
	_ = plugin.Init(cfg)

	if plugin.enabled {
		if !plugin.IsIsolated() {
			t.Errorf("SetIsolated(true) should use agentExternalStrategy, got %T", plugin.strategy)
		}
	}
}

func TestPlugin_IsIsolated_False(t *testing.T) {
	t.Setenv("GROVE_AGENT_MODE", "")

	plugin := New()
	cfg := &config.Config{
		ProjectsDir: "/tmp/projects",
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
	_ = plugin.Init(cfg)

	if plugin.enabled && plugin.IsIsolated() {
		t.Error("IsIsolated() should be false without agent mode")
	}
}

func TestHasActiveAgentSlot(t *testing.T) {
	tmpDir := t.TempDir()
	enabled := true

	cfg := &config.Config{
		Plugins: config.PluginsConfig{
			Docker: config.DockerPluginConfig{
				Mode: "external",
				External: &config.ExternalComposeConfig{
					Path:     tmpDir,
					EnvVar:   "APP_DIR",
					Services: []string{"app"},
					Agent: &config.AgentStackConfig{
						Enabled:      &enabled,
						MaxSlots:     3,
						Services:     []string{"app"},
						TemplatePath: "agent-stacks/template.yml",
					},
				},
			},
		},
	}

	worktreePath := filepath.Join(tmpDir, "myapp-feature")

	// No slot allocated yet
	if HasActiveAgentSlot(cfg, worktreePath) {
		t.Error("HasActiveAgentSlot should be false before allocation")
	}

	// Allocate a slot
	slotsFile := filepath.Join(tmpDir, "agent-stacks", ".slots.json")
	_ = os.MkdirAll(filepath.Dir(slotsFile), 0755)
	sm := NewSlotManager(slotsFile, 3)
	_, err := sm.Allocate("myapp-feature")
	if err != nil {
		t.Fatalf("Failed to allocate slot: %v", err)
	}

	// Now should detect the active slot
	if !HasActiveAgentSlot(cfg, worktreePath) {
		t.Error("HasActiveAgentSlot should be true after allocation")
	}
}

func TestHasActiveAgentSlot_NilConfig(t *testing.T) {
	if HasActiveAgentSlot(nil, "/tmp/wt") {
		t.Error("HasActiveAgentSlot should be false for nil config")
	}
}

func TestHasActiveAgentSlot_NoAgentConfig(t *testing.T) {
	cfg := &config.Config{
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

	if HasActiveAgentSlot(cfg, "/tmp/wt") {
		t.Error("HasActiveAgentSlot should be false without agent config")
	}
}

func TestPlugin_RegisterHooks_IncludesPreRemove(t *testing.T) {
	plugin := New()
	cfg := &config.Config{}
	_ = plugin.Init(cfg)

	registry := hooks.NewRegistry()
	err := plugin.RegisterHooks(registry)
	if err != nil {
		t.Errorf("RegisterHooks() error = %v", err)
	}

	// Fire pre-remove — should not error even without agent mode
	ctx := &hooks.Context{
		Worktree: "test-worktree",
		Config:   cfg,
	}
	_ = registry.Fire(hooks.EventPreRemove, ctx)
}
