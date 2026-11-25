// Package capabilities declares compiled runtime contracts without inspecting the
// host, project, configuration, registry, or daemon. It is not a readiness check.
package capabilities

import (
	"encoding/hex"
	"runtime"
	"runtime/debug"

	"github.com/lost-in-the/grove/internal/version"
)

// Declaration is the additive version 1 preflight response.
type Declaration struct {
	SchemaVersion int       `json:"schema_version"`
	Build         Build     `json:"build"`
	Capabilities  Contracts `json:"capabilities"`
}

// Build describes embedded provenance. Missing provenance is explicitly null.
type Build struct {
	Version  string  `json:"version"`
	Revision *string `json:"revision"`
	Modified *bool   `json:"modified"`
	OS       string  `json:"os"`
	Arch     string  `json:"arch"`
}

// Contracts identifies implemented APIs, not the readiness of the caller's system.
type Contracts struct {
	CheckoutIdentity    CheckoutIdentity `json:"checkout_identity"`
	NamedRouting        NamedRouting     `json:"named_routing"`
	Resolve             Resolve          `json:"resolve"`
	Lifecycle           Lifecycle        `json:"lifecycle"`
	VerifiedEntrypoints Entrypoints      `json:"verified_entrypoints"`
	Reconcile           Reconcile        `json:"reconcile"`
}

// CheckoutIdentity declares read-only configured checkout naming.
type CheckoutIdentity struct {
	SchemaVersions    []int  `json:"schema_versions"`
	ReadOnly          bool   `json:"read_only"`
	Normalization     string `json:"normalization"`
	PlatformSupported bool   `json:"platform_supported"`
}

// NamedRouting declares explicit registry activation and cooperative DNS claims.
type NamedRouting struct {
	ContractVersion     int    `json:"contract_version"`
	RegistryVersion     int    `json:"registry_version"`
	Activation          string `json:"activation"`
	CollisionScope      string `json:"collision_scope"`
	OlderClientsGuarded bool   `json:"older_clients_guarded"`
	PlatformSupported   bool   `json:"platform_supported"`
}

// Resolve declares the read-only runtime identity contract.
type Resolve struct {
	SchemaVersions    []int  `json:"schema_versions"`
	ReadOnly          bool   `json:"read_only"`
	Identity          string `json:"identity"`
	PlatformSupported bool   `json:"platform_supported"`
}

// Lifecycle declares coordination and understood registry formats. Listing a
// write version never authorizes a migration or asserts another client's safety.
type Lifecycle struct {
	ContractVersion       int    `json:"contract_version"`
	Coordination          string `json:"coordination"`
	RegistryReadVersions  []int  `json:"registry_read_versions"`
	RegistryWriteVersions []int  `json:"registry_write_versions"`
	RegistryUpgrade       string `json:"registry_upgrade"`
	PlatformSupported     bool   `json:"platform_supported"`
}

// Entrypoints refers to the documented included and refused native operations.
type Entrypoints struct {
	ContractVersion   int  `json:"contract_version"`
	PlatformSupported bool `json:"platform_supported"`
}

// Reconcile declares diagnosis and explicitly selected metadata application.
type Reconcile struct {
	SchemaVersions    []int  `json:"schema_versions"`
	DiagnosisReadOnly bool   `json:"diagnosis_read_only"`
	Apply             string `json:"apply"`
	PlatformSupported bool   `json:"platform_supported"`
}

// Current returns only compile-target constants and embedded Go build metadata.
func Current() Declaration {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		info = nil
	}
	return declare(version.Version, runtime.GOOS, runtime.GOARCH, info)
}

func declare(label, goos, goarch string, info *debug.BuildInfo) Declaration {
	supported := goos == "darwin" || goos == "linux"
	build := Build{Version: label, OS: goos, Arch: goarch}
	if info != nil {
		// Duplicate or malformed metadata is unavailable, never a clean-build guess.
		setting := func(key string) (string, bool) {
			value := ""
			count := 0
			for _, s := range info.Settings {
				if s.Key == key {
					value = s.Value
					count++
				}
			}
			return value, count == 1
		}
		vcs, vcsOK := setting("vcs")
		revision, ok := setting("vcs.revision")
		if vcsOK && vcs == "git" && ok && (len(revision) == 40 || len(revision) == 64) {
			if _, err := hex.DecodeString(revision); err == nil {
				build.Revision = &revision
			}
		}
		if modified, ok := setting("vcs.modified"); ok {
			switch modified {
			case "true":
				value := true
				build.Modified = &value
			case "false":
				value := false
				build.Modified = &value
			}
		}
	}
	return Declaration{
		SchemaVersion: 1, Build: build,
		Capabilities: Contracts{
			CheckoutIdentity:    CheckoutIdentity{[]int{1}, true, "grove_short_name_dns_v1", supported},
			NamedRouting:        NamedRouting{1, 1, "configured_startup", "local_user_home_domain_named_clients", false, supported},
			Resolve:             Resolve{SchemaVersions: []int{1}, ReadOnly: true, Identity: "container_id", PlatformSupported: supported},
			Lifecycle:           Lifecycle{ContractVersion: 1, Coordination: "local_user_home", RegistryReadVersions: []int{1, 2}, RegistryWriteVersions: []int{1, 2}, RegistryUpgrade: "explicit_reconcile_apply", PlatformSupported: supported},
			VerifiedEntrypoints: Entrypoints{ContractVersion: 1, PlatformSupported: supported},
			Reconcile:           Reconcile{SchemaVersions: []int{2}, DiagnosisReadOnly: true, Apply: "selected_metadata_only", PlatformSupported: supported},
		},
	}
}
