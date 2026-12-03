package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lost-in-the/grove/internal/cmdexec"
)

// RuntimeResolution is a read-only snapshot, not a lease or readiness check.
type RuntimeResolution struct {
	SchemaVersion int `json:"schema_version"`
	Checkout      struct {
		Path string `json:"path"`
	} `json:"checkout"`
	State   string           `json:"state"`
	Runtime *ResolvedRuntime `json:"runtime"`
}

// ResolvedRuntime identifies one container whose bind mount matches the checkout.
type ResolvedRuntime struct {
	ContainerID    string `json:"container_id"`
	ComposeProject string `json:"compose_project"`
	Service        string `json:"service"`
	MountSource    string `json:"mount_source"`
	ContainerPath  string `json:"container_path"`
}

type runtimeMount struct{ Type, Source, Destination string }
type runtimeContainer struct {
	ID     string `json:"Id"`
	Config struct{ Labels map[string]string }
	State  struct {
		Status                            string
		Running, Paused, Restarting, Dead bool
	}
	Mounts []runtimeMount
}

// ResolveRuntime inspects all containers with the requested Compose service label.
// Project names, slot records, and shell exports cannot establish checkout identity.
func ResolveRuntime(ctx context.Context, checkout, service, target string) (RuntimeResolution, error) {
	containers, err := inspectRuntimeContainers(ctx, "label=com.docker.compose.service="+service)
	if err != nil {
		return RuntimeResolution{}, err
	}
	return resolveContainers(checkout, service, target, containers), nil
}

func inspectRuntimeContainers(ctx context.Context, filter string) ([]runtimeContainer, error) {
	return inspectRuntimeContainersWith(ctx, filter, nil)
}

func inspectRuntimeContainersWith(ctx context.Context, filter string, decode func([]byte, []string) ([]runtimeContainer, error)) ([]runtimeContainer, error) {
	// A remote daemon may report identical path strings for a different host.
	// Refuse that unverified identity rather than returning a false match.
	endpoint := os.Getenv("DOCKER_HOST")
	if endpoint == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		out, err := cmdexec.Output(ctx, "docker", []string{"context", "inspect", "--format", "{{.Endpoints.docker.Host}}"}, "", cmdexec.Docker)
		if err != nil {
			return nil, fmt.Errorf("resolve Docker endpoint: %w", err)
		}
		endpoint = strings.TrimSpace(string(out))
	}
	if !strings.HasPrefix(endpoint, "unix://") && !strings.HasPrefix(endpoint, "npipe://") {
		return nil, fmt.Errorf("runtime resolution requires a local Docker socket")
	}
	out, err := cmdexec.Output(ctx, "docker", []string{"ps", "-a", "-q", "--no-trunc", "--filter", filter}, "", cmdexec.Docker)
	if err != nil {
		return nil, fmt.Errorf("query Docker containers: %w", err)
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil, nil
	}
	// Batch to bound argument size. If any inspection races with removal, fail closed.
	var containers []runtimeContainer
	for start := 0; start < len(ids); start += 100 {
		end := min(start+100, len(ids))
		args := append([]string{"inspect", "--type", "container"}, ids[start:end]...)
		out, err = cmdexec.Output(ctx, "docker", args, "", cmdexec.Docker)
		if err != nil {
			return nil, fmt.Errorf("inspect Docker containers: %w", err)
		}
		var batch []runtimeContainer
		if decode != nil {
			batch, err = decode(out, ids[start:end])
		} else {
			err = json.Unmarshal(out, &batch)
		}
		if err != nil {
			return nil, fmt.Errorf("decode Docker containers: %w", err)
		}
		if len(batch) != end-start {
			return nil, fmt.Errorf("incomplete Docker inspection")
		}
		containers = append(containers, batch...)
	}
	return containers, nil
}

func resolveContainers(checkout, service, target string, containers []runtimeContainer) RuntimeResolution {
	result := RuntimeResolution{SchemaVersion: 1, State: "missing"}
	result.Checkout.Path = checkout
	var matches []runtimeContainer
	var sources []string
	uncertain := false
	for _, c := range containers {
		if c.Config.Labels["com.docker.compose.service"] != service || c.Config.Labels["com.docker.compose.project"] == "" {
			continue
		}
		for _, mount := range c.Mounts {
			if mount.Type != "bind" || mount.Destination != target {
				continue
			}
			source, err := filepath.EvalSymlinks(mount.Source)
			if err != nil {
				uncertain = true
				continue
			}
			if source != checkout {
				continue
			}
			matches = append(matches, c)
			sources = append(sources, source)
		}
	}
	if len(matches) > 1 {
		result.State = "ambiguous"
		return result
	}
	if uncertain {
		result.State = "unknown"
		return result
	}
	if len(matches) == 0 {
		return result
	}
	c := matches[0]
	switch {
	case c.ID == "" || c.State.Paused || c.State.Restarting || c.State.Dead:
		result.State = "unknown"
	case c.State.Running && c.State.Status == "running":
		result.State = "running"
	case !c.State.Running && (c.State.Status == "exited" || c.State.Status == "created"):
		result.State = "stopped"
	default:
		result.State = "unknown"
	}
	if result.State == "running" || result.State == "stopped" {
		result.Runtime = &ResolvedRuntime{ContainerID: c.ID, ComposeProject: c.Config.Labels["com.docker.compose.project"], Service: service, MountSource: sources[0], ContainerPath: target}
	}
	return result
}
