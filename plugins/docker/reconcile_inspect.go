package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Reconciliation needs explicit inspection completeness, not the resolver's
// permissive projection. In particular --tmpfs is absent from Docker Mounts.
type reconcileTopologyMount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Channel     string `json:"channel"`
	Options     string `json:"options,omitempty"`
}
type reconcileTopology struct {
	Mounts            []reconcileTopologyMount `json:"mounts"`
	ConfigurationHash string                   `json:"configuration_hash"`
}

func inspectReconcileContainers(ctx context.Context) ([]runtimeContainer, map[string]reconcileTopology, error) {
	topologies := map[string]reconcileTopology{}
	cs, err := inspectRuntimeContainersWith(ctx, "label=com.docker.compose.project", func(data []byte, ids []string) ([]runtimeContainer, error) {
		containers, facts, e := decodeReconcileInspection(data, ids)
		for id, f := range facts {
			topologies[id] = f
		}
		return containers, e
	})
	return cs, topologies, err
}

func requiredInspect(object map[string]json.RawMessage, key string, target any, nullable bool) error {
	raw, ok := object[key]
	if !ok || (!nullable && bytes.Equal(bytes.TrimSpace(raw), []byte("null"))) {
		return fmt.Errorf("missing required Docker inspection %s", key)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("invalid Docker inspection %s: %w", key, err)
	}
	return nil
}
func cleanContainerPath(p string) bool {
	return path.IsAbs(p) && path.Clean(p) == p && !strings.ContainsAny(p, "\x00\n\r")
}

func decodeReconcileInspection(data []byte, ids []string) ([]runtimeContainer, map[string]reconcileTopology, error) {
	if err := uniqueJSONKeys(json.NewDecoder(bytes.NewReader(data))); err != nil {
		return nil, nil, err
	}
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, err
	}
	expected := map[string]bool{}
	for _, id := range ids {
		if expected[id] {
			return nil, nil, fmt.Errorf("duplicate queried container ID")
		}
		expected[id] = true
	}
	facts := map[string]reconcileTopology{}
	cs := []runtimeContainer{}
	for _, o := range raw {
		b, _ := json.Marshal(o)
		var c runtimeContainer
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, nil, err
		}
		if !expected[c.ID] {
			return nil, nil, fmt.Errorf("unexpected or duplicate inspected container ID")
		}
		delete(expected, c.ID)
		var state map[string]json.RawMessage
		if err := requiredInspect(o, "State", &state, false); err != nil {
			return nil, nil, err
		}
		var status string
		if err := requiredInspect(state, "Status", &status, false); err != nil {
			return nil, nil, err
		}
		for _, key := range []string{"Running", "Paused", "Restarting", "Dead"} {
			var v bool
			if err := requiredInspect(state, key, &v, false); err != nil {
				return nil, nil, err
			}
		}
		var mounts []map[string]json.RawMessage
		if err := requiredInspect(o, "Mounts", &mounts, false); err != nil {
			return nil, nil, err
		}
		var host, config map[string]json.RawMessage
		if err := requiredInspect(o, "HostConfig", &host, false); err != nil {
			return nil, nil, err
		}
		if err := requiredInspect(o, "Config", &config, false); err != nil {
			return nil, nil, err
		}
		var binds, from []string
		var tmpfs map[string]string
		var volumes map[string]json.RawMessage
		for key, v := range map[string]any{"Binds": &binds, "VolumesFrom": &from} {
			if err := requiredInspect(host, key, v, true); err != nil {
				return nil, nil, err
			}
		}
		if value, ok := host["Tmpfs"]; ok {
			if err := json.Unmarshal(value, &tmpfs); err != nil {
				return nil, nil, fmt.Errorf("invalid HostConfig.Tmpfs: %w", err)
			}
		}
		if err := requiredInspect(config, "Volumes", &volumes, true); err != nil {
			return nil, nil, err
		}
		// Docker omits unused HostConfig.Mounts and HostConfig.Tmpfs. The
		// HostConfig object and observed Mounts array themselves are required.
		var configured []struct {
			Type, Source, Target string
			TmpfsOptions         json.RawMessage
		}
		if value, ok := host["Mounts"]; ok {
			if err := json.Unmarshal(value, &configured); err != nil {
				return nil, nil, fmt.Errorf("invalid configured mounts: %w", err)
			}
		}
		topology := reconcileTopology{Mounts: []reconcileTopologyMount{}}
		destinations := map[string]string{}
		observed := map[string]runtimeMount{}
		for _, m := range mounts {
			var typ, source, dest string
			if err := requiredInspect(m, "Type", &typ, false); err != nil {
				return nil, nil, err
			}
			if err := requiredInspect(m, "Destination", &dest, false); err != nil {
				return nil, nil, err
			}
			if typ != "tmpfs" {
				if err := requiredInspect(m, "Source", &source, false); err != nil {
					return nil, nil, err
				}
			}
			if !cleanContainerPath(dest) || destinations[dest] != "" {
				return nil, nil, fmt.Errorf("malformed or duplicate mount destination")
			}
			if typ != "bind" && typ != "volume" && typ != "tmpfs" {
				return nil, nil, fmt.Errorf("unknown mount type %q", typ)
			}
			if typ == "bind" && (!filepath.IsAbs(source) || strings.ContainsAny(source, "\x00\n\r")) {
				return nil, nil, fmt.Errorf("malformed bind source")
			}
			destinations[dest] = typ
			observed[dest] = runtimeMount{typ, source, dest}
			topology.Mounts = append(topology.Mounts, reconcileTopologyMount{Type: typ, Source: source, Destination: dest, Channel: "Mounts"})
		}
		declared := map[string]bool{}
		for _, m := range configured {
			if !cleanContainerPath(m.Target) || declared[m.Target] {
				return nil, nil, fmt.Errorf("invalid configured mount destination")
			}
			declared[m.Target] = true
			if m.Type == "tmpfs" {
				if m.Source != "" {
					return nil, nil, fmt.Errorf("tmpfs has an unexpected source")
				}
				if err := validateReconcileTmpfsOptions(m.TmpfsOptions); err != nil {
					return nil, nil, err
				}
				if typ := destinations[m.Target]; typ != "" && typ != "tmpfs" {
					return nil, nil, fmt.Errorf("contradictory tmpfs destination")
				}
				destinations[m.Target] = "tmpfs"
				topology.Mounts = append(topology.Mounts, reconcileTopologyMount{Type: "tmpfs", Destination: m.Target, Channel: "HostConfig.Mounts", Options: string(m.TmpfsOptions)})
			} else {
				actual, ok := observed[m.Target]
				if !ok || actual.Type != m.Type || m.Type != "bind" && m.Type != "volume" {
					return nil, nil, fmt.Errorf("configured mount missing or contradictory in observed mounts")
				}
				if m.Type == "bind" && !sameReconcileSource(m.Source, actual.Source) {
					return nil, nil, fmt.Errorf("configured bind source differs from inspection")
				}
			}
		}
		for dest, options := range tmpfs {
			if !cleanContainerPath(dest) || declared[dest] || strings.ContainsAny(options, "\x00\n\r") {
				return nil, nil, fmt.Errorf("invalid or conflicting HostConfig.Tmpfs")
			}
			if typ := destinations[dest]; typ != "" && typ != "tmpfs" {
				return nil, nil, fmt.Errorf("contradictory HostConfig.Tmpfs destination")
			}
			destinations[dest] = "tmpfs"
			topology.Mounts = append(topology.Mounts, reconcileTopologyMount{Type: "tmpfs", Destination: dest, Channel: "HostConfig.Tmpfs", Options: options})
		}
		for _, bind := range binds {
			fields := strings.Split(bind, ":")
			if len(fields) < 2 || len(fields) > 3 {
				return nil, nil, fmt.Errorf("unrecognized configured bind syntax")
			}
			source, dest := fields[0], fields[1]
			actual, ok := observed[dest]
			if !ok || !cleanContainerPath(dest) || declared[dest] || source == "" {
				return nil, nil, fmt.Errorf("configured bind has no unique observed destination")
			}
			declared[dest] = true
			if filepath.IsAbs(source) {
				if actual.Type != "bind" || !sameReconcileSource(source, actual.Source) {
					return nil, nil, fmt.Errorf("configured bind source differs from inspection")
				}
			} else if actual.Type != "volume" {
				return nil, nil, fmt.Errorf("configured volume contradicts inspection")
			}
		}
		for dest, value := range volumes {
			var v map[string]any
			if !cleanContainerPath(dest) || destinations[dest] == "" || json.Unmarshal(value, &v) != nil || v == nil {
				return nil, nil, fmt.Errorf("image volume lacks inspected destination")
			}
		}
		for _, v := range from {
			if v == "" || strings.ContainsAny(v, "\x00\n\r") {
				return nil, nil, fmt.Errorf("invalid inherited mount declaration")
			}
		}

		// These inspected host channels can obscure a configured checkout even
		// though they are not represented by data Mounts. Default system entries
		// stay outside ordinary checkout targets; custom overlaps are explicit.
		for _, key := range []string{"MaskedPaths", "ReadonlyPaths"} {
			{
				var paths []string
				if err := requiredInspect(host, key, &paths, true); err != nil {
					return nil, nil, fmt.Errorf("invalid %s", key)
				}
				for _, dest := range paths {
					if !cleanContainerPath(dest) {
						return nil, nil, fmt.Errorf("invalid %s destination", key)
					}
					topology.Mounts = append(topology.Mounts, reconcileTopologyMount{Type: key, Destination: dest, Channel: "HostConfig." + key})
				}
			}
		}
		{
			var devices []struct{ PathOnHost, PathInContainer, CgroupPermissions string }
			if err := requiredInspect(host, "Devices", &devices, true); err != nil {
				return nil, nil, fmt.Errorf("invalid device destinations")
			}
			for _, d := range devices {
				if !filepath.IsAbs(d.PathOnHost) || !cleanContainerPath(d.PathInContainer) {
					return nil, nil, fmt.Errorf("invalid device destination")
				}
				topology.Mounts = append(topology.Mounts, reconcileTopologyMount{Type: "device", Source: d.PathOnHost, Destination: d.PathInContainer, Channel: "HostConfig.Devices", Options: d.CgroupPermissions})
			}
		}
		// Preserve declaration changes without publishing arbitrary driver options.
		topology.ConfigurationHash = reconcileHash(struct {
			Binds   []string
			From    []string
			Mounts  json.RawMessage
			Volumes map[string]json.RawMessage
		}{binds, from, host["Mounts"], volumes})
		sort.Slice(topology.Mounts, func(i, j int) bool {
			a, b := topology.Mounts[i], topology.Mounts[j]
			if a.Destination != b.Destination {
				return a.Destination < b.Destination
			}
			return a.Channel < b.Channel
		})
		facts[c.ID] = topology
		// Docker may enumerate effective mounts in a different order on each
		// inspect. Destination uniqueness above makes that order immaterial.
		sort.Slice(c.Mounts, func(i, j int) bool { return c.Mounts[i].Destination < c.Mounts[j].Destination })
		cs = append(cs, c)
	}
	if len(expected) != 0 {
		return nil, nil, fmt.Errorf("incomplete inspected container identities")
	}
	return cs, facts, nil
}
func sameReconcileSource(a, b string) bool {
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	x, e := canonicalFuturePath(a)
	y, f := canonicalFuturePath(b)
	return e == nil && f == nil && x == y
}

func validateReconcileTmpfsOptions(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var options map[string]json.RawMessage
	if err := json.Unmarshal(raw, &options); err != nil {
		return fmt.Errorf("invalid tmpfs options")
	}
	for key, value := range options {
		switch key {
		case "SizeBytes", "Mode":
			var n int64
			if json.Unmarshal(value, &n) != nil || n < 0 {
				return fmt.Errorf("invalid tmpfs %s", key)
			}
		case "Options":
			var opts [][]string
			if json.Unmarshal(value, &opts) != nil {
				return fmt.Errorf("invalid tmpfs options list")
			}
			for _, o := range opts {
				for _, v := range o {
					if strings.ContainsAny(v, "\x00\n\r") {
						return fmt.Errorf("invalid tmpfs option")
					}
				}
			}
		default:
			return fmt.Errorf("unsupported tmpfs option %s", key)
		}
	}
	return nil
}
