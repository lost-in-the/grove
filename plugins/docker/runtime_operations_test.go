//go:build !windows

package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestRuntimeOperationsVerifyIdentityBeforeMutation(t *testing.T) {
	for _, scenario := range []string{"running", "stopped", "missing", "ambiguous", "unknown", "foreign", "corrupt-ledger", "corrupt-shared"} {
		t.Run(scenario, func(t *testing.T) {
			pool := t.TempDir()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg := newTestAgentConfigWithSlots(t, "sample", pool)
			cfg.Plugins.Docker.External.Agent.TemplatePath = "template.yml"
			cfg.Plugins.Docker.External.Agent.Services = []string{"app"}
			sm := buildSlotManager(cfg)
			if err := sm.rememberCheckout(root, 0, 1); err != nil {
				t.Fatal(err)
			}
			c := runtimeContainer{ID: strings.Repeat("a", 64)}
			c.Config.Labels = map[string]string{"com.docker.compose.project": "sample-agent-1", "com.docker.compose.service": "app", "com.docker.compose.project.working_dir": pool}
			c.State.Status = "running"
			c.State.Running = true
			c.Mounts = []runtimeMount{{Type: "bind", Source: root, Destination: "/app"}}
			containers := []runtimeContainer{c}
			ids := c.ID + "\n"
			switch scenario {
			case "stopped":
				containers[0].State.Status = "exited"
				containers[0].State.Running = false
			case "missing":
				containers = nil
				ids = ""
			case "ambiguous":
				containers = append(containers, c)
				containers[1].ID = strings.Repeat("b", 64)
				ids += containers[1].ID + "\n"
			case "unknown":
				containers[0].State.Paused = true
			case "foreign":
				containers[0].Config.Labels["com.docker.compose.project"] = "other-agent-1"
			case "corrupt-ledger":
				testhelper.WriteFile(t, sm.slotsFile, "{")
			case "corrupt-shared":
				testhelper.WriteFile(t, filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "claims.json"), "{")
			}
			data, err := json.Marshal(containers)
			if err != nil {
				t.Fatal(err)
			}
			fake := t.TempDir()
			calls := filepath.Join(fake, "calls")
			testhelper.WriteFile(t, filepath.Join(fake, "containers"), string(data))
			testhelper.WriteFile(t, filepath.Join(fake, "ids"), ids)
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), `#!/bin/sh
case "$1" in
 context) echo unix:///test/docker.sock;;
 ps)
  case "$*" in *--format*) printf 'sample-agent-1|%s|running\n' "$OPS_POOL";; *) cat "$OPS_IDS";; esac;;
 inspect) cat "$OPS_CONTAINERS";;
 logs|restart|exec) printf '%s\n' "$@" >> "$OPS_CALLS";;
 *) exit 1;;
esac
`)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"PATH": fake + string(os.PathListSeparator) + os.Getenv("PATH"), "OPS_POOL": pool, "OPS_IDS": filepath.Join(fake, "ids"), "OPS_CONTAINERS": filepath.Join(fake, "containers"), "OPS_CALLS": calls, "DOCKER_HOST": "unix:///test/docker.sock", "DOCKER_CONTEXT": "", "AGENT_SLOT": "99", "COMPOSE_PROJECT_NAME": "unrelated"} {
				t.Setenv(k, v)
			}
			p := New()
			p.cfg = cfg
			p.strategy = newExternalStrategy(cfg)
			operations := []struct {
				name    string
				call    func() error
				allowed bool
			}{
				{"logs", func() error { return p.LogsCheckout(context.Background(), root, "app", false) }, scenario == "running" || scenario == "stopped"},
				{"restart", func() error { return p.RestartCheckout(context.Background(), root, []string{"app"}) }, scenario == "running"},
				{"exec", func() error { return p.execCheckout(context.Background(), root, "app", "printf literal", nil) }, scenario == "running"},
			}
			for _, op := range operations {
				_ = os.Remove(calls)
				err := op.call()
				if (err == nil) != op.allowed {
					t.Fatalf("%s: %v", op.name, err)
				}
				data, readErr := os.ReadFile(calls)
				if !op.allowed && !os.IsNotExist(readErr) {
					t.Fatalf("refused %s invoked Docker mutation: %s", op.name, data)
				}
				if op.allowed && (readErr != nil || !strings.Contains(string(data), fmt.Sprintf("\n%s\n", c.ID))) {
					t.Fatalf("%s did not use immutable ID: %s %v", op.name, data, readErr)
				}
			}
			if scenario != "running" && scenario != "stopped" && scenario != "missing" {
				removed := false
				err := RemoveCheckout(context.Background(), cfg, root, func(func(*exec.Cmd) error) error { removed = true; return nil })
				if err == nil || removed {
					t.Fatalf("unsafe removal: %v removed=%v", err, removed)
				}
			}

		})
	}
}
