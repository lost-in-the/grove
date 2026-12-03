package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/testhelper"
)

func TestCheckoutDNSNormalization(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{"feature", "feature"}, {"Feature.one__two---", "feature-one-two"},
		{"--a--", "a"}, {"a9", "a9"}, {"", ""}, {"...", ""},
		{"café", ""}, {"a b", ""}, {"a/b", ""}, {strings.Repeat("a", 64), ""},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got, err := checkoutDNSLabel(tt.input)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func namedFixtureConfig(t *testing.T, f reconciliationFixture) *config.Config {
	t.Helper()
	p := filepath.Join(f.repo, ".grove", "config.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, p, string(b)+"\n[plugins.docker.external.agent.named_routing]\nbase_domain = \"example.test\"\n")
	cfg, err := config.LoadFromGroveDir(filepath.Dir(p))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestCheckoutIdentityShortAliasReadOnlyAndHostileEnvironment(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	root := f.worktree(t, "sample-Feature_one")
	testhelper.WriteFile(t, filepath.Join(root, "sub", "file"), "sample")
	t.Setenv("GIT_DIR", "/missing/git")
	t.Setenv("GIT_WORK_TREE", f.repo)
	t.Setenv("GIT_COMMON_DIR", "/missing/common")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("AGENT_SLOT", "99")
	t.Setenv("COMPOSE_PROJECT_NAME", "other-agent-99")
	id, err := CheckoutIdentity(context.Background(), cfg, filepath.Join(root, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if id.Checkout.Path != root || id.Checkout.Name != "Feature_one" || id.Checkout.IsMain || id.DNS.Label != "feature-one" || id.DNS.Prefix != "feature-one." || id.DNS.Suffix != ".feature-one" || id.DNS.Domain != "feature-one.example.test" {
		t.Fatalf("identity: %+v", id)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle")); !os.IsNotExist(err) {
		t.Fatal("identity wrote lifecycle state")
	}
	main, err := CheckoutIdentity(context.Background(), cfg, f.repo)
	if err != nil || !main.Checkout.IsMain || main.DNS.Label != "" || main.DNS.Prefix != "" || main.DNS.Suffix != "" || main.DNS.Domain != "example.test" {
		t.Fatalf("main: %+v %v", main, err)
	}
}

func TestCheckoutIdentityRejectsNormalizedRegistrationCollision(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	a := f.worktree(t, "sample-feature_one")
	f.worktree(t, "sample-feature.one")
	if _, err := CheckoutIdentity(context.Background(), cfg, a); err == nil || !strings.Contains(err.Error(), "collision") {
		t.Fatalf("collision: %v", err)
	}
}

func TestNamedRoutingDurableActivationAndCrossPoolCollision(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	root := f.worktree(t, "sample-feature")
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tx.routingIdentity(context.Background(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	if tx.registry.Version != 1 || len(tx.routes.Claims) != 1 {
		t.Fatal("no durable activation")
	}
	file := filepath.Join(filepath.Dir(tx.file), "routing.json")
	tx.close() // Interrupted before slot/local metadata/Compose: name stays protected.
	if main, err := CheckoutIdentity(context.Background(), cfg, f.repo); err != nil || main.DNS.Domain != "example.test" {
		t.Fatalf("shared main blocked by its linked route: %+v %v", main, err)
	}
	before, _ := os.ReadFile(file)
	other := testhelper.SetupRailsFixture(t)
	otherRoot := filepath.Join(filepath.Dir(other), "other-feature")
	testhelper.RunGit(t, other, "worktree", "add", "-b", "routing-feature", otherRoot)
	otherRoot, _ = filepath.EvalSymlinks(otherRoot)
	otherCfg := *cfg
	ext := *cfg.Plugins.Docker.External
	agent := *ext.Agent
	ext.Agent = &agent
	otherCfg.Plugins.Docker.External = &ext
	otherCfg.ProjectName = "other"
	agent.PoolPath = t.TempDir()
	tx, err = beginLifecycle(context.Background(), &otherCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.routingIdentity(context.Background(), otherRoot, true); err == nil || !strings.Contains(err.Error(), "collision") {
		t.Fatalf("cross-pool collision: %v", err)
	}
	tx.close()
	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Fatal("collision mutated registry")
	}
	tx, err = beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.close()
	retry, err := tx.routingIdentity(context.Background(), root, true)
	if err != nil || *retry != *id {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	if err := tx.claim(root, 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.release(root, 1); err != nil {
		t.Fatal(err)
	}
	if len(tx.routes.Claims) != 1 {
		t.Fatal("slot release freed name")
	}
	if _, err := tx.routingIdentity(context.Background(), f.repo, true); err == nil {
		t.Fatal("isolated main accepted")
	}
	cfg.Naming.Pattern = "{name}-{project}"
	if _, err := tx.routingIdentity(context.Background(), root, false); err == nil {
		t.Fatal("name drift permitted teardown")
	}
	cfg.Naming.Pattern = ""
	cfg.Plugins.Docker.External.Agent.NamedRouting = nil
	if _, err := tx.routingIdentity(context.Background(), root, false); err == nil {
		t.Fatal("disabled routing bypassed protection")
	}
}

func TestNamedRoutingDomainAndRootExclusivity(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	root := f.worktree(t, "sample-feature")
	id, err := deriveCheckoutIdentity(context.Background(), cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	claim := claimForIdentity(id, "example.test")
	other := id
	other.Checkout.Path = filepath.Join(filepath.Dir(root), "other-feature")
	other.DNS.Domain = "feature.other.test"
	if err := checkRoutingClaims([]routingClaim{claim}, other, "other.test"); err != nil {
		t.Fatal("distinct effective domain refused", err)
	}
	other.DNS.Domain = "example.test"
	if err := checkRoutingClaims([]routingClaim{claim}, other, "test"); err == nil {
		t.Fatal("named route shadows shared root")
	}
	main := id
	main.Checkout = CheckoutName{Path: f.repo, Name: "root", IsMain: true}
	main.DNS = CheckoutDNS{Domain: claim.Domain}
	if err := checkRoutingClaims([]routingClaim{claim}, main, claim.Domain); err == nil {
		t.Fatal("shared root shadows existing named route")
	}
}

func TestNamedRoutingComposeEnvironmentAndURLs(t *testing.T) {
	t.Setenv("GROVE_CHECKOUT_DOMAIN", "wrong.example.test")
	t.Setenv("GROVE_CHECKOUT_DNS_PREFIX", "wrong.")
	id := CheckoutIdentityResult{Checkout: CheckoutName{Name: "Feature_one"}, DNS: CheckoutDNS{"feature-one", "feature-one.", ".feature-one", "feature-one.example.test"}}
	for _, cmd := range []*exec.Cmd{
		agentComposeCommand(t.TempDir(), nil, "sample-agent-1", id.env(), "up"),
		composeCommand(t.TempDir(), "", id.env(), "up"),
	} {
		env := map[string]string{}
		for _, entry := range cmd.Env {
			k, v, _ := strings.Cut(entry, "=")
			env[k] = v
		}
		if env["GROVE_CHECKOUT_DOMAIN"] != id.DNS.Domain || env["GROVE_CHECKOUT_DNS_PREFIX"] != id.DNS.Prefix {
			t.Fatal("inherited routing environment won")
		}
	}
	want := "https://app.feature-one.example.test/feature-one/feature-one./1"
	pattern := "https://app{name_suffix}.example.test/{name}/{name_prefix}/{slot}"
	if got := formatNamedAgentURL(pattern, 1, &id); got != want {
		t.Fatal(got)
	}
	if got := formatNamedAgentURL("https://app.{domain}", 1, &id); got != "https://app.feature-one.example.test" {
		t.Fatal(got)
	}
	if got := formatAgentURL(pattern, 1); got != "" {
		t.Fatal("guessed unresolved URL", got)
	}
}

func TestNamedRoutingReconciliationRetainsClaimsAndVersion(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	root := f.worktree(t, "sample-feature")
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.routingIdentity(context.Background(), root, true); err != nil {
		t.Fatal(err)
	}
	tx.close()
	f.records(t, nil, []SlotInfo{{Slot: 0, Worktree: "removed", CheckoutPath: filepath.Join(filepath.Dir(f.repo), "removed")}})
	plan := f.diagnose(t)
	if len(plan.Actions) != 1 {
		t.Fatalf("plan: %+v", plan)
	}
	if _, err := ApplyReconciliation(context.Background(), f.repo, plan, []string{"proven"}); err != nil {
		t.Fatal(err)
	}
	tx, err = readLifecycle(cfg)
	if err != nil || tx.registry.Version != 2 || len(tx.routes.Claims) != 1 {
		t.Fatalf("routing lost: %+v %v", tx, err)
	}
}

func TestNamedRoutingCorruptionAndSharedBaseProtection(t *testing.T) {
	f := newReconciliationFixture(t)
	cfg := namedFixtureConfig(t, f)
	tx, err := beginLifecycle(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	id, err := deriveCheckoutIdentity(context.Background(), cfg, f.repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.reserveSharedRoot(id); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(filepath.Dir(tx.file), "routing.json")
	tx.close()
	valid, _ := os.ReadFile(file)
	other := id
	other.Checkout = CheckoutName{Path: filepath.Join(filepath.Dir(f.repo), "other"), Name: "example"}
	other.DNS = CheckoutDNS{Label: "example", Domain: "example.test"}
	if err := checkRoutingClaims(nil, other, "test", "example.test"); err == nil {
		t.Fatal("shared root shadowed by linked route")
	}
	for _, invalid := range []string{"{}", "null", `{"version":1}`, `{"version":1,"claims":null}`, `{"version":2,"claims":[]}`, `{"version":1,"claims":[],"shared_base_domains":["example.test","example.test"]}`} {
		testhelper.WriteFile(t, file, invalid)
		if _, err := CheckoutIdentity(context.Background(), cfg, f.repo); err == nil {
			t.Fatalf("corrupt routing accepted: %s", invalid)
		}
	}
	testhelper.WriteFile(t, file, string(valid))
	if _, err := CheckoutIdentity(context.Background(), cfg, f.repo); err != nil {
		t.Fatal(err)
	}
}

func TestNamedRoutingPendingSafetyRetainsProtection(t *testing.T) {
	for _, stage := range []string{"pending", "intents", "active_truncated", "active_prefix", "active", "committed"} {
		t.Run(stage, func(t *testing.T) {
			f := newReconciliationFixture(t)
			cfg := namedFixtureConfig(t, f)
			root := f.worktree(t, "sample-feature")
			tx, err := beginLifecycle(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.routingIdentity(context.Background(), root, true); err != nil {
				t.Fatal(err)
			}
			routes := filepath.Join(filepath.Dir(tx.file), "routing.json")
			tx.close()
			before, _ := os.ReadFile(routes)
			f.records(t, nil, []SlotInfo{{Slot: 0, Worktree: "removed", CheckoutPath: filepath.Join(filepath.Dir(f.repo), "removed")}})
			plan := f.diagnose(t)
			_, err = applyReconciliation(context.Background(), f.repo, plan, []string{"proven"}, func(at string) error {
				if at == stage {
					return fmt.Errorf("interrupted")
				}
				return nil
			})
			if err == nil {
				t.Fatal("checkpoint did not interrupt")
			}
			after, _ := os.ReadFile(routes)
			if string(after) != string(before) {
				t.Fatal("reconcile changed routing protection")
			}
			if stage == "pending" {
				var changed routingRegistry
				if err := json.Unmarshal(before, &changed); err != nil {
					t.Fatal(err)
				}
				changed.Roots = append(changed.Roots, "other.test")
				data, _ := json.Marshal(changed)
				testhelper.WriteFile(t, routes, string(data))
				if _, err := ApplyReconciliation(context.Background(), f.repo, plan, []string{"proven"}); err == nil {
					t.Fatal("changed route safety replayed pending")
				}
				testhelper.WriteFile(t, routes, string(before))
			}
			if _, err := ApplyReconciliation(context.Background(), f.repo, plan, []string{"proven"}); err != nil {
				t.Fatal(err)
			}
			after, _ = os.ReadFile(routes)
			if string(after) != string(before) {
				t.Fatal("retry dropped routing protection")
			}
		})
	}
}
