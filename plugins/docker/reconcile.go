package docker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lost-in-the/grove/internal/config"
)

// ReconcilePlan is machine-local evidence, never authority for client-supplied write paths.
type ReconcilePlan struct {
	SchemaVersion int                `json:"schema_version"`
	ID            string             `json:"plan_id"`
	Scope         reconcileScope     `json:"scope"`
	Evidence      reconcileEvidence  `json:"evidence"`
	Actions       []ReconcileAction  `json:"actions"`
	Blocked       []reconcileBlock   `json:"blocked"`
	Pending       *reconcileRecovery `json:"pending,omitempty"`
}
type reconcileScope struct {
	Main   string `json:"main_path"`
	Common string `json:"git_common_dir"`
	Pool   string `json:"pool_path"`
	Ledger string `json:"ledger_path"`
}
type reconcileEvidence struct {
	ModelVersion   int                    `json:"model_version"`
	InventoryScope string                 `json:"inventory_scope"`
	Classification []reconcileObservation `json:"classification"`
	MetadataHash   string                 `json:"metadata_hash"`
	SafetyHash     string                 `json:"safety_hash"`
	Worktrees      []reconcileWorktree    `json:"worktrees"`
	Reservations   []SlotInfo             `json:"reservations"`
	Intents        []SlotInfo             `json:"intents"`
	Claims         []lifecycleClaim       `json:"claims"`
	Holds          []reconciliationHold   `json:"holds"`
	Runtimes       []runtimeContainer     `json:"runtimes"`
}
type reconcileWorktree struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

// ReconcileAction describes one selectable metadata change and its evidence.
type ReconcileAction struct {
	ID     string              `json:"action_id"`
	Kind   string              `json:"kind"`
	Proven bool                `json:"proven"`
	Reason string              `json:"reason"`
	Record *SlotInfo           `json:"record,omitempty"`
	Hold   *reconciliationHold `json:"hold,omitempty"`
}
type reconcileBlock struct {
	Slot   int    `json:"slot"`
	Record string `json:"record"`
	Reason string `json:"reason"`
}
type reconcileRecovery struct {
	ID        string   `json:"transaction_id"`
	PlanID    string   `json:"plan_id"`
	Selection []string `json:"selection"`
}
type reconciliationHold struct {
	ID               string   `json:"id"`
	Pool             string   `json:"pool"`
	Ledger           string   `json:"ledger"`
	Slot             int      `json:"slot"`
	Projects         []string `json:"projects"`
	ObservedCheckout string   `json:"observed_checkout"`
	ContainerIDs     []string `json:"container_ids"`
	Original         SlotInfo `json:"original_record"`
}
type reconciliationReceipt struct {
	ID        string            `json:"transaction_id"`
	InputHash string            `json:"input_hash"`
	Selection []string          `json:"selection"`
	Actions   []ReconcileAction `json:"actions"`
}
type reconcileImage struct {
	Exists bool   `json:"exists"`
	Data   []byte `json:"data"`
}
type reconciliationPending struct {
	ID             string             `json:"transaction_id"`
	InputHash      string             `json:"input_hash"`
	PlanID         string             `json:"plan_id"`
	Selection      []string           `json:"selection"`
	Scope          reconcileScope     `json:"scope"`
	SafetyHash     string             `json:"safety_hash"`
	BeforeRegistry reconcileImage     `json:"before_registry"`
	Before         [2]reconcileImage  `json:"before"`
	After          [2]reconcileImage  `json:"after"`
	Final          *lifecycleRegistry `json:"final"`
}
type reconcileSnapshot struct {
	topologies       map[string]reconcileTopology
	observations     []reconcileObservation
	cfg              *config.Config
	tx               *lifecycleTransaction
	scope            reconcileScope
	images           [3]reconcileImage // active, intents, shared; paths are derived internally
	records, intents []SlotInfo
	worktrees        []reconcileWorktree
	containers       []runtimeContainer
	safety           string
}

func strictReconcileJSON(data []byte, target any) error {
	if err := uniqueJSONKeys(json.NewDecoder(bytes.NewReader(data))); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON")
	}
	return nil
}
func reconcileHash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func readReconcileImage(path string) (reconcileImage, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return reconcileImage{}, nil
	}
	if err != nil {
		return reconcileImage{}, err
	}
	return reconcileImage{true, b}, nil
}
func decodeReconcileRecords(im reconcileImage, intents bool) ([]SlotInfo, error) {
	records := []SlotInfo{}
	if !im.Exists {
		return records, nil
	}
	if err := strictReconcileJSON(im.Data, &records); err != nil {
		return nil, fmt.Errorf("malformed reservation metadata: %w", err)
	}
	if records == nil {
		return nil, fmt.Errorf("null reservation metadata")
	}
	for _, r := range records {
		if r.Worktree == "" || r.Slot < 0 || (!intents && r.Slot == 0) || (intents && (r.Slot != 0 || r.CheckoutPath == "")) {
			return nil, fmt.Errorf("invalid reservation record")
		}
		if r.CheckoutPath != "" {
			p, e := canonicalFuturePath(r.CheckoutPath)
			if e != nil || p != r.CheckoutPath || filepath.Base(p) != r.Worktree {
				return nil, fmt.Errorf("noncanonical reservation identity")
			}
		}
	}
	if _, _, err := checkoutRecord(records, ""); err != nil {
		return nil, err
	}
	return records, nil
}

// Two complete matching observations bound coherence without creating a lock or
// pretending Docker/Git expose a joint atomic snapshot. Apply rechecks under lock.
// DiagnoseReconciliation obtains a bounded coherent snapshot without any writes.
func DiagnoseReconciliation(ctx context.Context, checkout string) (ReconcilePlan, error) {
	for attempt := 0; attempt < 3; attempt++ {
		a, err := captureReconciliation(ctx, checkout)
		if err != nil {
			return ReconcilePlan{}, err
		}
		b, err := captureReconciliation(ctx, checkout)
		if err != nil {
			return ReconcilePlan{}, err
		}
		if snapshotHash(a) == snapshotHash(b) {
			return planReconciliation(b)
		}
	}
	return ReconcilePlan{}, fmt.Errorf("incoherent reconciliation snapshot after three paired observations; retry when lifecycle activity settles")
}
func snapshotHash(s *reconcileSnapshot) string {
	return reconcileHash(struct {
		Safety string
		Images [3]reconcileImage
	}{s.safety, s.images})
}

func captureReconciliation(ctx context.Context, checkout string) (*reconcileSnapshot, error) {
	root, err := reconcileGitPath(ctx, checkout, "--show-toplevel")
	if err != nil {
		return nil, err
	}
	list, err := reconcileGitOutput(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	mainPath := ""
	for _, field := range strings.Split(string(list), "\x00") {
		if strings.HasPrefix(field, "worktree ") {
			mainPath = strings.TrimPrefix(field, "worktree ")
			break
		}
	}
	if mainPath == "" {
		return nil, fmt.Errorf("no canonical main Git worktree")
	}
	gd := filepath.Join(mainPath, ".grove")
	if _, err := os.Stat(gd); err != nil {
		return nil, fmt.Errorf("read main Grove configuration: %w", err)
	}
	cfg, err := config.LoadFromGroveDir(gd)
	if err != nil {
		return nil, err
	}
	tx, err := readLifecycle(cfg)
	if err != nil {
		return nil, err
	}
	common, err := reconcileGitPath(ctx, root, "--git-common-dir")
	if err != nil {
		return nil, err
	}
	main, err := filepath.EvalSymlinks(filepath.Dir(gd))
	if err != nil {
		return nil, err
	}
	s := &reconcileSnapshot{cfg: cfg, tx: tx, scope: reconcileScope{main, common, tx.pool, tx.ledger}}
	for i, p := range []string{tx.ledger, tx.ledger + ".intents", tx.file} {
		s.images[i], err = readReconcileImage(p)
		if err != nil {
			return nil, err
		}
	}
	// Pending recovery can diagnose recognized partial local writes without parsing
	// those files as complete ledgers. Never ignore corruption outside its images.
	if tx.registry.Pending != nil {
		p := tx.registry.Pending
		if p.Scope != s.scope {
			return nil, fmt.Errorf("pending reconciliation belongs to a different configuration scope")
		}
		if !recognizedReconcileImages(s.images, p) {
			return nil, fmt.Errorf("pending reconciliation has unrecognized local metadata; protection retained")
		}
		s.records, err = decodeReconcileRecords(p.Before[0], false)
		if err == nil {
			s.intents, err = decodeReconcileRecords(p.Before[1], true)
		}
	} else {
		s.records, err = decodeReconcileRecords(s.images[0], false)
		if err == nil {
			s.intents, err = decodeReconcileRecords(s.images[1], true)
		}
	}
	if err != nil {
		return nil, err
	}
	// Active canonical records supersede matching intent, as in normal lifecycle.
	combined := append([]SlotInfo(nil), s.records...)
	for _, r := range s.intents {
		found := false
		for _, a := range s.records {
			found = found || a.CheckoutPath == r.CheckoutPath
		}
		if !found {
			combined = append(combined, r)
		}
	}
	if _, _, err := checkoutRecord(combined, root); err != nil {
		return nil, err
	}
	out, err := reconcileGitOutput(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	for _, f := range strings.Split(string(out), "\x00") {
		if !strings.HasPrefix(f, "worktree ") {
			continue
		}
		p, e := canonicalFuturePath(strings.TrimPrefix(f, "worktree "))
		if e != nil {
			return nil, e
		}
		if paths[p] {
			return nil, fmt.Errorf("duplicate Git registration")
		}
		paths[p] = true
		st, e := os.Stat(p)
		exists := e == nil && st.IsDir()
		if e != nil && !os.IsNotExist(e) {
			return nil, e
		}
		if e == nil && !st.IsDir() {
			return nil, fmt.Errorf("registered checkout is not a directory")
		}
		if exists {
			ar, e := reconcileGitPath(ctx, p, "--show-toplevel")
			if e != nil {
				return nil, fmt.Errorf("registered checkout %q: git root probe failed: %w", p, e)
			}
			if ar != p {
				return nil, fmt.Errorf("registered checkout %q: git root mismatch (observed %q); inspect registration before retrying", p, ar)
			}
			ac, e := reconcileGitPath(ctx, p, "--git-common-dir")
			if e != nil {
				return nil, fmt.Errorf("registered checkout %q: git common-directory probe failed: %w", p, e)
			}
			if ac != common {
				return nil, fmt.Errorf("registered checkout %q: git common-directory mismatch (expected %q, observed %q); inspect registration before retrying", p, common, ac)
			}
		}
		s.worktrees = append(s.worktrees, reconcileWorktree{p, exists})
	}
	sort.Slice(s.worktrees, func(i, j int) bool { return s.worktrees[i].Path < s.worktrees[j].Path })
	// Inspect the full Compose inventory; malformed/unknown observations anywhere
	// cannot serve as negative evidence for retiring metadata.
	s.containers, s.topologies, err = inspectReconcileContainers(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(s.containers, func(i, j int) bool { return s.containers[i].ID < s.containers[j].ID })
	ids := map[string]bool{}
	for _, c := range s.containers {
		if c.ID == "" || ids[c.ID] {
			return nil, fmt.Errorf("missing or duplicate container identity")
		}
		ids[c.ID] = true
	}
	s.observations, s.containers, err = classifyReconciliation(ctx, s, s.containers)
	if err != nil {
		return nil, err
	}
	var configs []reconcileImage
	home, _ := os.UserHomeDir()
	global := os.Getenv("GROVE_CONFIG")
	if global == "" {
		global = filepath.Join(home, ".config", "grove", "config.toml")
	}
	files := []string{global, filepath.Join(gd, "config.toml"), filepath.Join(gd, "config.local.toml")}
	files = append(files, newAgentExternalStrategy(cfg).resolveTemplatePaths()...)
	for _, p := range files {
		im, e := readReconcileImage(p)
		if e != nil {
			return nil, e
		}
		configs = append(configs, im)
	}
	// Include existence of canonical metadata paths, even after Git deregistration.
	existence := map[string]bool{}
	for _, r := range combined {
		if r.CheckoutPath == "" {
			continue
		}
		_, e := os.Stat(r.CheckoutPath)
		if e != nil && !os.IsNotExist(e) {
			return nil, e
		}
		existence[r.CheckoutPath] = e == nil
	}
	for _, h := range tx.registry.Holds {
		_, e := os.Stat(h.ObservedCheckout)
		if e != nil && !os.IsNotExist(e) {
			return nil, e
		}
		existence[h.ObservedCheckout] = e == nil
	}
	var retainedObservations []reconcileObservation
	for _, g := range s.observations {
		if g.Classification != "disjoint" {
			retainedObservations = append(retainedObservations, g)
		}
	}
	s.safety = reconcileHash(struct {
		Model          string
		Classification []reconcileObservation
		Scope          reconcileScope
		Config         *config.Config
		Files          []reconcileImage
		Git            string
		Worktrees      []reconcileWorktree
		Exists         map[string]bool
		Containers     []runtimeContainer
		Routes         routingRegistry
	}{"reconciliation-evidence-model-2/explicit-root-target-1/named-routing-1/vm-host-service-1/hold-sidecar-1", retainedObservations, s.scope, cfg, configs, string(out), s.worktrees, existence, s.containers, tx.routes})
	return s, nil
}

func selectReconcileActions(p ReconcilePlan, selection []string) ([]ReconcileAction, error) {
	if len(selection) == 0 {
		return nil, fmt.Errorf("select an action ID or proven")
	}
	selected := []ReconcileAction{}
	if len(selection) == 1 && selection[0] == "proven" {
		for _, a := range p.Actions {
			if a.Proven {
				selected = append(selected, a)
			}
		}
		return selected, nil
	}
	seen := map[string]bool{}
	for _, id := range selection {
		if seen[id] || id == "proven" {
			return nil, fmt.Errorf("invalid or duplicate selection")
		}
		seen[id] = true
		found := false
		for _, a := range p.Actions {
			if a.ID == id {
				selected = append(selected, a)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown or tampered action ID %q", id)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })
	return selected, nil
}

// DecodeReconcilePlan rejects unknown fields and duplicate JSON keys.
func DecodeReconcilePlan(data []byte) (ReconcilePlan, error) {
	var p ReconcilePlan
	err := strictReconcileJSON(data, &p)
	return p, err
}

// encoding/json otherwise silently accepts duplicate object keys.
func uniqueJSONKeys(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return fmt.Errorf("duplicate or invalid JSON object key")
			}
			seen[name] = true
			if err := uniqueJSONKeys(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err := uniqueJSONKeys(d); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("invalid JSON delimiter")
	}
	_, err = d.Token()
	return err
}
