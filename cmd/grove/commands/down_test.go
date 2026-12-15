package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func buildDownTestBinary(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "grove")
	cmd := exec.Command("go", "build", "-o", binPath, "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build grove binary: %v\n%s", err, out)
	}
	return binPath
}

func downTestEnv(shimDir, logFile string) []string {
	var env []string
	for _, entry := range testhelper.GitEnv() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "AGENT_SLOT", "COMPOSE_PROJECT_NAME", "GROVE_AGENT_MODE", "PATH":
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"PATH="+shimDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GROVE_TEST_DOCKER_LOG="+logFile,
		"GROVE_NONINTERACTIVE=1",
		"GROVE_TUI=0",
	)
}

func TestDownNamedRefusedWithoutIsolatedConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell docker shim")
	}

	binary := buildDownTestBinary(t)

	shimDir := t.TempDir()
	shimPath := filepath.Join(shimDir, "docker")
	const shimScript = "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$GROVE_TEST_DOCKER_LOG\"\nexit 0\n"
	testhelper.WriteFile(t, shimPath, shimScript)
	if err := os.Chmod(shimPath, 0o755); err != nil {
		t.Fatalf("chmod docker shim: %v", err)
	}

	tests := []struct {
		name             string
		configTOML       func(stackDir string) string
		namedTargets     []string
		wantNoArgCompose string
		wantSharedNotice bool
	}{
		{
			name: "shared external mode with agent absent",
			configTOML: func(stackDir string) string {
				return fmt.Sprintf(`project_name = "rails-app"
[mux]
backend = "off"
[plugins.docker]
enabled = true
mode = "external"
[plugins.docker.external]
path = %q
env_var = "APP_DIR"
services = ["web"]
`, stackDir)
			},
			// Include "main" (configured shared checkout) to catch the suppressed
			// shared-stack notice scenario when running from another worktree.
			namedTargets:     []string{"main", "linked"},
			wantNoArgCompose: "compose stop web",
			wantSharedNotice: true,
		},
		{
			name: "shared external mode with agent disabled",
			configTOML: func(stackDir string) string {
				return fmt.Sprintf(`project_name = "rails-app"
[mux]
backend = "off"
[plugins.docker]
enabled = true
mode = "external"
[plugins.docker.external]
path = %q
env_var = "APP_DIR"
services = ["web"]
[plugins.docker.external.agent]
enabled = false
template_path = "agent.yml"
`, stackDir)
			},
			namedTargets:     []string{"main"},
			wantNoArgCompose: "compose stop web",
			wantSharedNotice: true,
		},
		{
			name: "local mode",
			configTOML: func(_ string) string {
				return `project_name = "rails-app"
[mux]
backend = "off"
[plugins.docker]
enabled = true
mode = "local"
`
			},
			namedTargets:     []string{"main"},
			wantNoArgCompose: "compose down",
			wantSharedNotice: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := testhelper.SetupRailsFixtureWithWorktrees(t, "linked")
			featureWT := filepath.Join(filepath.Dir(repo), "rails-app-linked")

			stackDir := filepath.Join(t.TempDir(), "shared-stack")
			testhelper.WriteFile(t, filepath.Join(stackDir, "docker-compose.yml"), "services:\n  web:\n    image: alpine\n")
			relMain, err := filepath.Rel(stackDir, repo)
			if err != nil {
				t.Fatalf("rel path: %v", err)
			}
			testhelper.WriteFile(t, filepath.Join(stackDir, ".env"), "APP_DIR="+relMain+"\n")
			testhelper.WriteFile(t, filepath.Join(repo, ".grove", "config.toml"), tt.configTOML(stackDir))

			for _, target := range tt.namedTargets {
				logFile := filepath.Join(t.TempDir(), "docker-"+target+".log")
				cmd := exec.Command(binary, "down", target)
				cmd.Dir = featureWT
				cmd.Env = downTestEnv(shimDir, logFile)
				out, err := cmd.CombinedOutput()
				if err == nil {
					t.Fatalf("grove down %s unexpectedly succeeded:\n%s", target, out)
				}
				gotOut := string(out)
				if !strings.Contains(gotOut, "isolated") || !strings.Contains(gotOut, "grove down") {
					t.Errorf("grove down %s error should explain isolated-only restriction and mention grove down, got:\n%s", target, gotOut)
				}
				if data, readErr := os.ReadFile(logFile); readErr == nil && strings.TrimSpace(string(data)) != "" {
					t.Fatalf("grove down %s must not invoke docker/compose, but logged:\n%s", target, data)
				}
			}

			// No-arg control: plain `grove down` must still stop the configured stack.
			noArgLog := filepath.Join(t.TempDir(), "docker-noarg.log")
			cmd := exec.Command(binary, "down")
			cmd.Dir = featureWT
			cmd.Env = downTestEnv(shimDir, noArgLog)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("plain grove down failed: %v\n%s", err, out)
			}
			if tt.wantSharedNotice && !strings.Contains(string(out), "Stopping the stack. It is on 'root', not here.") {
				t.Errorf("plain grove down missing shared stack notice, got:\n%s", out)
			}
			logged, err := os.ReadFile(noArgLog)
			if err != nil {
				t.Fatalf("plain grove down did not invoke docker shim: %v", err)
			}
			if !strings.Contains(string(logged), tt.wantNoArgCompose) {
				t.Errorf("plain grove down logged %q, want substring %q", strings.TrimSpace(string(logged)), tt.wantNoArgCompose)
			}
		})
	}
}

func TestSharedStackDownNotice(t *testing.T) {
	const current = "/work/myapp-feature"
	name := filepath.Base

	tests := []struct {
		name       string
		shared     bool
		configured string
		ok         bool
		want       string
	}{
		{name: "configured for another worktree", shared: true, configured: "/work/myapp-main", ok: true,
			want: "Stopping the stack. It is on 'myapp-main', not here."},
		{name: "configured for the current worktree", shared: true, configured: current, ok: true, want: ""},
		{name: "env var unset", shared: true, want: ""},
		{name: "not the shared stack", shared: false, configured: "/work/myapp-main", ok: true, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sharedStackDownNotice(tt.shared, tt.configured, tt.ok, current, name)
			if got != tt.want {
				t.Errorf("notice = %q, want %q", got, tt.want)
			}
		})
	}
}
