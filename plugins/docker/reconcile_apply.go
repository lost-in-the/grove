package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"github.com/lost-in-the/grove/internal/fsutil"
)

// ReconcileResult identifies the selected metadata transaction and its outcome.
type ReconcileResult struct {
	SchemaVersion int    `json:"schema_version"`
	State         string `json:"state"`
	TransactionID string `json:"transaction_id"`
}

func recognizedReconcileImages(images [3]reconcileImage, p *reconciliationPending) bool {
	for i := 0; i < 2; i++ {
		if reflect.DeepEqual(images[i], p.Before[i]) || reflect.DeepEqual(images[i], p.After[i]) {
			continue
		}
		if i == 0 && images[i].Exists && p.After[i].Exists && bytes.HasPrefix(p.After[i].Data, images[i].Data) {
			continue
		}
		return false
	}
	return true
}

// ApplyReconciliation revalidates a selected plan under lifecycle coordination.
func ApplyReconciliation(ctx context.Context, checkout string, plan ReconcilePlan, selection []string) (ReconcileResult, error) {
	return applyReconciliation(ctx, checkout, plan, selection, nil)
}

// checkpoint is an internal test seam at each durable boundary; never environment-controlled.
func applyReconciliation(ctx context.Context, checkout string, plan ReconcilePlan, selection []string, checkpoint func(string) error) (ReconcileResult, error) {
	fail := func(err error) (ReconcileResult, error) { return ReconcileResult{}, err }
	if plan.SchemaVersion != 2 || plan.Evidence.ModelVersion != 2 {
		return fail(fmt.Errorf("unsupported reconciliation plan/model; regenerate old plans, or use the original compatible artifact for pending recovery"))
	}
	expected := plan
	expected.ID = ""
	if plan.ID != reconcileHash(expected) {
		return fail(fmt.Errorf("tampered reconciliation plan"))
	}
	selection = append([]string(nil), selection...)
	sort.Strings(selection)
	inputHash := reconcileHash(plan)
	id := reconcileHash(struct {
		Input     string
		Selection []string
	}{inputHash, selection})
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	dir := filepath.Join(home, ".config", "grove", "lifecycle")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fail(err)
	}
	lock, err := lockLifecycle(ctx, filepath.Join(dir, "transaction.lock"))
	if err != nil {
		return fail(err)
	}
	defer closeLifecycle(lock)
	s, err := captureReconciliation(ctx, checkout)
	if err != nil {
		return fail(err)
	}
	again, err := captureReconciliation(ctx, checkout)
	if err != nil {
		return fail(err)
	}
	if snapshotHash(s) != snapshotHash(again) {
		return fail(fmt.Errorf("incoherent apply snapshot; no metadata changed"))
	}
	s = again
	// Recovery takes precedence over the ordinary plan metadata hash comparison.
	pending := s.tx.registry.Pending
	if pending != nil {
		if pending.ID != id || pending.InputHash != inputHash || !reflect.DeepEqual(pending.Selection, selection) || pending.Scope != s.scope {
			return fail(fmt.Errorf("pending reconciliation %s requires its exact recorded plan and selection; protection retained", pending.ID))
		}
		if pending.SafetyHash != s.safety {
			return fail(fmt.Errorf("pending reconciliation safety evidence changed; protection retained, no blind completion or rollback"))
		}
		// Reconstruct the original observed snapshot, then recompute the complete
		// batch. A journal is not authority for substituted identities/images.
		original := *s
		original.images = [3]reconcileImage{pending.Before[0], pending.Before[1], pending.BeforeRegistry}
		originalTx := *s.tx
		originalTx.registry = lifecycleRegistry{Version: 1, Claims: []lifecycleClaim{}}
		if pending.BeforeRegistry.Exists {
			if err := strictReconcileJSON(pending.BeforeRegistry.Data, &originalTx.registry); err != nil {
				return fail(err)
			}
		}
		if err := validateReconciliationRegistry(originalTx.registry); err != nil {
			return fail(err)
		}
		original.tx = &originalTx
		rebuilt, err := planReconciliation(&original)
		if err != nil {
			return fail(err)
		}
		if !reflect.DeepEqual(rebuilt, plan) {
			return fail(fmt.Errorf("pending original evidence differs from saved plan; protection retained"))
		}
		actions, err := selectReconcileActions(rebuilt, selection)
		if err != nil {
			return fail(err)
		}
		expectedPending, err := prepareReconciliation(&original, rebuilt, actions, selection, id, inputHash)
		if err != nil {
			return fail(err)
		}
		actualBase := s.tx.registry
		actualBase.Pending = nil
		actualBase.Version = originalTx.registry.Version
		if reconcileHash(expectedPending) != reconcileHash(pending) || reconcileHash(actualBase) != reconcileHash(originalTx.registry) {
			return fail(fmt.Errorf("pending metadata instructions differ from recomputed plan; protection retained"))
		}
	} else {
		for _, receipt := range s.tx.registry.History {
			if receipt.ID == id && receipt.InputHash == inputHash && reflect.DeepEqual(receipt.Selection, selection) {
				return ReconcileResult{2, "already_applied", id}, nil
			}
		}
		current, err := planReconciliation(s)
		if err != nil {
			return fail(err)
		}
		if !reflect.DeepEqual(plan, current) {
			return fail(fmt.Errorf("stale or substituted reconciliation plan; generate a fresh diagnosis"))
		}
		actions, err := selectReconcileActions(current, selection)
		if err != nil {
			return fail(err)
		}
		if len(actions) == 0 {
			return ReconcileResult{2, "nothing_selected", id}, nil
		}
		pending, err = prepareReconciliation(s, current, actions, selection, id, inputHash)
		if err != nil {
			return fail(err)
		}
		// No local write until the complete batch is validated and durably guarded.
		s.tx.registry.Version = 2
		s.tx.registry.Pending = pending
		if err := s.tx.save(); err != nil {
			return fail(err)
		}
		if checkpoint != nil {
			if err := checkpoint("pending"); err != nil {
				return fail(err)
			}
		}
	}
	sm := buildSlotManager(s.cfg)
	f, err := sm.openLocked()
	if err != nil {
		return fail(err)
	}
	defer sm.closeUnlocked(f)
	// A non-cooperating ledger writer may have run before the ledger lock. Reject
	// anything not recognized by the recorded transaction, even on initial apply.
	images := s.images
	for i, p := range []string{s.scope.Ledger, s.scope.Ledger + ".intents"} {
		images[i], err = readReconcileImage(p)
		if err != nil {
			return fail(err)
		}
	}
	if !recognizedReconcileImages(images, pending) {
		return fail(fmt.Errorf("metadata changed outside recorded reconciliation; pending protection retained"))
	}
	if err := fsutil.AtomicWriteFile(s.scope.Ledger+".intents", pending.After[1].Data, 0600); err != nil {
		return fail(err)
	}
	if checkpoint != nil {
		if err := checkpoint("intents"); err != nil {
			return fail(err)
		}
	}
	if err := f.Truncate(0); err != nil {
		return fail(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return fail(err)
	}
	if checkpoint != nil {
		if err := checkpoint("active_truncated"); err != nil {
			return fail(err)
		}
	}
	data := pending.After[0].Data
	half := len(data) / 2
	if _, err := f.Write(data[:half]); err != nil {
		return fail(err)
	}
	if checkpoint != nil {
		if err := checkpoint("active_prefix"); err != nil {
			return fail(err)
		}
	}
	if _, err := f.Write(data[half:]); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if checkpoint != nil {
		if err := checkpoint("active"); err != nil {
			return fail(err)
		}
	}
	s.tx.registry = *pending.Final
	if err := s.tx.save(); err != nil {
		return fail(err)
	}
	if checkpoint != nil {
		if err := checkpoint("committed"); err != nil {
			return fail(err)
		}
	}
	return ReconcileResult{2, "applied", id}, nil
}

func prepareReconciliation(s *reconcileSnapshot, plan ReconcilePlan, actions []ReconcileAction, selection []string, id, inputHash string) (*reconciliationPending, error) {
	// Deep-copy all nested registry slices before constructing the final batch.
	raw, err := json.Marshal(s.tx.registry)
	if err != nil {
		return nil, err
	}
	var final lifecycleRegistry
	if err := json.Unmarshal(raw, &final); err != nil {
		return nil, err
	}
	final.Version = 2
	active := append([]SlotInfo{}, s.records...)
	intents := append([]SlotInfo{}, s.intents...)
	touched := map[string]bool{}
	for _, a := range actions {
		r := SlotInfo{}
		if a.Record != nil {
			r = *a.Record
		} else if a.Hold != nil {
			r = a.Hold.Original
		}
		if reason := s.blockingEvidence(r, a.Hold, a.Kind); reason != "" {
			return nil, fmt.Errorf("selected batch has uncertain evidence: %s", reason)
		}
		if a.Record != nil {
			key := fmt.Sprintf("%d\x00%s\x00%s", a.Record.Slot, a.Record.Worktree, a.Record.CheckoutPath)
			if touched[key] {
				return nil, fmt.Errorf("incoherent batch selects the same reservation twice")
			}
			touched[key] = true
		}
		switch a.Kind {
		case "retire_intent":
			kept := []SlotInfo{}
			for _, r := range intents {
				if r != *a.Record {
					kept = append(kept, r)
				}
			}
			intents = kept
		case "release_empty_reservation", "hold_conflict":
			kept := []SlotInfo{}
			for _, r := range active {
				if r != *a.Record {
					kept = append(kept, r)
				}
			}
			active = kept
			claims := []lifecycleClaim{}
			for _, c := range final.Claims {
				if c.Ledger != s.scope.Ledger || c.Pool != s.scope.Pool || c.Slot != a.Record.Slot || c.Checkout != a.Record.CheckoutPath {
					claims = append(claims, c)
				}
			}
			final.Claims = claims
			if a.Kind == "hold_conflict" {
				final.Holds = append(final.Holds, *a.Hold)
			} else {
				r := *a.Record
				r.Slot = 0
				found := false
				for _, old := range intents {
					found = found || old == r
				}
				if !found {
					intents = append(intents, r)
				}
			}
		case "retire_hold":
			kept := []reconciliationHold{}
			for _, h := range final.Holds {
				if h.ID != a.Hold.ID {
					kept = append(kept, h)
				}
			}
			final.Holds = kept
		default:
			return nil, fmt.Errorf("unsupported reconciliation action")
		}
	}
	final.History = append(final.History, reconciliationReceipt{id, inputHash, selection, actions})
	if err := validateReconciliationRegistry(final); err != nil {
		return nil, fmt.Errorf("incoherent reconciliation batch: %w", err)
	}
	p := &reconciliationPending{ID: id, InputHash: inputHash, PlanID: plan.ID, Selection: selection, Scope: s.scope, SafetyHash: s.safety, Before: [2]reconcileImage{s.images[0], s.images[1]}, BeforeRegistry: s.images[2], Final: &final}
	for i, records := range [][]SlotInfo{active, intents} {
		data, err := json.MarshalIndent(records, "", "  ")
		if err != nil {
			return nil, err
		}
		p.After[i] = reconcileImage{true, data}
	}
	return p, nil
}
