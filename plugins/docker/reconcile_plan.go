package docker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func (tx *lifecycleTransaction) held(slot int, project string) bool {
	for _, h := range tx.registry.Holds {
		if h.Pool == tx.pool && h.Slot == slot {
			return true
		}
		for _, p := range h.Projects {
			if p == project {
				return true
			}
		}
	}
	return false
}
func validateReconciliationRegistry(r lifecycleRegistry) error {
	if r.Version != 1 && r.Version != 2 || r.Claims == nil {
		return fmt.Errorf("invalid lifecycle registry schema")
	}
	claimPools, claimProjects, claimRoots := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range r.Claims {
		for _, p := range []string{c.Pool, c.Checkout, c.Ledger} {
			canonical, e := canonicalFuturePath(p)
			if e != nil || canonical != p || !filepath.IsAbs(p) {
				return fmt.Errorf("noncanonical lifecycle claim")
			}
		}
		key := fmt.Sprintf("%s\x00%d", c.Pool, c.Slot)
		if c.Slot < 1 || c.Project == "" || claimPools[key] || claimProjects[c.Project] || claimRoots[c.Checkout] {
			return fmt.Errorf("ambiguous lifecycle claims")
		}
		claimPools[key], claimProjects[c.Project], claimRoots[c.Checkout] = true, true, true
	}
	if r.Version == 1 {
		if len(r.Holds) > 0 || len(r.History) > 0 || r.Pending != nil {
			return fmt.Errorf("version 1 registry contains unsupported reconciliation state")
		}
		return nil
	}
	if len(r.History) == 0 && r.Pending == nil {
		return fmt.Errorf("version 2 registry lacks reconciliation provenance")
	}
	seen, projects, pools := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, h := range r.Holds {
		identity := h
		identity.ID = ""
		if h.ID != reconcileHash(identity) {
			return fmt.Errorf("hold identity digest mismatch")
		}
		if h.ID == "" || seen[h.ID] || h.Slot < 1 || len(h.Projects) == 0 || len(h.ContainerIDs) == 0 || h.Original.Slot != h.Slot || h.Original.Worktree == "" {
			return fmt.Errorf("invalid reconciliation hold")
		}
		seen[h.ID] = true
		for _, p := range []string{h.Pool, h.Ledger, h.ObservedCheckout} {
			c, e := canonicalFuturePath(p)
			if e != nil || c != p || !filepath.IsAbs(p) {
				return fmt.Errorf("noncanonical hold identity")
			}
		}
		key := fmt.Sprintf("%s\x00%d", h.Pool, h.Slot)
		if pools[key] {
			return fmt.Errorf("conflicting hold capacity")
		}
		pools[key] = true
		for _, p := range h.Projects {
			if p == "" || projects[p] {
				return fmt.Errorf("conflicting hold namespace")
			}
			projects[p] = true
		}
		for _, c := range r.Claims {
			if c.Pool == h.Pool && c.Slot == h.Slot || containsString(h.Projects, c.Project) {
				return fmt.Errorf("hold conflicts with owned claim")
			}
		}
	}
	receipts := map[string]bool{}
	for _, h := range r.History {
		if h.ID == "" || h.InputHash == "" || len(h.Selection) == 0 || len(h.Actions) == 0 || receipts[h.ID] {
			return fmt.Errorf("invalid reconciliation history")
		}
		if h.ID != reconcileHash(struct {
			Input     string
			Selection []string
		}{h.InputHash, h.Selection}) {
			return fmt.Errorf("reconciliation receipt identity mismatch")
		}
		for _, action := range h.Actions {
			identity := action
			identity.ID = ""
			if action.ID != reconcileHash(identity) {
				return fmt.Errorf("reconciliation action identity mismatch")
			}
			switch action.Kind {
			case "retire_intent", "release_empty_reservation":
				if action.Record == nil || action.Hold != nil {
					return fmt.Errorf("invalid recorded reservation action")
				}
			case "hold_conflict":
				if action.Record == nil || action.Hold == nil {
					return fmt.Errorf("invalid recorded hold action")
				}
			case "retire_hold":
				if action.Record != nil || action.Hold == nil {
					return fmt.Errorf("invalid recorded hold retirement")
				}
			default:
				return fmt.Errorf("unsupported recorded reconciliation action")
			}
		}
		receipts[h.ID] = true
	}
	if p := r.Pending; p != nil {
		if p.ID == "" || p.InputHash == "" || p.PlanID == "" || len(p.Selection) == 0 || p.SafetyHash == "" || p.Final == nil || p.Final.Pending != nil || p.Final.Version != 2 {
			return fmt.Errorf("invalid pending reconciliation")
		}
		if err := validateReconciliationRegistry(*p.Final); err != nil {
			return err
		}
		for _, im := range append(p.Before[:], p.After[:]...) {
			if !im.Exists && len(im.Data) != 0 {
				return fmt.Errorf("invalid pending metadata image")
			}
		}
		if _, e := decodeReconcileRecords(p.Before[0], false); e != nil {
			return e
		}
		if _, e := decodeReconcileRecords(p.Before[1], true); e != nil {
			return e
		}
		if _, e := decodeReconcileRecords(p.After[0], false); e != nil {
			return e
		}
		if _, e := decodeReconcileRecords(p.After[1], true); e != nil {
			return e
		}
	}
	return nil
}
func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
func (s *reconcileSnapshot) registered(root string) bool {
	for _, w := range s.worktrees {
		if w.Path == root {
			return true
		}
	}
	return false
}
func (s *reconcileSnapshot) runtimeAt(root string) bool {
	for _, c := range s.containers {
		for _, m := range c.Mounts {
			if m.Type != "bind" {
				continue
			}
			p, e := canonicalFuturePath(m.Source)
			if e != nil {
				return true
			}
			if relatedReconcilePaths(p, root) {
				return true
			}
		}
	}
	return false
}
func (s *reconcileSnapshot) projectPresent(p string) bool {
	for _, c := range s.containers {
		if c.Config.Labels["com.docker.compose.project"] == p {
			return true
		}
	}
	return false
}
func (s *reconcileSnapshot) slotHold(r SlotInfo) (*reconciliationHold, error) {
	strategy := newAgentExternalStrategy(s.cfg)
	allowed := map[string]bool{}
	for _, p := range []string{strategy.composePath(), filepath.Dir(strategy.resolveTemplatePaths()[0])} {
		c, e := filepath.EvalSymlinks(p)
		if e != nil {
			return nil, e
		}
		allowed[c] = true
	}
	groups := map[string][]runtimeContainer{}
	expected := strategy.composeProjectName(r.Slot)
	for _, c := range s.containers {
		p := c.Config.Labels["com.docker.compose.project"]
		slot, ok := parseAgentSlot(p)
		if !ok || slot != r.Slot {
			continue
		}
		dir, e := filepath.EvalSymlinks(c.Config.Labels["com.docker.compose.project.working_dir"])
		if e != nil {
			if p == expected {
				return nil, fmt.Errorf("expected namespace has unreadable stack directory")
			}
			continue
		}
		if !allowed[dir] {
			if p == expected {
				return nil, fmt.Errorf("expected namespace has foreign stack directory")
			}
			continue
		}
		groups[p] = append(groups[p], c)
	}
	if len(groups) == 0 {
		return nil, nil
	}
	if len(groups) != 1 {
		return nil, fmt.Errorf("multiple projects occupy slot; cannot establish unique hold evidence")
	}
	var project string
	var containers []runtimeContainer
	for project = range groups {
	}
	// Include all containers in the namespace, even those outside the allowed directory.
	containers = nil
	for _, c := range s.containers {
		if c.Config.Labels["com.docker.compose.project"] == project {
			containers = append(containers, c)
		}
	}
	services := strategy.agent.Services
	if len(services) == 0 {
		services = strategy.ext.Services
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("no configured services")
	}
	owners := map[string]bool{}
	for _, w := range s.worktrees {
		if !w.Exists {
			continue
		}
		for _, service := range services {
			v := resolveContainers(w.Path, service, lifecycleMountTarget(strategy.ext, service), containers)
			if v.State == "unknown" || v.State == "ambiguous" {
				return nil, fmt.Errorf("%s runtime ownership is %s", service, v.State)
			}
			if v.Runtime != nil {
				owners[w.Path] = true
			}
		}
	}
	if len(owners) != 1 {
		return nil, fmt.Errorf("occupant lacks a unique bind to an existing registered canonical checkout")
	}
	var owner string
	for owner = range owners {
	}
	if err := s.validateHoldTopology(containers, owner); err != nil {
		return nil, err
	}
	if err := validateCheckoutProject(context.Background(), containers, owner, strategy); err != nil {
		return nil, err
	}
	if project == expected && (r.CheckoutPath == owner || r.CheckoutPath == "" && r.Worktree == filepath.Base(owner)) {
		return nil, fmt.Errorf("runtime agrees with reservation; use ordinary verified startup/enrollment")
	}
	projects := []string{expected}
	if project != expected {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	h := &reconciliationHold{Pool: s.scope.Pool, Ledger: s.scope.Ledger, Slot: r.Slot, Projects: projects, ObservedCheckout: owner, Original: r}
	for _, c := range containers {
		h.ContainerIDs = append(h.ContainerIDs, c.ID)
	}
	sort.Strings(h.ContainerIDs)
	h.ID = reconcileHash(h)
	return h, nil
}
func planReconciliation(s *reconcileSnapshot) (ReconcilePlan, error) {
	p := ReconcilePlan{SchemaVersion: 2, Scope: s.scope, Actions: []ReconcileAction{}, Blocked: []reconcileBlock{}}
	var classified []reconcileObservation
	for _, g := range s.observations {
		if g.Classification != "disjoint" {
			classified = append(classified, g)
		}
	}
	p.Evidence = reconcileEvidence{2, "complete Docker com.docker.compose.project label-filtered inventory inspected; proven disjoint groups omitted", classified, reconcileHash(s.images), s.safety, s.worktrees, s.records, s.intents, s.tx.registry.Claims, s.tx.registry.Holds, s.containers}
	if pending := s.tx.registry.Pending; pending != nil {
		p.Pending = &reconcileRecovery{pending.ID, pending.PlanID, pending.Selection}
		p.Blocked = append(p.Blocked, reconcileBlock{Reason: "pending transaction protects lifecycle; original saved plan/selection and compatible creator artifact are required; creator model cannot be inferred from journal digests"})
		p.ID = reconcileHash(p)
		return p, nil
	}
	block := func(r SlotInfo, reason string) {
		p.Blocked = append(p.Blocked, reconcileBlock{r.Slot, r.Worktree, reason})
	}
	add := func(a ReconcileAction) { a.ID = reconcileHash(a); p.Actions = append(p.Actions, a) }
	records := append([]SlotInfo(nil), s.records...)
	for _, c := range s.tx.registry.Claims {
		if c.Ledger != s.scope.Ledger {
			continue
		}
		if c.Pool != s.scope.Pool || c.Project != AgentComposeProjectName(s.cfg, c.Slot) {
			return ReconcilePlan{}, fmt.Errorf("shared claim disagrees with current pool/namespace; no reconciliation guess is allowed")
		}
		found := false
		for _, r := range records {
			if r.Slot == c.Slot {
				if r.CheckoutPath != c.Checkout {
					return ReconcilePlan{}, fmt.Errorf("shared and local ownership conflict")
				}
				found = true
			}
		}
		if !found {
			records = append(records, SlotInfo{Slot: c.Slot, Worktree: filepath.Base(c.Checkout), CheckoutPath: c.Checkout})
		}
	}
	for _, r := range records {
		h, err := s.slotHold(r)
		if err != nil {
			block(r, err.Error())
			continue
		}
		if h != nil {
			if reason := s.blockingEvidence(r, h, "hold_conflict"); reason != "" {
				block(r, reason)
				continue
			}
			conflict := false
			for _, c := range s.tx.registry.Claims {
				if c.Pool == h.Pool && c.Slot == h.Slot || containsString(h.Projects, c.Project) {
					if c.Ledger != s.scope.Ledger || r.CheckoutPath == "" || c.Checkout != r.CheckoutPath || c.Slot != r.Slot {
						conflict = true
					}
				}
			}
			for _, old := range s.tx.registry.Holds {
				if old.Pool == h.Pool && old.Slot == h.Slot {
					conflict = true
				}
				for _, proj := range h.Projects {
					if containsString(old.Projects, proj) {
						conflict = true
					}
				}
			}
			if conflict {
				block(r, "existing claim or hold conflicts with set-aside; ownership remains uncertain")
				continue
			}
			rr := r
			add(ReconcileAction{Kind: "hold_conflict", Reason: "Set aside this inconsistent record while preserving its occupied capacity and both namespaces; grants no runtime ownership", Record: &rr, Hold: h})
			continue
		}
		if reason := s.blockingEvidence(r, nil, "release_empty_reservation"); reason != "" {
			block(r, reason)
			continue
		}
		if r.CheckoutPath == "" {
			block(r, "no witnessed occupant or canonical identity; unseen failed legacy reservations cannot be guessed")
			continue
		}
		if s.runtimeAt(r.CheckoutPath) || s.projectPresent(AgentComposeProjectName(s.cfg, r.Slot)) {
			block(r, "runtime evidence remains; reservation cannot be released")
			continue
		}
		rr := r
		add(ReconcileAction{Kind: "release_empty_reservation", Reason: "Explicitly release empty canonical retry reservation, preserving stopped intent; Docker emptiness alone does not make this proven stale", Record: &rr})
	}
	for _, r := range s.intents {
		if reason := s.blockingEvidence(r, nil, "retire_intent"); reason != "" {
			block(r, reason)
			continue
		}
		active := false
		for _, a := range records {
			if a.CheckoutPath == r.CheckoutPath {
				active = true
			}
		}
		if active {
			continue
		}
		_, err := os.Stat(r.CheckoutPath)
		if !os.IsNotExist(err) || s.registered(r.CheckoutPath) || s.runtimeAt(r.CheckoutPath) {
			block(r, "intent still has a path, Git registration, or runtime evidence; retain it")
			continue
		}
		claimed := false
		for _, c := range s.tx.registry.Claims {
			claimed = claimed || c.Checkout == r.CheckoutPath
		}
		if claimed {
			block(r, "intent still has a shared claim")
			continue
		}
		rr := r
		add(ReconcileAction{Kind: "retire_intent", Proven: true, Reason: "Canonical checkout absent and unregistered, no runtime or claim remains", Record: &rr})
	}
	for _, h := range s.tx.registry.Holds {
		if h.Ledger != s.scope.Ledger {
			continue
		}
		if reason := s.blockingEvidence(h.Original, &h, "retire_hold"); reason != "" {
			block(h.Original, reason)
			continue
		}
		present := s.runtimeAt(h.ObservedCheckout)
		candidate, occupancyErr := s.slotHold(h.Original)
		present = present || candidate != nil || occupancyErr != nil
		for _, proj := range h.Projects {
			present = present || s.projectPresent(proj)
		}
		for _, c := range s.containers {
			present = present || containsString(h.ContainerIDs, c.ID)
		}
		if present {
			block(h.Original, "non-owning hold remains protected while runtime/project evidence exists")
			continue
		}
		hh := h
		add(ReconcileAction{Kind: "retire_hold", Reason: "Individually retire hold after protected projects and runtime evidence are absent", Hold: &hh})
	}
	p.ID = reconcileHash(p)
	return p, nil
}
