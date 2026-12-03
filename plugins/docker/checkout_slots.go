package docker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lost-in-the/grove/internal/fsutil"
)

// allocateCheckout preserves exact identity and never replaces a conflicting active claim.
func (sm *SlotManager) allocateCheckout(checkout string, excluded map[int]bool) (int, error) {
	f, err := sm.openLocked()
	if err != nil {
		return 0, err
	}
	defer sm.closeUnlocked(f)
	records, err := sm.readCheckoutRecordsFrom(f)
	if err != nil {
		return 0, err
	}
	if _, _, err := checkoutRecord(records, checkout); err != nil {
		return 0, err
	}
	name := filepath.Base(checkout)
	index := -1
	used := map[int]bool{}
	for i, r := range records {
		if r.Worktree == name || r.CheckoutPath == checkout {
			if index >= 0 || (r.CheckoutPath != "" && r.CheckoutPath != checkout) {
				return 0, fmt.Errorf("ambiguous checkout reservation")
			}
			index = i
			if r.Slot > 0 {
				if r.CheckoutPath != checkout {
					return 0, fmt.Errorf("unverified legacy reservation")
				}
				if excluded[r.Slot] {
					return 0, fmt.Errorf("reserved slot %d has foreign occupancy", r.Slot)
				}
				return r.Slot, nil
			}
		}
		used[r.Slot] = true
	}
	slot := 0
	for n := 1; n <= sm.maxSlots; n++ {
		if !used[n] && !excluded[n] {
			slot = n
			break
		}
	}
	if slot == 0 {
		return 0, fmt.Errorf("no slots available")
	}
	record := SlotInfo{Slot: slot, Worktree: name, CheckoutPath: checkout}
	if index < 0 {
		records = append(records, record)
	} else {
		records[index] = record
	}
	return slot, sm.writeCheckoutRecords(f, records)
}

// rememberCheckout changes a claim only if the expected slot still belongs to it.
// Slot zero preserves isolated intent while releasing the numbered slot.
func (sm *SlotManager) rememberCheckout(checkout string, expected, slot int) error {
	f, err := sm.openLocked()
	if err != nil {
		return err
	}
	defer sm.closeUnlocked(f)
	records, err := sm.readCheckoutRecordsFrom(f)
	if err != nil {
		return err
	}
	if _, _, err := checkoutRecord(records, checkout); err != nil {
		return err
	}
	name := filepath.Base(checkout)
	index := -1
	for i, r := range records {
		if r.Worktree == name || r.CheckoutPath == checkout {
			if index >= 0 || (r.CheckoutPath != "" && r.CheckoutPath != checkout) || r.Slot != expected {
				return fmt.Errorf("checkout reservation changed or is ambiguous")
			}
			index = i
		} else if slot > 0 && r.Slot == slot {
			return fmt.Errorf("slot %d is reserved by another checkout", slot)
		}
	}
	if index < 0 && expected != 0 {
		return fmt.Errorf("checkout reservation disappeared")
	}
	record := SlotInfo{Slot: slot, Worktree: name, CheckoutPath: checkout}
	if index < 0 {
		records = append(records, record)
	} else {
		records[index] = record
	}
	return sm.writeCheckoutRecords(f, records)
}

// Stopped intents live separately so older Grove binaries never see slot zero
// as an allocation. Both files are coordinated by the existing ledger lock.
func (sm *SlotManager) readCheckoutRecords() ([]SlotInfo, error) {
	if _, err := os.Stat(sm.slotsFile); os.IsNotExist(err) {
		return sm.readIntents()
	}
	f, err := sm.openLocked()
	if err != nil {
		return nil, err
	}
	defer sm.closeUnlocked(f)
	return sm.readCheckoutRecordsFrom(f)
}

func (sm *SlotManager) readIntents() ([]SlotInfo, error) {
	data, err := os.ReadFile(sm.slotsFile + ".intents")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []SlotInfo
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("decode checkout intents: %w", err)
	}
	for _, r := range records {
		if r.Slot != 0 || r.CheckoutPath == "" {
			return nil, fmt.Errorf("invalid stopped checkout intent")
		}
	}
	return records, nil
}

func (sm *SlotManager) readCheckoutRecordsFrom(f *os.File) ([]SlotInfo, error) {
	active, err := sm.readSlots(f)
	if err != nil {
		return nil, err
	}
	intents, err := sm.readIntents()
	if err != nil {
		return nil, err
	}
	for _, intent := range intents {
		superseded := false
		for _, r := range active {
			if r.CheckoutPath == intent.CheckoutPath {
				superseded = true
				break
			}
		}
		if !superseded {
			active = append(active, intent)
		}
	}
	return active, nil
}

func (sm *SlotManager) writeCheckoutRecords(f *os.File, records []SlotInfo) error {
	active := make([]SlotInfo, 0, len(records))
	intents := make([]SlotInfo, 0, len(records))
	for _, r := range records {
		if r.Slot > 0 {
			active = append(active, r)
		}
		if r.CheckoutPath != "" {
			r.Slot = 0
			intents = append(intents, r)
		}
	}
	data, err := json.MarshalIndent(intents, "", "  ")
	if err != nil {
		return err
	}
	// Write intent first. If the active-ledger write fails, its still-active
	// canonical claim supersedes the marker; retries remain conservative.
	if err := fsutil.AtomicWriteFile(sm.slotsFile+".intents", data, 0600); err != nil {
		return err
	}
	return sm.writeSlots(f, active)
}
