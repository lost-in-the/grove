//go:build integration && !windows

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestCapabilitiesFreshProcessOffline(t *testing.T) {
	binary := buildGroveBinary(t)
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); w.WriteHeader(http.StatusBadGateway) }))
	defer proxy.Close()
	for _, mode := range []string{"missing-home", "unwritable-home", "corrupt-state"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			cwd := filepath.Join(root, "outside-git")
			home := filepath.Join(root, "home")
			bin := filepath.Join(root, "bin")
			for _, p := range []string{cwd, bin} {
				if err := os.Mkdir(p, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "missing-home" {
				if err := os.Mkdir(home, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "corrupt-state" {
				for _, p := range []string{filepath.Join(home, ".config", "grove", "config.toml"), filepath.Join(home, ".config", "grove", "lifecycle", "claims.json"), filepath.Join(cwd, ".grove", "config.toml")} {
					testhelper.WriteFile(t, p, "{invalid")
				}
			}
			if mode == "unwritable-home" {
				if err := os.Chmod(home, 0500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(home, 0700) })
			}
			marker := filepath.Join(root, "subprocess-called")
			for _, name := range []string{"git", "docker", "curl", "wget", "gh", "tmux", "herdr", "sh", "bash"} {
				if name == "docker" && mode == "missing-home" {
					continue
				}
				file := filepath.Join(bin, name)
				testhelper.WriteFile(t, file, "#!/bin/sh\nprintf '%s\\n' \"$0\" >> \"$CAP_SUBPROCESS_MARKER\"\nexit 97\n")
				if err := os.Chmod(file, 0755); err != nil {
					t.Fatal(err)
				}
			}
			fingerprint := func() string {
				t.Helper()
				h := sha256.New()
				if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					info, err := d.Info()
					if err != nil {
						return err
					}
					fmt.Fprintf(h, "%s\x00%s\x00", p, info.Mode())
					if !d.IsDir() {
						b, err := os.ReadFile(p)
						if err != nil {
							return err
						}
						_, _ = h.Write(b)
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				return fmt.Sprintf("%x", h.Sum(nil))
			}
			env := append(slotDiscoveryEnv(), "HOME="+home, "PATH="+bin, "GROVE_CONFIG="+filepath.Join(home, ".config", "grove", "config.toml"), "GROVE_LOG=1", "GROVE_DEBUG="+filepath.Join(root, "debug.log"), "CAP_SUBPROCESS_MARKER="+marker, "GIT_DIR="+filepath.Join(root, "hostile-git"), "GIT_WORK_TREE="+cwd, "GIT_COMMON_DIR="+filepath.Join(root, "hostile-common"), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.worktree", "GIT_CONFIG_VALUE_0="+home, "AGENT_SLOT=88", "COMPOSE_PROJECT_NAME=unrelated", "DOCKER_HOST=unix:///unreachable/docker.sock", "DOCKER_CONFIG="+home, "GROVE_SHELL=1", "GROVE_TUI=1", "HTTP_PROXY="+proxy.URL, "HTTPS_PROXY="+proxy.URL, "ALL_PROXY="+proxy.URL, "NO_PROXY=")
			cases := []struct {
				args []string
				fail bool
			}{
				{[]string{"capabilities"}, false},
				{[]string{"capabilities", "--json", "--check-update"}, false},
				{[]string{"--check-update", "capabilities", "--json"}, false},
				{[]string{"capabilities", "--help"}, false},
				{[]string{"help", "capabilities"}, false},
				{[]string{"--check-update", "help", "capabilities"}, false},
				{[]string{"capabilities", "--json=false"}, false},
				{[]string{"capabilities", "--help", "unexpected"}, true},
				{[]string{"--not-a-flag", "capabilities"}, true},
				{[]string{"capabilities", "unexpected"}, true},
				{[]string{"capabilities", "--not-a-flag"}, true},
				{[]string{"capabilities", "--json=invalid"}, true},
				{[]string{"capabilities", "--log", filepath.Join(root, "explicit.log")}, true},
			}
			for index, tt := range cases {
				before := fingerprint()
				var stdout, stderr bytes.Buffer
				cmd := exec.Command(binary, tt.args...)
				cmd.Dir = cwd
				cmd.Env = env
				if index%2 == 0 {
					cmd.Env = append(append([]string(nil), env...), "GROVE_LOG="+filepath.Join(root, "explicit.log"))
				}
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				err := cmd.Run()
				if tt.fail {
					var exit *exec.ExitError
					if !errors.As(err, &exit) || exit.ExitCode() != 4 || stdout.Len() != 0 {
						t.Fatalf("invalid args %v: %v stdout=%q stderr=%q", tt.args, err, stdout.String(), stderr.String())
					}
					var problem output.JSONError
					if err := json.Unmarshal(stderr.Bytes(), &problem); err != nil || !problem.Error || problem.Code != 4 {
						t.Fatalf("unstructured error %q", stderr.String())
					}
				} else {
					if err != nil || stderr.Len() != 0 {
						t.Fatalf("%v: %v stderr=%q", tt.args, err, stderr.String())
					}
					var d map[string]any
					if err := json.Unmarshal(stdout.Bytes(), &d); err != nil || d["schema_version"] != float64(1) {
						t.Fatalf("invalid declaration: %s", stdout.String())
					}
					if strings.Contains(stdout.String(), root) {
						t.Fatal("declaration leaked local paths")
					}
				}
				if before != fingerprint() {
					t.Fatal("preflight wrote files or launched a trapped subprocess")
				}
				if requests.Load() != 0 {
					t.Fatal("preflight attempted network access")
				}
			}
			// Where available, prohibit all child forks/network/writes and project/home
			// reads at the OS boundary, including absolute-path subprocesses.
			if runtime.GOOS == "darwin" {
				sandbox, err := exec.LookPath("sandbox-exec")
				if err != nil {
					t.Log("sandbox-exec absent; PATH/network/file traps only")
					return
				}
				canonical, err := filepath.EvalSymlinks(root)
				if err != nil {
					t.Fatal(err)
				}
				profile := fmt.Sprintf(`(version 1)(allow default)(deny process-fork)(deny network*)(deny file-write*)(deny file-read* (subpath %q))`, canonical)
				cmd := exec.Command(sandbox, "-p", profile, binary, "capabilities", "--json", "--check-update")
				cmd.Dir = cwd
				cmd.Env = append(env, "GROVE_LOG="+filepath.Join(root, "explicit.log"))
				var sandboxError bytes.Buffer
				cmd.Stderr = &sandboxError
				out, err := cmd.Output()
				if err != nil || sandboxError.Len() != 0 {
					t.Fatalf("OS-enforced read-only preflight: %v", err)
				}
				if !json.Valid(out) {
					t.Fatal("invalid sandbox declaration")
				}
			}
		})
	}
}

// A release-looking label or injected Commit cannot replace unavailable Go VCS
// metadata. This exercises an actual unstamped binary, not just a model fixture.
func TestCapabilitiesUnstampedBuild(t *testing.T) {
	root, err := repoRootDir()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "grove")
	flags := "-X github.com/lost-in-the/grove/internal/version.Version=99.0.0 -X github.com/lost-in-the/grove/internal/version.Commit=" + strings.Repeat("a", 40)
	build := exec.Command("go", "build", "-buildvcs=false", "-ldflags", flags, "-o", binary, "./cmd/grove")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	cmd := exec.Command(binary, "capabilities", "--json", "--check-update")
	cmd.Dir = t.TempDir()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("unstamped preflight: %v %s", err, stderr.String())
	}
	var declaration struct {
		Build struct {
			Version  string
			Revision *string
			Modified *bool
		}
	}
	if err := json.Unmarshal(out, &declaration); err != nil {
		t.Fatal(err)
	}
	if declaration.Build.Version != "99.0.0" || declaration.Build.Revision != nil || declaration.Build.Modified != nil || !bytes.Contains(out, []byte(`"revision": null`)) || !bytes.Contains(out, []byte(`"modified": null`)) {
		t.Fatal("release label inferred missing provenance")
	}
}
