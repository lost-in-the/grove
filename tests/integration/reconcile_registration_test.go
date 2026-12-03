//go:build integration && !windows

package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/output"
	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestReconcileRegistrationFailureJSON(t *testing.T) {
	isolateLifecycleHome(t)
	binary := buildGroveBinary(t)
	for _, nested := range []bool{false, true} {
		name := "probe-failure"
		if nested {
			name = "root-mismatch"
		}
		t.Run(name, func(t *testing.T) {
			repo := testhelper.SetupRailsFixture(t)
			pool := t.TempDir()
			transactionConfig(t, repo, pool, "sample", "stacks/template.yml")
			testhelper.WriteFile(t, filepath.Join(pool, "stacks", "template.yml"), "services: {}\n")
			root := filepath.Join(filepath.Dir(repo), "registered")
			if nested {
				root = filepath.Join(repo, "registered")
			}
			testhelper.RunGit(t, repo, "worktree", "add", "-b", "registered", root)
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "saved-git")); err != nil {
				t.Fatal(err)
			}
			sub := filepath.Join(repo, "sub")
			if err := os.Mkdir(sub, 0755); err != nil {
				t.Fatal(err)
			}
			paths := []string{filepath.Join(repo, ".grove", "config.toml"), filepath.Join(repo, ".git", "info", "exclude"), filepath.Join(repo, ".git", "worktrees", "registered", "gitdir")}
			before := make([][]byte, len(paths))
			for i, p := range paths {
				before[i], err = os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			cmd := exec.Command(binary, "reconcile", "--json", "--check-update")
			cmd.Dir = sub
			cmd.Env = append(slotDiscoveryEnv(), "AGENT_SLOT=88", "COMPOSE_PROJECT_NAME=unrelated", "GROVE_LOG="+filepath.Join(os.Getenv("HOME"), "diagnostic.log"))
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err = cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 4 || stdout.Len() != 0 {
				t.Fatalf("unexpected result: %v stdout=%q", err, stdout.String())
			}
			var failure output.JSONError
			if err := json.Unmarshal(stderr.Bytes(), &failure); err != nil {
				t.Fatal(err)
			}
			want := "git root probe failed"
			if nested {
				want = "git root mismatch"
			}
			if !failure.Error || failure.Code != 4 || !strings.Contains(failure.Message, root) || !strings.Contains(failure.Message, want) {
				t.Fatalf("unexpected diagnostic: %+v", failure)
			}
			for i, p := range paths {
				after, err := os.ReadFile(p)
				if err != nil || !bytes.Equal(before[i], after) {
					t.Fatal("diagnosis changed config/excludes/registration")
				}
			}
			for _, p := range []string{filepath.Join(os.Getenv("HOME"), "diagnostic.log"), filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle"), filepath.Join(pool, "stacks", ".slots.json")} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatal("diagnosis created runtime metadata/logging")
				}
			}
		})
	}
}
