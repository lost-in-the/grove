//go:build integration

package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func isolateLifecycleHome(t *testing.T) {
	t.Helper()
	// Keep build caches outside the disposable runtime home. Module cache files
	// are read-only and otherwise prevent TempDir cleanup after a nested build.
	for _, key := range []string{"GOPATH", "GOCACHE"} {
		if os.Getenv(key) == "" {
			value, err := exec.Command("go", "env", key).Output()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(key, strings.TrimSpace(string(value)))
		}
	}
	if os.Getenv("DOCKER_CONFIG") == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("DOCKER_CONFIG", filepath.Join(home, ".docker"))
	}
	t.Setenv("HOME", t.TempDir())
}
