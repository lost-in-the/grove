package docker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckoutReservations(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	checkout := filepath.Join(root, "sample")
	slot, err := sm.allocateCheckout(checkout, nil)
	if err != nil || slot != 1 {
		t.Fatalf("allocate: %d %v", slot, err)
	}
	if err := sm.rememberCheckout(checkout, slot, 0); err != nil {
		t.Fatal(err)
	}
	active, err := sm.ListActive()
	if err != nil || len(active) != 0 {
		t.Fatalf("stopped intent occupies slot: %v %v", active, err)
	}
	records, err := sm.readCheckoutRecords()
	if err != nil || len(records) != 1 || records[0].CheckoutPath != checkout {
		t.Fatalf("lost intent: %v %v", records, err)
	}
	legacy, err := sm.readSlotsLocked()
	if err != nil || len(legacy) != 0 {
		t.Fatalf("stopped intent leaked into legacy ledger: %+v, %v", legacy, err)
	}
	other := filepath.Join(root, "other")
	if n, err := sm.allocateCheckout(other, nil); err != nil || n != 1 {
		t.Fatalf("slot not freed: %d %v", n, err)
	}
	if n, err := sm.allocateCheckout(checkout, nil); err != nil || n != 2 {
		t.Fatalf("restart: %d %v", n, err)
	}
	if err := sm.rememberCheckout(checkout, 1, 0); err == nil {
		t.Fatal("stale teardown changed reservation")
	}
}

func TestCheckoutReservationCollision(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	a := filepath.Join(root, "one", "same")
	b := filepath.Join(root, "two", "same")
	if _, err := sm.allocateCheckout(a, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.allocateCheckout(b, nil); err == nil {
		t.Fatal("basename collision accepted")
	}
	if _, err := sm.allocateCheckout(a, map[int]bool{1: true}); err == nil {
		t.Fatal("conflicting active slot silently replaced")
	}
}

func TestCheckoutRecordRejectsAmbiguity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sample")
	cases := [][]SlotInfo{
		{{Slot: 1, Worktree: "sample", CheckoutPath: root}, {Slot: 1, Worktree: "other"}},
		{{Slot: 1, Worktree: "sample"}, {Slot: 2, Worktree: "sample"}},
		{{Slot: 1, Worktree: "sample", CheckoutPath: filepath.Join(t.TempDir(), "sample")}},
		{{Slot: 0, Worktree: "sample"}},
	}
	for i, records := range cases {
		if _, _, err := checkoutRecord(records, root); err == nil {
			t.Fatalf("case %d accepted ambiguous records", i)
		}
	}
}

func TestCheckoutIntentCorruptionBlocksAllocation(t *testing.T) {
	root := t.TempDir()
	sm := NewSlotManager(filepath.Join(root, "slots.json"), 3)
	checkout := filepath.Join(root, "sample")
	if _, err := sm.allocateCheckout(checkout, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sm.slotsFile+".intents", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := sm.allocateCheckout(checkout, nil); err == nil {
		t.Fatal("corrupt intent ignored")
	}
	active, err := sm.ListActive()
	if err != nil || len(active) != 1 || active[0].Slot != 1 {
		t.Fatal("active reservation damaged")
	}
}

func TestCheckoutLifecycleUnassignedProjectBlocksFallback(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := newTestAgentConfigWithSlots(t, "sample", root)
	fake := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nif [ \"$1\" = ps ]; then\n if [ \"$3\" = --format ]; then echo 'sample-agent-1|" + root + "|running'; fi\n exit 0\nfi\nexit 1\n"
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("GROVE_AGENT_MODE", "")
	p := New()
	if err := p.Init(cfg); err != nil {
		t.Fatal(err)
	}
	if err := p.UpCheckout(context.Background(), root, true); err == nil {
		t.Fatal("unknown runtime fell back to shared up")
	}
	if err := p.DownCheckout(context.Background(), root); err == nil {
		t.Fatal("unknown runtime fell back to shared down")
	}
	if _, err := os.Stat(agentSlotsFile(cfg.Plugins.Docker.External)); !os.IsNotExist(err) {
		t.Fatal("unknown ownership created a reservation")
	}
}

func TestCheckoutFailedStartupKeepsReservation(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := newTestAgentConfigWithSlots(t, "sample", root)
	cfg.Plugins.Docker.External.Agent.Network = "missing-network"
	if err := os.MkdirAll(filepath.Join(root, "agent-stacks"), 0755); err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = context ]; then echo unix:///test/docker.sock; exit 0; fi\nif [ \"$1\" = ps ]; then exit 0; fi\nexit 1\n"
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///test/docker.sock")
	t.Setenv("DOCKER_CONTEXT", "")
	p := New()
	p.SetIsolated(true)
	if err := p.Init(cfg); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := p.UpCheckout(context.Background(), root, true); err == nil {
			t.Fatal("expected failed startup")
		}
		active, err := ListActiveSlots(cfg)
		if err != nil || len(active) != 1 || active[0].Slot != 1 || active[0].CheckoutPath != root {
			t.Fatalf("lost reservation: %+v, %v", active, err)
		}
	}
	if err := p.DownCheckout(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	active, err := ListActiveSlots(cfg)
	if err != nil || len(active) != 0 {
		t.Fatalf("cleanup: %+v %v", active, err)
	}
}
