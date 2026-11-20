package docker

import (
	"encoding/json"
	"fmt"
	"os"
)

// SlotInfo represents an allocated slot
type SlotInfo struct {
	Slot         int    `json:"slot"`
	Worktree     string `json:"worktree"`
	CheckoutPath string `json:"checkout_path,omitempty"`
}

// SlotManager manages agent slot allocation using a file-based JSON store
type SlotManager struct {
	slotsFile string
	maxSlots  int
}

// NewSlotManager creates a new slot manager.
// slotsFile is the path to the .slots.json file.
// maxSlots is the maximum number of concurrent agent slots.
func NewSlotManager(slotsFile string, maxSlots int) *SlotManager {
	return &SlotManager{
		slotsFile: slotsFile,
		maxSlots:  maxSlots,
	}
}

// Allocate assigns an available slot to a worktree name.
// Returns the slot number (1-based) or error if no slots available.
// Idempotent: if the worktree already has a slot, returns that slot.
func (sm *SlotManager) Allocate(worktreeName string) (int, error) {
	return sm.AllocateExcluding(worktreeName, nil)
}

// AllocateExcluding behaves like Allocate but never hands out a slot number
// present in excluded. Used to skip slots that ground-truth container
// inspection shows are already held by a DIFFERENT grove project's compose
// stack at the same shared external path (#147) — this file's own records
// only know about slots this grove project itself allocated, so they can't
// see that on their own.
//
// If worktreeName already holds a slot in this file, that allocation is
// normally returned as-is (idempotent). The one exception: if that recorded
// slot is itself in excluded, the record is treated as stale (the slot was
// reclaimed by another project since this worktree last ran `grove up`) and
// a fresh, non-excluded slot is allocated in its place.
func (sm *SlotManager) AllocateExcluding(worktreeName string, excluded map[int]bool) (int, error) {
	f, err := sm.openLocked()
	if err != nil {
		return 0, err
	}
	defer sm.closeUnlocked(f)

	slots, err := sm.readSlots(f)
	if err != nil {
		return 0, err
	}

	// Idempotency: return existing slot if already allocated and not stale
	// (i.e. not now known to be held by a different project's stack).
	kept := make([]SlotInfo, 0, len(slots))
	stale := false
	for _, s := range slots {
		if s.Worktree == worktreeName {
			if !excluded[s.Slot] {
				return s.Slot, nil
			}
			stale = true
			continue
		}
		kept = append(kept, s)
	}
	if stale {
		slots = kept
	}

	// Find lowest available slot number
	used := make(map[int]bool, len(slots))
	for _, s := range slots {
		used[s.Slot] = true
	}

	slot := 0
	for i := 1; i <= sm.maxSlots; i++ {
		if !used[i] && !excluded[i] {
			slot = i
			break
		}
	}
	if slot == 0 {
		return 0, fmt.Errorf("no slots available: all %d slots are in use", sm.maxSlots)
	}

	slots = append(slots, SlotInfo{Slot: slot, Worktree: worktreeName})
	if err := sm.writeSlots(f, slots); err != nil {
		return 0, err
	}

	return slot, nil
}

// Release frees the slot held by a worktree name.
func (sm *SlotManager) Release(worktreeName string) error {
	f, err := sm.openLocked()
	if err != nil {
		return err
	}
	defer sm.closeUnlocked(f)

	slots, err := sm.readSlots(f)
	if err != nil {
		return err
	}

	updated := slots[:0]
	for _, s := range slots {
		if s.Worktree != worktreeName {
			updated = append(updated, s)
		}
	}

	return sm.writeSlots(f, updated)
}

// FindSlot returns the slot number for a worktree, or 0 if not found.
func (sm *SlotManager) FindSlot(worktreeName string) (int, error) {
	slots, err := sm.readSlotsLocked()
	if err != nil {
		return 0, err
	}
	for _, s := range slots {
		if s.Worktree == worktreeName {
			return s.Slot, nil
		}
	}
	return 0, nil
}

// ListActive returns all currently allocated slots.
func (sm *SlotManager) ListActive() ([]SlotInfo, error) {
	return sm.readSlotsLocked()
}

// readSlots reads the current slot list from an already-open file.
func (sm *SlotManager) readSlots(f *os.File) ([]SlotInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat slots file: %w", err)
	}
	if info.Size() == 0 {
		return []SlotInfo{}, nil
	}

	var slots []SlotInfo
	dec := json.NewDecoder(f)
	if err := dec.Decode(&slots); err != nil {
		return nil, fmt.Errorf("decode slots file: %w", err)
	}
	return slots, nil
}

// writeSlots truncates the file and writes the updated slot list.
func (sm *SlotManager) writeSlots(f *os.File, slots []SlotInfo) error {
	if err := f.Truncate(0); err != nil {
		return fmt.Errorf("truncate slots file: %w", err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return fmt.Errorf("seek slots file: %w", err)
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(slots); err != nil {
		return fmt.Errorf("encode slots file: %w", err)
	}
	return nil
}

// readSlotsLocked reads the slot list under the file lock for read-only
// queries. Reading unlocked used to race a concurrent writer's in-place
// Truncate+Encode and observe 0 bytes (misdetecting slots as free) or partial
// JSON (a hard error) — B36. Writes are rare (up/down/rm), so the lock cost on
// this path is negligible. A missing file is an empty list and is NOT created
// (the Stat guard avoids openLocked's O_CREATE side effect on a pure query).
func (sm *SlotManager) readSlotsLocked() ([]SlotInfo, error) {
	if _, err := os.Stat(sm.slotsFile); os.IsNotExist(err) {
		return []SlotInfo{}, nil
	}
	f, err := sm.openLocked()
	if err != nil {
		return nil, err
	}
	defer sm.closeUnlocked(f)
	return sm.readSlots(f)
}
