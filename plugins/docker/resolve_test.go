package docker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveContainers(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	base := runtimeContainer{ID: "container-one"}
	base.Config.Labels = map[string]string{"com.docker.compose.project": "sample", "com.docker.compose.service": "app"}
	base.State.Status = "running"
	base.State.Running = true
	base.Mounts = []runtimeMount{{Type: "bind", Source: root, Destination: "/app"}}
	for _, scenario := range []string{"running", "stopped", "missing", "wrong-source", "wrong-target", "volume", "wrong-service", "no-project", "multiple", "paused", "unreadable-source"} {
		t.Run(scenario, func(t *testing.T) {
			c := base
			c.Mounts = append([]runtimeMount(nil), base.Mounts...)
			c.Config.Labels = map[string]string{"com.docker.compose.project": "sample", "com.docker.compose.service": "app"}
			containers := []runtimeContainer{c}
			want := "missing"
			switch scenario {
			case "running":
				want = "running"
			case "stopped":
				containers[0].State.Status = "exited"
				containers[0].State.Running = false
				want = "stopped"
			case "missing":
				containers = nil
			case "wrong-source":
				containers[0].Mounts[0].Source = other
			case "wrong-target":
				containers[0].Mounts[0].Destination = "/other"
			case "volume":
				containers[0].Mounts[0].Type = "volume"
			case "wrong-service":
				containers[0].Config.Labels["com.docker.compose.service"] = "worker"
			case "no-project":
				delete(containers[0].Config.Labels, "com.docker.compose.project")
			case "multiple":
				containers = append(containers, c)
				containers[1].ID = "container-two"
				want = "ambiguous"
			case "paused":
				containers[0].State.Paused = true
				want = "unknown"
			case "unreadable-source":
				containers[0].Mounts[0].Source = filepath.Join(root, "absent")
				want = "unknown"
			}
			got := resolveContainers(root, "app", "/app", containers)
			if got.State != want {
				t.Fatalf("state = %s, want %s", got.State, want)
			}
			if (want == "running" || want == "stopped") != (got.Runtime != nil) {
				t.Fatalf("unexpected runtime: %+v", got)
			}
		})
	}
}

func TestResolveMountSourceSymlink(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	c := runtimeContainer{ID: "one"}
	c.Config.Labels = map[string]string{"com.docker.compose.service": "app", "com.docker.compose.project": "sample"}
	c.State.Status = "running"
	c.State.Running = true
	c.Mounts = []runtimeMount{{Type: "bind", Source: alias, Destination: "/app"}}
	result := resolveContainers(canonical, "app", "/app", []runtimeContainer{c})
	if result.State != "running" || result.Runtime.MountSource != canonical {
		t.Fatalf("symlink source: %+v", result)
	}
}
