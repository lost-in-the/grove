package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/fsutil"
)

// One host/user lock precedes inspection, registry access, and any ledger lock.
// Its file is permanent; never rename/unlink it while clients might be running.
type lifecycleTransaction struct {
	routes   routingRegistry
	lock     *os.File
	file     string
	pool     string
	ledger   string
	cfg      *config.Config
	registry lifecycleRegistry
}
type lifecycleRegistry struct {
	Version int                     `json:"version"`
	Claims  []lifecycleClaim        `json:"claims"`
	Holds   []reconciliationHold    `json:"holds,omitempty"`
	History []reconciliationReceipt `json:"history,omitempty"`
	Pending *reconciliationPending  `json:"pending,omitempty"`
}
type lifecycleClaim struct {
	Pool     string `json:"pool"`
	Slot     int    `json:"slot"`
	Project  string `json:"compose_project"`
	Checkout string `json:"checkout_path"`
	Ledger   string `json:"ledger_path"`
}

func beginLifecycle(ctx context.Context, cfg *config.Config) (*lifecycleTransaction, error) {
	if buildSlotManager(cfg) == nil {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".config", "grove", "lifecycle")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockLifecycle(ctx, filepath.Join(dir, "transaction.lock"))
	if err != nil {
		return nil, err
	}
	tx, err := readLifecycle(cfg)
	if err != nil {
		closeLifecycle(lock)
		return nil, err
	}
	tx.lock = lock
	if tx.registry.Pending != nil {
		tx.close()
		return nil, fmt.Errorf("pending reconciliation %s; retry its exact saved plan and selection", tx.registry.Pending.ID)
	}
	return tx, nil
}

// readLifecycle never creates locks, directories, or metadata.
func readLifecycle(cfg *config.Config) (*lifecycleTransaction, error) {
	sm := buildSlotManager(cfg)
	if sm == nil {
		return nil, fmt.Errorf("reconciliation requires configured external agent stacks")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	tx := &lifecycleTransaction{file: filepath.Join(home, ".config", "grove", "lifecycle", "claims.json"), cfg: cfg, registry: lifecycleRegistry{Version: 1, Claims: []lifecycleClaim{}}}
	fail := func(err error) (*lifecycleTransaction, error) { return nil, err }
	pool := cfg.Plugins.Docker.External.Agent.PoolPath
	if pool == "" {
		pool = resolveComposePath(cfg.Plugins.Docker.External.Path)
	}
	tx.pool, err = filepath.EvalSymlinks(pool)
	if err != nil {
		return fail(fmt.Errorf("resolve lifecycle pool: %w", err))
	}
	info, err := os.Stat(tx.pool)
	if err != nil || !info.IsDir() {
		return fail(fmt.Errorf("lifecycle pool must be an existing directory"))
	}
	tx.ledger, err = canonicalFuturePath(sm.slotsFile)
	if err != nil {
		return fail(err)
	}
	data, err := os.ReadFile(tx.file)
	if err != nil && !os.IsNotExist(err) {
		return fail(err)
	}
	if err == nil {
		var registry lifecycleRegistry
		if err := strictReconcileJSON(data, &registry); err != nil {
			return fail(fmt.Errorf("decode lifecycle claims: %w", err))
		}
		if registry.Claims == nil {
			return fail(fmt.Errorf("missing lifecycle claims; explicit reconciliation required"))
		}
		tx.registry = registry
	}
	if tx.registry.Version != 1 && tx.registry.Version != 2 {
		return fail(fmt.Errorf("unsupported lifecycle claim version"))
	}
	if err := validateReconciliationRegistry(tx.registry); err != nil {
		return fail(err)
	}
	tx.routes, err = readRoutingRegistry(filepath.Join(filepath.Dir(tx.file), "routing.json"))
	if err != nil {
		return fail(err)
	}
	return tx, nil
}

func canonicalFuturePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err == nil {
		return resolved, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	parent := filepath.Dir(absolute)
	if parent == absolute {
		return "", err
	}
	resolved, err = canonicalFuturePath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, filepath.Base(absolute)), nil
}

func (tx *lifecycleTransaction) close() {
	if tx != nil && tx.lock != nil {
		closeLifecycle(tx.lock)
	}
}
func (tx *lifecycleTransaction) save() error {
	data, err := json.MarshalIndent(tx.registry, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(tx.file, data, 0600)
}

// restore bridges interruption after the durable pool claim but before the local
// ledger write. A changed pool, project namespace, or ledger is never guessed.
func (tx *lifecycleTransaction) restore(checkout string) error {
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return err
	}
	for _, c := range tx.registry.Claims {
		if c.Checkout != root {
			continue
		}
		if c.Pool != tx.pool || c.Ledger != tx.ledger || c.Project != AgentComposeProjectName(tx.cfg, c.Slot) {
			return fmt.Errorf("checkout has a claim under another pool, namespace, or ledger; reconcile configuration")
		}
		sm := buildSlotManager(tx.cfg)
		records, err := sm.readCheckoutRecords()
		if err != nil {
			return err
		}
		record, _, err := checkoutRecord(records, root)
		if err != nil {
			return err
		}
		if record.Slot != 0 && record.Slot != c.Slot {
			return fmt.Errorf("local and shared reservations disagree")
		}
		return sm.rememberCheckout(root, record.Slot, c.Slot)
	}
	return nil
}

// claim commits shared ownership BEFORE the project ledger or Compose mutation.
func (tx *lifecycleTransaction) claim(root string, slot int) error {
	if err := tx.addClaim(root, slot); err != nil {
		return err
	}
	return tx.save()
}

// addClaim validates a staged claim without persisting it.
func (tx *lifecycleTransaction) addClaim(root string, slot int) error {
	project := AgentComposeProjectName(tx.cfg, slot)
	if tx.held(slot, project) {
		return fmt.Errorf("slot or namespace has a non-owning reconciliation hold; ownership cannot be adopted")
	}
	for _, c := range tx.registry.Claims {
		if c.Checkout == root {
			if c.Pool == tx.pool && c.Slot == slot && c.Project == project && c.Ledger == tx.ledger {
				return nil
			}
			return fmt.Errorf("checkout already has a different lifecycle claim")
		}
		if (c.Pool == tx.pool && c.Slot == slot) || c.Project == project {
			return fmt.Errorf("slot or compose namespace is reserved by another checkout")
		}
	}
	tx.registry.Claims = append(tx.registry.Claims, lifecycleClaim{Pool: tx.pool, Slot: slot, Project: project, Checkout: root, Ledger: tx.ledger})
	return nil
}

func (tx *lifecycleTransaction) allocate(root string, excluded map[int]bool) (int, error) {
	sm := buildSlotManager(tx.cfg)
	records, err := sm.readCheckoutRecords()
	if err != nil {
		return 0, err
	}
	own, _, err := checkoutRecord(records, root)
	if err != nil {
		return 0, err
	}
	// Import prior canonical local reservations when this ledger first participates.
	for _, r := range records {
		if r.Slot == 0 {
			continue
		}
		if r.CheckoutPath == "" {
			return 0, fmt.Errorf("legacy reservation needs verified adoption before coordinated allocation")
		}
		if err := tx.claim(r.CheckoutPath, r.Slot); err != nil {
			return 0, err
		}
	}
	if own.Slot > 0 {
		if excluded[own.Slot] {
			return 0, fmt.Errorf("reserved slot has conflicting Docker occupancy")
		}
		return own.Slot, nil
	}
	for n := 1; n <= sm.maxSlots; n++ {
		if tx.held(n, AgentComposeProjectName(tx.cfg, n)) {
			continue
		}
		if excluded[n] {
			continue
		}
		used := false
		for _, c := range tx.registry.Claims {
			if (c.Pool == tx.pool && c.Slot == n) || c.Project == AgentComposeProjectName(tx.cfg, n) {
				used = true
				break
			}
		}
		if used {
			continue
		}
		if err := tx.claim(root, n); err != nil {
			return 0, err
		}
		if err := sm.rememberCheckout(root, 0, n); err != nil {
			return 0, err
		}
		return n, nil
	}
	return 0, fmt.Errorf("no slots available in coordinated pool")
}

func (tx *lifecycleTransaction) release(root string, slot int) error {
	kept := make([]lifecycleClaim, 0, len(tx.registry.Claims))
	for _, c := range tx.registry.Claims {
		if c.Checkout == root {
			if c.Pool != tx.pool || c.Slot != slot || c.Ledger != tx.ledger {
				return fmt.Errorf("lifecycle claim changed; reservation retained")
			}
			continue
		}
		kept = append(kept, c)
	}
	tx.registry.Claims = kept
	return tx.save()
}

func (tx *lifecycleTransaction) accountsFor(project string, slot int) bool {
	if tx.held(slot, project) {
		return true
	}
	for _, c := range tx.registry.Claims {
		if c.Pool == tx.pool && c.Project == project && c.Slot == slot {
			return true
		}
	}
	return false
}

// The parent waits for Compose; its child also holds the lock FD so SIGKILL of
// only the parent cannot expose an in-flight mutation to the next Grove client.
func (tx *lifecycleTransaction) run(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	inheritLifecycle(cmd, tx.lock)
	err := cmd.Run()
	if err != nil {
		return err
	}
	return ctx.Err()
}
