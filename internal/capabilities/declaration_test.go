package capabilities

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"
)

func TestBuildProvenance(t *testing.T) {
	revision := strings.Repeat("a", 40)
	for _, tt := range []struct {
		name     string
		settings []debug.BuildSetting
		revision *string
		modified *bool
	}{
		{name: "unavailable"},
		{name: "unknown", settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "unknown"}, {Key: "vcs.modified", Value: "unknown"}}},
		{name: "clean", settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: "false"}}, revision: &revision, modified: new(false)},
		{name: "dirty", settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: "true"}}, revision: &revision, modified: new(true)},
		{name: "invalid-revision", settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: "not-an-object-id"}, {Key: "vcs.modified", Value: "false"}}, modified: new(false)},
		{name: "duplicate", settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: revision}, {Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: "false"}, {Key: "vcs.modified", Value: "true"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var info *debug.BuildInfo
			if tt.settings != nil {
				info = &debug.BuildInfo{Settings: tt.settings}
			}
			got := declare("release-label-is-not-provenance", "darwin", "arm64", info)
			sameString := got.Build.Revision == nil && tt.revision == nil || got.Build.Revision != nil && tt.revision != nil && *got.Build.Revision == *tt.revision
			sameBool := got.Build.Modified == nil && tt.modified == nil || got.Build.Modified != nil && tt.modified != nil && *got.Build.Modified == *tt.modified
			if !sameString || !sameBool {
				t.Fatalf("unexpected provenance: %+v", got.Build)
			}
			b, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if tt.revision == nil && !strings.Contains(string(b), `"revision":null`) {
				t.Fatal("missing explicit null revision")
			}
			if tt.modified == nil && !strings.Contains(string(b), `"modified":null`) {
				t.Fatal("missing explicit null modified")
			}
		})
	}
}

func TestCompileTargetContract(t *testing.T) {
	for _, tt := range []struct {
		os        string
		supported bool
	}{{"darwin", true}, {"linux", true}, {"windows", false}, {"freebsd", false}, {"unknown", false}} {
		t.Run(tt.os, func(t *testing.T) {
			d := declare("dev", tt.os, "arm64", nil)
			if d.SchemaVersion != 1 || d.Build.OS != tt.os || d.Build.Arch != "arm64" {
				t.Fatal(d)
			}
			c := d.Capabilities
			if c.Resolve.PlatformSupported != tt.supported || c.Lifecycle.PlatformSupported != tt.supported || c.VerifiedEntrypoints.PlatformSupported != tt.supported || c.Reconcile.PlatformSupported != tt.supported {
				t.Fatal("host substituted for compile target")
			}
			if c.Resolve.Identity != "container_id" || !c.Resolve.ReadOnly || c.Lifecycle.Coordination != "local_user_home" || c.Lifecycle.RegistryUpgrade != "explicit_reconcile_apply" || c.Lifecycle.ContractVersion != 1 || c.VerifiedEntrypoints.ContractVersion != 1 || !c.Reconcile.DiagnosisReadOnly || c.Reconcile.Apply != "selected_metadata_only" {
				t.Fatal("contract changed")
			}
			for _, versions := range [][]int{c.Resolve.SchemaVersions} {
				if len(versions) != 1 || versions[0] != 1 {
					t.Fatal(versions)
				}
			}
			if len(c.Reconcile.SchemaVersions) != 1 || c.Reconcile.SchemaVersions[0] != 2 {
				t.Fatal("reconciliation model2 only")
			}
			for _, versions := range [][]int{c.Lifecycle.RegistryReadVersions, c.Lifecycle.RegistryWriteVersions} {
				if len(versions) != 2 || versions[0] != 1 || versions[1] != 2 {
					t.Fatal(versions)
				}
			}
		})
	}
}
