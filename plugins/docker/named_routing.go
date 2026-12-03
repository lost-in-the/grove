package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/fsutil"
	"github.com/lost-in-the/grove/internal/worktree"
)

// CheckoutIdentityResult is a routing snapshot, never runtime authorization or a lease.
type CheckoutIdentityResult struct {
	SchemaVersion int          `json:"schema_version"`
	Checkout      CheckoutName `json:"checkout"`
	DNS           CheckoutDNS  `json:"dns"`
	common        string
}

// CheckoutName identifies the canonical registered worktree and its Grove alias.
type CheckoutName struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	IsMain bool   `json:"is_main"`
}

// CheckoutDNS contains authoritative template inputs, with empty affixes on main.
type CheckoutDNS struct {
	Label  string `json:"label"`
	Prefix string `json:"prefix"`
	Suffix string `json:"suffix"`
	Domain string `json:"domain"`
}

type routingClaim struct {
	Checkout   string `json:"checkout_path"`
	Common     string `json:"git_common_directory"`
	Name       string `json:"name"`
	Label      string `json:"label"`
	BaseDomain string `json:"base_domain"`
	Domain     string `json:"domain"`
}

type routingRegistry struct {
	Version int            `json:"version"`
	Claims  []routingClaim `json:"claims"`
	Roots   []string       `json:"shared_base_domains,omitempty"`
}

func readRoutingRegistry(file string) (routingRegistry, error) {
	r := routingRegistry{Version: 1, Claims: []routingClaim{}}
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	r = routingRegistry{}
	if err := strictReconcileJSON(b, &r); err != nil {
		return r, fmt.Errorf("decode routing registry: %w", err)
	}
	return r, validateRoutingClaims(r)
}

func namedRouting(cfg *config.Config) *config.NamedRoutingConfig {
	if cfg == nil || cfg.Plugins.Docker.External == nil || cfg.Plugins.Docker.External.Agent == nil {
		return nil
	}
	return cfg.Plugins.Docker.External.Agent.NamedRouting
}

func checkoutDNSLabel(name string) (string, error) {
	var b strings.Builder
	separator := false
	for _, c := range name {
		switch {
		case c >= 'A' && c <= 'Z':
			c += 'a' - 'A'
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == '-':
			separator = b.Len() > 0
			continue
		default:
			return "", fmt.Errorf("checkout alias contains unsupported DNS characters")
		}
		if separator {
			b.WriteByte('-')
			separator = false
		}
		b.WriteRune(c)
	}
	label := b.String()
	if len(label) == 0 || len(label) > 63 {
		return "", fmt.Errorf("normalized checkout DNS label must contain 1 to 63 ASCII characters")
	}
	return label, nil
}

func validateRoutingDomain(domain string) error {
	return config.ValidateRoutingDomain(domain)
}

// CheckoutIdentity reads Git/configured naming and shared claims without Docker,
// locks, or writes. Startup must repeat this check under lifecycle coordination.
func CheckoutIdentity(ctx context.Context, cfg *config.Config, dir string) (CheckoutIdentityResult, error) {
	id, err := deriveCheckoutIdentity(ctx, cfg, dir)
	if err != nil {
		return id, err
	}
	tx, err := readLifecycle(cfg)
	if err != nil {
		return id, err
	}
	if tx.registry.Pending != nil {
		return id, fmt.Errorf("pending reconciliation requires its original artifact and saved plan before named routing")
	}
	if err := checkRoutingClaims(tx.routes.Claims, id, namedRouting(cfg).BaseDomain, tx.routes.Roots...); err != nil {
		return id, err
	}
	return id, nil
}

// ReadCheckoutIdentity loads the main checkout's config using sanitized Git probes.
func ReadCheckoutIdentity(ctx context.Context, dir string) (CheckoutIdentityResult, error) {
	out, err := reconcileGitOutput(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return CheckoutIdentityResult{}, fmt.Errorf("resolve registered Git checkout: %w", err)
	}
	first, _, _ := strings.Cut(string(out), "\x00")
	if !strings.HasPrefix(first, "worktree ") {
		return CheckoutIdentityResult{}, fmt.Errorf("missing main Git checkout")
	}
	main, err := filepath.EvalSymlinks(strings.TrimPrefix(first, "worktree "))
	if err != nil {
		return CheckoutIdentityResult{}, err
	}
	gd := filepath.Join(main, ".grove")
	if info, err := os.Stat(gd); err != nil || !info.IsDir() {
		return CheckoutIdentityResult{}, fmt.Errorf("checkout has no Grove configuration")
	}
	cfg, err := config.LoadFromGroveDir(gd)
	if err != nil {
		return CheckoutIdentityResult{}, err
	}
	return CheckoutIdentity(ctx, cfg, dir)
}

func deriveCheckoutIdentity(ctx context.Context, cfg *config.Config, dir string) (CheckoutIdentityResult, error) {
	id := CheckoutIdentityResult{SchemaVersion: 1}
	routing := namedRouting(cfg)
	if routing == nil {
		return id, fmt.Errorf("configure plugins.docker.external.agent.named_routing.base_domain before using checkout identity")
	}
	if err := validateRoutingDomain(routing.BaseDomain); err != nil {
		return id, err
	}
	root, err := reconcileGitPath(ctx, dir, "--show-toplevel")
	if err != nil {
		return id, fmt.Errorf("resolve checkout Git root: %w", err)
	}
	common, err := reconcileGitPath(ctx, root, "--git-common-dir")
	if err != nil {
		return id, err
	}
	out, err := reconcileGitOutput(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return id, err
	}
	var roots []string
	for _, field := range strings.Split(string(out), "\x00") {
		if !strings.HasPrefix(field, "worktree ") {
			continue
		}
		p, err := filepath.EvalSymlinks(strings.TrimPrefix(field, "worktree "))
		if err != nil {
			return id, fmt.Errorf("resolve registered checkout: %w", err)
		}
		actual, err := reconcileGitPath(ctx, p, "--show-toplevel")
		if err != nil || actual != p {
			return id, fmt.Errorf("registered checkout %q has an invalid Git root", p)
		}
		other, err := reconcileGitPath(ctx, p, "--git-common-dir")
		if err != nil || other != common {
			return id, fmt.Errorf("registered checkout %q has a different Git identity", p)
		}
		roots = append(roots, p)
	}
	if len(roots) == 0 || !containsString(roots, root) {
		return id, fmt.Errorf("caller is not a registered Git checkout")
	}
	project := cfg.ProjectName
	if project == "" {
		remote, err := reconcileGitOutput(ctx, roots[0], "remote", "get-url", "origin")
		if err == nil {
			project = worktree.ProjectNameFromRemote(strings.TrimSpace(string(remote)))
		}
		if project == "" {
			project = filepath.Base(roots[0])
		}
	}
	pattern := cfg.Naming.Pattern
	if pattern != "" {
		if err := worktree.ValidateNamePattern(pattern); err != nil {
			return id, err
		}
	}
	name := worktree.ShortNameForPattern(filepath.Base(root), project, pattern)
	id.Checkout = CheckoutName{Path: root, Name: name, IsMain: root == roots[0]}
	id.common = common
	id.DNS.Domain = routing.BaseDomain
	if id.Checkout.IsMain {
		id.Checkout.Name = "root"
		return id, nil
	}
	label, err := checkoutDNSLabel(name)
	if err != nil {
		return id, err
	}
	for _, other := range roots[1:] {
		if other == root {
			continue
		}
		alias := worktree.ShortNameForPattern(filepath.Base(other), project, pattern)
		normalized, err := checkoutDNSLabel(alias)
		if err == nil && normalized == label {
			return id, fmt.Errorf("normalized checkout name collision between %q and %q", root, other)
		}
	}
	id.DNS = CheckoutDNS{label, label + ".", "." + label, label + "." + routing.BaseDomain}
	if len(id.DNS.Domain) > 253 {
		return id, fmt.Errorf("checkout domain exceeds 253 characters")
	}
	return id, nil
}

func claimForIdentity(id CheckoutIdentityResult, base string) routingClaim {
	return routingClaim{id.Checkout.Path, id.common, id.Checkout.Name, id.DNS.Label, base, id.DNS.Domain}
}

func checkRoutingClaims(claims []routingClaim, id CheckoutIdentityResult, base string, roots ...string) error {
	want := claimForIdentity(id, base)
	if !id.Checkout.IsMain && containsString(roots, want.Domain) {
		return fmt.Errorf("checkout domain collision: %q is a protected shared base domain", want.Domain)
	}
	for _, c := range claims {
		if c.Checkout == want.Checkout {
			if c != want {
				return fmt.Errorf("checkout routing identity changed; restore its recorded alias, Git identity and base domain before lifecycle mutation")
			}
			continue
		}
		if c.Domain == want.Domain || c.Domain == base || !id.Checkout.IsMain && c.BaseDomain == want.Domain {
			return fmt.Errorf("checkout domain collision: %q is protected by checkout %q", want.Domain, c.Checkout)
		}
	}
	return nil
}

func validateRoutingClaims(r routingRegistry) error {
	if r.Version != 1 || r.Claims == nil {
		return fmt.Errorf("invalid routing registry schema")
	}
	seen := map[string]bool{}
	for _, base := range r.Roots {
		if validateRoutingDomain(base) != nil || seen[base] {
			return fmt.Errorf("invalid protected shared base domains")
		}
		seen[base] = true
	}
	for _, c := range r.Claims {
		for _, p := range []string{c.Checkout, c.Common} {
			canonical, err := canonicalFuturePath(p)
			if err != nil || !filepath.IsAbs(p) || canonical != p {
				return fmt.Errorf("noncanonical routing claim")
			}
		}
		label, err := checkoutDNSLabel(c.Name)
		if err != nil || label != c.Label || validateRoutingDomain(c.BaseDomain) != nil || c.Domain != c.Label+"."+c.BaseDomain || len(c.Domain) > 253 || seen[c.Checkout] {
			return fmt.Errorf("invalid or duplicate routing claim")
		}
		seen[c.Checkout] = true
		id := CheckoutIdentityResult{Checkout: CheckoutName{Path: c.Checkout, Name: c.Name}, DNS: CheckoutDNS{Label: c.Label, Domain: c.Domain}, common: c.Common}
		if err := checkRoutingClaims(r.Claims, id, c.BaseDomain, r.Roots...); err != nil {
			return err
		}
	}
	return nil
}

func (tx *lifecycleTransaction) routingIdentity(ctx context.Context, checkout string, activate bool) (*CheckoutIdentityResult, error) {
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return nil, err
	}
	if namedRouting(tx.cfg) == nil {
		for _, c := range tx.routes.Claims {
			if c.Checkout == root {
				return nil, fmt.Errorf("checkout has a protected named route; restore named_routing configuration")
			}
		}
		return nil, nil
	}
	id, err := deriveCheckoutIdentity(ctx, tx.cfg, root)
	if err != nil {
		return nil, err
	}
	if id.Checkout.IsMain {
		return nil, fmt.Errorf("named routing refuses isolated main; use shared main startup")
	}
	base := namedRouting(tx.cfg).BaseDomain
	if err := checkRoutingClaims(tx.routes.Claims, id, base, tx.routes.Roots...); err != nil {
		return nil, err
	}
	for _, c := range tx.routes.Claims {
		if c.Checkout == root {
			return &id, nil
		}
	}
	if !activate {
		return nil, fmt.Errorf("checkout has no recorded named route; start with configured named routing before named teardown")
	}
	if tx.registry.Pending != nil {
		return nil, fmt.Errorf("pending reconciliation must finish with its creator artifact before named activation")
	}
	tx.routes.Claims = append(tx.routes.Claims, claimForIdentity(id, base))
	if !containsString(tx.routes.Roots, base) {
		tx.routes.Roots = append(tx.routes.Roots, base)
	}
	if err := tx.saveRoutes(); err != nil {
		return nil, err
	}
	return &id, nil
}

func (tx *lifecycleTransaction) saveRoutes() error {
	data, err := json.MarshalIndent(tx.routes, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(filepath.Join(filepath.Dir(tx.file), "routing.json"), data, 0600)
}

func (tx *lifecycleTransaction) reserveSharedRoot(id CheckoutIdentityResult) error {
	if !id.Checkout.IsMain {
		return fmt.Errorf("only main may reserve a shared root domain")
	}
	if err := checkRoutingClaims(tx.routes.Claims, id, id.DNS.Domain, tx.routes.Roots...); err != nil {
		return err
	}
	if containsString(tx.routes.Roots, id.DNS.Domain) {
		return nil
	}
	tx.routes.Roots = append(tx.routes.Roots, id.DNS.Domain)
	return tx.saveRoutes()
}

func (id CheckoutIdentityResult) env() []string {
	return []string{"GROVE_CHECKOUT_NAME=" + id.Checkout.Name, fmt.Sprintf("GROVE_CHECKOUT_IS_MAIN=%t", id.Checkout.IsMain), "GROVE_CHECKOUT_DNS_LABEL=" + id.DNS.Label, "GROVE_CHECKOUT_DNS_PREFIX=" + id.DNS.Prefix, "GROVE_CHECKOUT_DNS_SUFFIX=" + id.DNS.Suffix, "GROVE_CHECKOUT_DOMAIN=" + id.DNS.Domain}
}

// Discard stale routing exports even in unnamed mode. Only a verified identity
// supplied by a coordinated caller may populate these authoritative variables.
func routingComposeEnvironment(extra []string) []string {
	var env []string
	named := false
	for _, entry := range extra {
		named = named || strings.HasPrefix(entry, "GROVE_CHECKOUT_DOMAIN=")
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "GROVE_CHECKOUT_") && (!named || key != "AGENT_SLOT" && key != "COMPOSE_PROJECT_NAME") {
			env = append(env, entry)
		}
	}
	for _, key := range []string{"NAME", "IS_MAIN", "DNS_LABEL", "DNS_PREFIX", "DNS_SUFFIX", "DOMAIN"} {
		env = append(env, "GROVE_CHECKOUT_"+key+"=")
	}
	return append(env, extra...)
}

func (tx *lifecycleTransaction) checkRoutingConfiguration(ctx context.Context, checkout string) error {
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return err
	}
	if namedRouting(tx.cfg) != nil {
		id, err := deriveCheckoutIdentity(ctx, tx.cfg, root)
		if err != nil {
			return err
		}
		return checkRoutingClaims(tx.routes.Claims, id, namedRouting(tx.cfg).BaseDomain, tx.routes.Roots...)
	}
	for _, c := range tx.routes.Claims {
		if c.Checkout == root {
			return fmt.Errorf("checkout has a protected named route; restore named_routing configuration")
		}
	}
	return nil
}
