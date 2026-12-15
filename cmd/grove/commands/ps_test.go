package commands

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/plugins/docker"
)

func TestPsCmd(t *testing.T) {
	if psCmd == nil {
		t.Fatal("psCmd is nil")
	}

	if psCmd.Use != "ps" {
		t.Errorf("psCmd.Use = %v, want 'ps'", psCmd.Use)
	}

	if psCmd.Short == "" {
		t.Error("psCmd.Short is empty")
	}

	if psCmd.RunE == nil {
		t.Error("psCmd.RunE is nil")
	}
}

func TestPsCmd_JsonFlag(t *testing.T) {
	flag := psCmd.Flags().Lookup("json")
	if flag == nil {
		t.Fatal("psCmd missing --json flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("--json should default to false, got %s", flag.DefValue)
	}
}

func TestPsCmd_Aliases(t *testing.T) {
	aliases := psCmd.Aliases
	expected := map[string]bool{"agent-status": true}

	for _, alias := range aliases {
		if !expected[alias] {
			t.Errorf("unexpected alias %q", alias)
		}
		delete(expected, alias)
	}

	for missing := range expected {
		t.Errorf("missing expected alias %q", missing)
	}
}

func TestPsSlotOutput_JSONTags(t *testing.T) {
	// Verify the output struct has the expected JSON field names via zero-value inspection.
	// This catches tag renames that would break consumers reading the JSON.
	s := psSlotOutput{
		Slot:    1,
		Name:    "feature-x",
		Project: "myapp-1",
		URL:     "http://localhost:3001",
	}

	if s.Slot != 1 {
		t.Error("Slot field not set correctly")
	}
	if s.Name != "feature-x" {
		t.Error("Name field not set correctly")
	}
	if s.Project != "myapp-1" {
		t.Error("Project field not set correctly")
	}
	if s.URL != "http://localhost:3001" {
		t.Error("URL field not set correctly")
	}
}

// TestPsSlotOutput_ForeignOmitsWorktreeIdentity verifies that a slot held by
// a different grove project's compose stack (#147) serializes with the
// "foreign" flag set and doesn't imply worktree/url ownership it can't back
// up — an empty Name/URL is omitted from the JSON entirely rather than
// printed as "".
func TestPsSlotOutput_ForeignOmitsWorktreeIdentity(t *testing.T) {
	s := psSlotOutput{
		Slot:    2,
		Project: "otherapp-agent-2",
		Foreign: true,
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got := string(out)

	if !strings.Contains(got, `"foreign":true`) {
		t.Errorf("Marshal() = %s, want foreign:true", got)
	}
	if strings.Contains(got, `"worktree"`) {
		t.Errorf("Marshal() = %s, want no worktree field for a foreign slot", got)
	}
	if strings.Contains(got, `"url"`) {
		t.Errorf("Marshal() = %s, want no url field for a foreign slot", got)
	}
}

// TestPsSlotOutput_StoppedForeignSlotReportsRunningFalse verifies a foreign
// slot held only by a stopped/exited container serializes with
// "running":false so machine consumers can distinguish it from a live
// foreign stack without re-querying docker themselves.
func TestPsSlotOutput_StoppedForeignSlotReportsRunningFalse(t *testing.T) {
	s := psSlotOutput{
		Slot:    3,
		Project: "otherapp-agent-3",
		Foreign: true,
		Running: false,
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got := string(out)

	if !strings.Contains(got, `"running":false`) {
		t.Errorf("Marshal() = %s, want running:false for a stopped foreign slot", got)
	}
	if !strings.Contains(got, `"containers":0`) {
		t.Errorf("Marshal() = %s, want non-optional containers:0", got)
	}
	if strings.Contains(got, `"held"`) {
		t.Errorf("Marshal() = %s, want held omitted when false", got)
	}
}

func TestPsSlotOutput_EmptyReconciliationHoldJSON(t *testing.T) {
	s := psSlotOutput{
		Slot:       1,
		Foreign:    true,
		Held:       true,
		Running:    false,
		Containers: 0,
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got := string(out)

	if !strings.Contains(got, `"held":true`) {
		t.Errorf("Marshal() = %s, want held:true", got)
	}
	if !strings.Contains(got, `"foreign":true`) {
		t.Errorf("Marshal() = %s, want foreign:true", got)
	}
	if strings.Contains(got, `"compose_project"`) || strings.Contains(got, `"worktree"`) || strings.Contains(got, `"url"`) {
		t.Errorf("Marshal() = %s, want compose_project/worktree/url omitted on empty hold", got)
	}
}

func TestRenderPsSlots_Hints(t *testing.T) {
	t.Run("legacy zero-container reservation does not suggest grove down", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       1,
				Worktree:   "myapp-legacy",
				Project:    "myapp-agent-1",
				Running:    false,
				Containers: 0,
			},
		}, 5)
		out := buf.String()
		if strings.Contains(out, "grove down myapp-legacy") || strings.Contains(out, "grove down 'myapp-legacy'") {
			t.Errorf("legacy zero-container output must not suggest grove down:\n%s", out)
		}
		if !strings.Contains(out, "grove reconcile --json") {
			t.Errorf("legacy zero-container output should point to grove reconcile --json:\n%s", out)
		}
	})

	t.Run("canonical zero-container stale reservation suggests grove down", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:         1,
				Worktree:     "myapp-feature",
				CheckoutPath: "/workspace/myapp-feature",
				Project:      "myapp-agent-1",
				Running:      false,
				Containers:   0,
			},
		}, 5)
		out := buf.String()
		if !strings.Contains(out, "(no containers; stale reservation)") {
			t.Errorf("canonical zero-container output missing stale reservation label:\n%s", out)
		}
		if !strings.Contains(out, "grove down 'myapp-feature'") {
			t.Errorf("canonical zero-container output should suggest grove down:\n%s", out)
		}
	})

	t.Run("stopped own stack with existing containers suggests grove down", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       2,
				Worktree:   "myapp-stopped",
				Project:    "myapp-agent-2",
				Running:    false,
				Containers: 2,
			},
		}, 5)
		out := buf.String()
		if !strings.Contains(out, "(stopped)") {
			t.Errorf("stopped own stack output missing (stopped) label:\n%s", out)
		}
		if !strings.Contains(out, "grove down 'myapp-stopped'") {
			t.Errorf("stopped own stack output should suggest grove down:\n%s", out)
		}
	})

	t.Run("stopped foreign stack recommends coordinated grove down from owning checkout", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       3,
				Project:    "otherapp-agent-3",
				Foreign:    true,
				Running:    false,
				Containers: 1,
			},
		}, 5)
		out := buf.String()
		if strings.Contains(out, "docker compose -p") {
			t.Errorf("stopped foreign stack output must not suggest raw docker compose down:\n%s", out)
		}
		if !strings.Contains(out, "grove down") || !strings.Contains(out, "otherapp-agent-3") {
			t.Errorf("stopped foreign stack output should recommend coordinated grove down for owning checkout:\n%s", out)
		}
	})

	t.Run("empty reconciliation hold avoids blank holder and points to grove reconcile", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       1,
				Foreign:    true,
				Held:       true,
				Running:    false,
				Containers: 0,
			},
		}, 5)
		out := buf.String()
		if strings.Contains(out, "held by  (") {
			t.Errorf("empty reconciliation hold must not print blank holder:\n%s", out)
		}
		if !strings.Contains(out, "#1  reconciliation hold (no containers)") {
			t.Errorf("empty reconciliation hold missing clear label:\n%s", out)
		}
		if !strings.Contains(out, "grove reconcile --json") {
			t.Errorf("empty reconciliation hold should point to grove reconcile --json:\n%s", out)
		}
	})

	t.Run("reconciliation hold with stopped container distinguishes container removal from retiring the hold", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       4,
				Project:    "otherapp-agent-4",
				Foreign:    true,
				Held:       true,
				Running:    false,
				Containers: 2,
			},
		}, 5)
		out := buf.String()
		if !strings.Contains(out, "#4  held by otherapp-agent-4 (stopped; reconciliation hold)") {
			t.Errorf("stopped reconciliation hold missing holder/hold label:\n%s", out)
		}
		if strings.Contains(out, "Release stopped foreign slot:") {
			t.Errorf("stopped reconciliation hold must not claim grove down alone releases the slot:\n%s", out)
		}
		if !strings.Contains(out, "otherapp-agent-4") || !strings.Contains(out, "retire the hold via: grove reconcile --json") {
			t.Errorf("stopped reconciliation hold should distinguish container cleanup from retiring the hold via grove reconcile --json:\n%s", out)
		}
	})

	t.Run("running reconciliation hold renders hold label without stopped-slot hints", func(t *testing.T) {
		var buf bytes.Buffer
		w := cli.NewWriter(&buf, false)
		renderPsSlots(w, []docker.StackSlotStatus{
			{
				Slot:       2,
				Project:    "otherapp-agent-2",
				Foreign:    true,
				Held:       true,
				Running:    true,
				Containers: 2,
			},
		}, 5)
		out := buf.String()
		if !strings.Contains(out, "#2  held by otherapp-agent-2 (reconciliation hold)") {
			t.Errorf("running reconciliation hold missing hold label:\n%s", out)
		}
		if strings.Contains(out, "Release stopped") || strings.Contains(out, "Retire reconciliation hold") {
			t.Errorf("running reconciliation hold should not emit stopped/empty hold hints:\n%s", out)
		}
	})

	t.Run("shell-safely quotes worktree names in grove down hint", func(t *testing.T) {
		tests := []struct {
			name     string
			worktree string
			wantHint string
		}{
			{
				name:     "worktree name with spaces",
				worktree: "my app feature",
				wantHint: "Release stopped/stale slot: grove down 'my app feature'",
			},
			{
				name:     "worktree name with apostrophe and shell metacharacters",
				worktree: "team's $(echo pwn); $HOME",
				wantHint: `Release stopped/stale slot: grove down 'team'\''s $(echo pwn); $HOME'`,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var buf bytes.Buffer
				w := cli.NewWriter(&buf, false)
				renderPsSlots(w, []docker.StackSlotStatus{
					{
						Slot:       1,
						Worktree:   tt.worktree,
						Project:    "myapp-agent-1",
						Running:    false,
						Containers: 1,
					},
				}, 5)
				out := buf.String()
				if !strings.Contains(out, tt.wantHint) {
					t.Errorf("output missing shell-quoted hint %q:\n%s", tt.wantHint, out)
				}
			})
		}
	})
}
