package capabilities

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// This test-only consumer models the documented full-workflow gate. It does not
// inspect a project, execute a command, attest a binary, or replace an adapter.
func acceptRuntimePreflight(data []byte) error {
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("trailing JSON input")
	}
	get := func(path string) (any, bool) {
		var node any = document
		for _, key := range strings.Split(path, ".") {
			object, ok := node.(map[string]any)
			if !ok {
				return nil, false
			}
			node, ok = object[key]
			if !ok {
				return nil, false
			}
		}
		return node, true
	}
	for path, want := range map[string]any{
		"schema_version":                 json.Number("1"),
		"capabilities.resolve.read_only": true, "capabilities.resolve.identity": "container_id", "capabilities.resolve.platform_supported": true,
		"capabilities.lifecycle.contract_version": json.Number("1"), "capabilities.lifecycle.coordination": "local_user_home", "capabilities.lifecycle.registry_upgrade": "explicit_reconcile_apply", "capabilities.lifecycle.platform_supported": true,
		"capabilities.verified_entrypoints.contract_version": json.Number("1"), "capabilities.verified_entrypoints.platform_supported": true,
		"capabilities.reconcile.diagnosis_read_only": true, "capabilities.reconcile.apply": "selected_metadata_only", "capabilities.reconcile.platform_supported": true,
	} {
		got, exists := get(path)
		// Compare only after matching scalar types: arrays/objects are not comparable.
		switch want := want.(type) {
		case bool:
			v, ok := got.(bool)
			if !exists || !ok || v != want {
				return fmt.Errorf("unsupported %s", path)
			}
		case string:
			v, ok := got.(string)
			if !exists || !ok || v != want {
				return fmt.Errorf("unsupported %s", path)
			}
		case json.Number:
			v, ok := got.(json.Number)
			if !exists || !ok || v != want {
				return fmt.Errorf("unsupported %s", path)
			}
		}
	}
	for path, required := range map[string]int{"capabilities.resolve.schema_versions": 1, "capabilities.reconcile.schema_versions": 2, "capabilities.lifecycle.registry_read_versions": 2, "capabilities.lifecycle.registry_write_versions": 2} {
		got, _ := get(path)
		versions, ok := got.([]any)
		if !ok {
			return fmt.Errorf("invalid %s", path)
		}
		found := false
		for _, item := range versions {
			number, ok := item.(json.Number)
			if !ok {
				return fmt.Errorf("invalid %s", path)
			}
			value, err := strconv.Atoi(string(number))
			if err != nil || value < 1 {
				return fmt.Errorf("invalid %s", path)
			}
			found = found || value == required
		}
		if !found {
			return fmt.Errorf("unsupported %s", path)
		}
	}
	for _, path := range []string{"build.version", "build.os", "build.arch"} {
		got, _ := get(path)
		s, ok := got.(string)
		if !ok || s == "" {
			return fmt.Errorf("invalid %s", path)
		}
	}
	for _, path := range []string{"build.revision", "build.modified"} {
		got, exists := get(path)
		if !exists {
			return fmt.Errorf("missing %s", path)
		}
		if got == nil {
			continue
		}
		if path == "build.modified" {
			if _, ok := got.(bool); !ok {
				return fmt.Errorf("invalid %s", path)
			}
		} else {
			revision, ok := got.(string)
			if !ok || (len(revision) != 40 && len(revision) != 64) {
				return fmt.Errorf("invalid %s", path)
			}
			if _, err := hex.DecodeString(revision); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestPreflightFixturesFailBeforeMutation(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "capabilities", "preflight.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string          `json:"name"`
		Accepted bool            `json:"accepted"`
		Response json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tt := range cases {
		t.Run(tt.Name, func(t *testing.T) {
			mutations := 0
			if acceptRuntimePreflight(tt.Response) == nil {
				mutations++
			}
			if (mutations == 1) != tt.Accepted {
				t.Fatalf("preflight accepted=%v, want %v", mutations == 1, tt.Accepted)
			}
		})
	}
	for _, malformed := range []string{"", `{"schema_version":`, "null", "[]"} {
		if acceptRuntimePreflight([]byte(malformed)) == nil {
			t.Fatal("malformed response accepted")
		}
	}
}

func TestCurrentDeclarationMatchesConsumerContract(t *testing.T) {
	current := Current()
	if current.Build.OS != runtime.GOOS || current.Build.Arch != runtime.GOARCH {
		t.Fatal("compile target mismatch")
	}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	accepted := acceptRuntimePreflight(data) == nil
	if accepted != (runtime.GOOS == "darwin" || runtime.GOOS == "linux") {
		t.Fatal("current declaration does not match supported preflight contract")
	}
}
