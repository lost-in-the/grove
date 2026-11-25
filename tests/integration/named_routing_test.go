//go:build integration && !windows

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lost-in-the/grove/internal/testhelper"
	"github.com/lost-in-the/grove/plugins/docker"
)

func namedProcessFixture(t *testing.T, pool, project, alias, base string) (string, string) {
	t.Helper()
	repo := testhelper.SetupRailsFixture(t)
	transactionConfig(t, repo, pool, project, project+"/template.yml")
	p := filepath.Join(repo, ".grove", "config.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, p, string(b)+fmt.Sprintf("url_pattern = \"https://app.{domain}\"\n[plugins.docker.external.agent.named_routing]\nbase_domain = %q\n", base))
	testhelper.WriteFile(t, filepath.Join(pool, project, "template.yml"), "services: {}\n")
	checkout := filepath.Join(filepath.Dir(repo), project+"-"+alias)
	testhelper.RunGit(t, repo, "worktree", "add", "-b", "named-fixture", checkout)
	checkout, err = filepath.EvalSymlinks(checkout)
	if err != nil {
		t.Fatal(err)
	}
	testhelper.WriteFile(t, filepath.Join(checkout, "sub", "file"), "fixture")
	return repo, checkout
}

func namedTreeHash(t *testing.T, roots ...string) string {
	t.Helper()
	h := sha256.New()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(h, p, d.Type())
			if d.Type().IsRegular() {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				_, _ = h.Write(b)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestNamedIdentityFreshProcessReadOnly(t *testing.T) {
	binary := buildGroveBinary(t)
	isolateLifecycleHome(t)
	pool := t.TempDir()
	repo, checkout := namedProcessFixture(t, pool, "sample", "Feature_one", "example.test")
	fake := t.TempDir()
	marker := filepath.Join(fake, "called")
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), "#!/bin/sh\ntouch \"$NAMED_MARKER\"\nexit 97\n")
	if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	env := append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "NAMED_MARKER="+marker, "DOCKER_HOST=unix:///missing/docker.sock", "GIT_DIR=/missing/git", "GIT_WORK_TREE=/wrong/checkout", "GIT_COMMON_DIR=/missing/common", "GIT_CONFIG_COUNT=1", "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME=wrong-agent-99", "GROVE_CHECKOUT_DOMAIN=wrong.example.test", "GROVE_LOG="+filepath.Join(os.Getenv("HOME"), "explicit.log"))
	before := namedTreeHash(t, os.Getenv("HOME"), repo, pool)
	for _, args := range [][]string{{"identity", "--json"}, {"--check-update", "identity", "--json"}, {"identity", "--unknown"}, {"--unknown", "identity"}, {"identity", "extra"}} {
		cmd := exec.Command(binary, args...)
		cmd.Dir = filepath.Join(checkout, "sub")
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		invalid := strings.Contains(strings.Join(args, " "), "unknown") || args[len(args)-1] == "extra"
		if invalid {
			if err == nil || len(out) != 0 || !json.Valid(stderr.Bytes()) {
				t.Fatalf("invalid input %v: %v %s %s", args, err, out, stderr.Bytes())
			}
			continue
		}
		var id docker.CheckoutIdentityResult
		if err != nil || stderr.Len() != 0 || json.Unmarshal(out, &id) != nil || id.Checkout.Path != checkout || id.Checkout.Name != "Feature_one" || id.DNS.Domain != "feature-one.example.test" || id.DNS.Prefix != "feature-one." {
			t.Fatalf("identity: %v %s %s", err, out, stderr.Bytes())
		}
	}
	if after := namedTreeHash(t, os.Getenv("HOME"), repo, pool); after != before {
		t.Fatal("identity mutated project, home or pool")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("identity queried Docker")
	}
}

func TestNamedRoutingFreshProcessContention(t *testing.T) {
	binary := buildGroveBinary(t)
	for _, scenario := range []string{"success", "compose-failure", "parent-killed"} {
		t.Run(scenario, func(t *testing.T) {
			isolateLifecycleHome(t)
			pool, gate, fake := t.TempDir(), t.TempDir(), t.TempDir()
			_, a := namedProcessFixture(t, pool, "sample-a", "feature", "example.test")
			_, b := namedProcessFixture(t, t.TempDir(), "sample-b", "feature", "example.test")
			testhelper.WriteFile(t, filepath.Join(fake, "docker"), `#!/bin/sh
case "$1" in
 context) echo unix:///fixture/docker.sock; exit 0;;
 ps) exit 0;;
 compose)
  printf '%s\n' "$GROVE_CHECKOUT_DOMAIN" "$GROVE_CHECKOUT_DNS_PREFIX" "$GROVE_CHECKOUT_DNS_SUFFIX" > "$NAMED_GATE/identity"
  touch "$NAMED_GATE/entered"
  while [ ! -f "$NAMED_GATE/release" ]; do sleep 0.01; done
  if [ "$NAMED_FAIL" = 1 ]; then exit 1; fi
  exit 0;;
esac
exit 97
`)
			if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
				t.Fatal(err)
			}
			env := append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "NAMED_GATE="+gate, "DOCKER_HOST=unix:///fixture/docker.sock", "DOCKER_CONTEXT=", "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME=wrong-agent-99", "GROVE_CHECKOUT_DOMAIN=wrong.example.test")
			firstEnv := append([]string(nil), env...)
			if scenario == "compose-failure" {
				firstEnv = append(firstEnv, "NAMED_FAIL=1")
			}
			first := startTransaction(t, binary, filepath.Join(a, "sub"), firstEnv, "up", "--isolated")
			release := func() { testhelper.WriteFile(t, filepath.Join(gate, "release"), "") }
			t.Cleanup(release)
			waitTransaction(t, func() bool { _, err := os.Stat(filepath.Join(gate, "entered")); return err == nil })
			if scenario == "parent-killed" {
				if err := first.cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				finishTransaction(t, first, true)
			}
			second := startTransaction(t, binary, filepath.Join(b, "sub"), env, "up", "--isolated")
			waitTransaction(t, func() bool { return strings.Contains(second.text(), "Waiting for another Grove lifecycle operation") })
			routes := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "routing.json")
			before := namedTreeHash(t, routes)
			release()
			if scenario != "parent-killed" {
				finishTransaction(t, first, scenario == "compose-failure")
			}
			finishTransaction(t, second, true)
			if !strings.Contains(second.text(), "domain collision") {
				t.Fatal(second.text())
			}
			if namedTreeHash(t, routes) != before {
				t.Fatal("failed competitor changed routing claim")
			}
			identity, _ := os.ReadFile(filepath.Join(gate, "identity"))
			if string(identity) != "feature.example.test\nfeature.\n.feature\n" {
				t.Fatalf("template env: %s", identity)
			}
			// Same owner resumes after failure/interruption; numeric project stays fixed.
			retry := startTransaction(t, binary, a, env, "up")
			finishTransaction(t, retry, false)
			if namedTreeHash(t, routes) != before {
				t.Fatal("retry changed stable name")
			}
		})
	}
}

func TestNamedRoutingOlderClientCompatibility(t *testing.T) {
	old := os.Getenv("GROVE_TEST_COMPAT_BINARY")
	if old == "" {
		t.Skip("exact pinned predecessor required")
	}
	binary := buildGroveBinary(t)
	isolateLifecycleHome(t)
	pool := t.TempDir()
	_, checkout := namedProcessFixture(t, pool, "sample", "feature", "example.test")
	fake := t.TempDir()
	testhelper.WriteFile(t, filepath.Join(fake, "docker"), "#!/bin/sh\ncase \"$1\" in context) echo unix:///fixture/docker.sock;; ps|compose) exit 0;; *) exit 97;; esac\n")
	if err := os.Chmod(filepath.Join(fake, "docker"), 0755); err != nil {
		t.Fatal(err)
	}
	env := append(slotDiscoveryEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKER_HOST=unix:///fixture/docker.sock", "DOCKER_CONTEXT=")
	p := startTransaction(t, binary, checkout, env, "up", "--isolated")
	finishTransaction(t, p, false)
	routes := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "routing.json")
	before := namedTreeHash(t, routes)
	legacy := testhelper.SetupRailsFixture(t)
	legacyPool := t.TempDir()
	transactionConfig(t, legacy, legacyPool, "legacy", "stacks/template.yml")
	testhelper.WriteFile(t, filepath.Join(legacyPool, "stacks", "template.yml"), "services: {}\n")
	for _, args := range [][]string{{"up", "--isolated"}, {"down"}} {
		p := startTransaction(t, old, legacy, env, args...)
		finishTransaction(t, p, false)
		if namedTreeHash(t, routes) != before {
			t.Fatal("older client changed name registry")
		}
	}
	// Compatibility is intentional, not old-client DNS enforcement.
	data, err := os.ReadFile(filepath.Join(filepath.Dir(routes), "claims.json"))
	if err != nil {
		t.Fatal(err)
	}
	var registry struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(data, &registry) != nil || registry.Version != 1 {
		t.Fatalf("slot registry upgraded: %s", data)
	}
}

func TestNamedRoutingRealDocker(t *testing.T) {
	requireDocker(t)
	binary := buildGroveBinary(t)
	isolateLifecycleHome(t)
	pool := t.TempDir()
	ns := fmt.Sprintf("grove-named-%x", sha256.Sum256([]byte(pool)))[:28]
	base := "example.test"
	repoA, a := namedProcessFixture(t, pool, ns+"-a", "feature", base)
	_, b := namedProcessFixture(t, pool, ns+"-b", "other", base)
	poolC := t.TempDir()
	repoC, c := namedProcessFixture(t, poolC, ns+"-c", "feature", base)
	env := append(slotDiscoveryEnv(), "AGENT_SLOT=99", "COMPOSE_PROJECT_NAME=wrong-agent-99", "GROVE_CHECKOUT_DOMAIN=wrong.example.test", "GROVE_CHECKOUT_DNS_PREFIX=wrong.", "BC_DOMAIN=wrong.example.test")
	dockerRun := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker %v: %v %s %s", args, err, out, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	sentinel := dockerRun("run", "-d", "--name", ns+"-sentinel", "alpine:3.22", "sleep", "600")
	t.Cleanup(func() { dockerRun("rm", "-f", sentinel) })
	beforeSentinel := dockerRun("inspect", "--format", "{{.Id}} {{.State.StartedAt}}", sentinel)
	for _, item := range []struct{ project, pool, source string }{{ns + "-a", pool, a}, {ns + "-b", pool, b}, {ns + "-c", poolC, c}} {
		file := filepath.Join(item.pool, item.project, "template.yml")
		template := fmt.Sprintf(`services:
  app:
    image: alpine:3.22
    container_name: %s-slot-${AGENT_SLOT}
    command: [sleep, '600']
    stop_grace_period: 1s
    environment:
      ROUTE_DOMAIN: ${GROVE_CHECKOUT_DOMAIN:?required}
      ROUTE_PREFIX: ${GROVE_CHECKOUT_DNS_PREFIX}
      ROUTE_SUFFIX: ${GROVE_CHECKOUT_DNS_SUFFIX}
      ROUTE_NAME: ${GROVE_CHECKOUT_NAME}
    volumes:
      - type: bind
        source: ${APP_DIR}
        target: /transaction-checkout
`, item.project)
		testhelper.WriteFile(t, file, template)
		for slot := 1; slot <= 5; slot++ {
			t.Cleanup(func() {
				cmd := exec.Command("docker", "compose", "-p", fmt.Sprintf("%s-agent-%d", item.project, slot), "-f", file, "down", "--timeout", "1")
				cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+item.source, fmt.Sprintf("AGENT_SLOT=%d", slot), "GROVE_CHECKOUT_DOMAIN=cleanup.example.test")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("fixture cleanup: %v %s", err, out)
				}
			})
		}
	}
	run := func(root string, fail bool, args ...string) *transactionProcess {
		t.Helper()
		p := startTransaction(t, binary, filepath.Join(root, "sub"), env, args...)
		finishTransaction(t, p, fail)
		return p
	}
	resolve := func(root, state string) string {
		t.Helper()
		cmd := exec.Command(binary, "resolve", "--json", "--service", "app")
		cmd.Dir = root
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var r docker.RuntimeResolution
		if err != nil || json.Unmarshal(out, &r) != nil || r.State != state {
			t.Fatalf("resolve: %v %s %s", err, out, stderr.String())
		}
		if r.Runtime == nil {
			return ""
		}
		return r.Runtime.ContainerID
	}
	started := run(a, false, "up", "--isolated")
	if !strings.Contains(started.text(), "https://app.feature.example.test") {
		t.Fatal(started.text())
	}
	id := resolve(a, "running")
	if content := dockerRun("exec", id, "cat", "/transaction-checkout/sub/file"); content != "fixture" {
		t.Fatal("checkout bind did not match")
	}
	checkDomain := func(id, domain string) {
		t.Helper()
		raw := dockerRun("inspect", "--format", "{{json .Config.Env}}", id)
		var values []string
		if json.Unmarshal([]byte(raw), &values) != nil {
			t.Fatal(raw)
		}
		if !strings.Contains(strings.Join(values, "\n"), "ROUTE_DOMAIN="+domain) {
			t.Fatal(raw)
		}
	}
	checkDomain(id, "feature.example.test")
	if output := run(a, false, "ps", "--json").text(); !strings.Contains(output, "https://app.feature.example.test") {
		t.Fatal(output)
	}
	run(a, false, "up")
	if resolve(a, "running") != id {
		t.Fatal("repeat startup replaced container")
	}
	testhelper.RunGit(t, a, "checkout", "-b", "another-branch")
	run(a, false, "up")
	if resolve(a, "running") != id {
		t.Fatal("branch switch changed route/runtime")
	}
	routes := filepath.Join(os.Getenv("HOME"), ".config", "grove", "lifecycle", "routing.json")
	namesBefore := namedTreeHash(t, routes)
	run(c, true, "up", "--isolated")
	if namedTreeHash(t, routes) != namesBefore {
		t.Fatal("domain collision changed names")
	}
	run(a, false, "down")
	run(a, false, "down")
	resolve(a, "missing")
	if namedTreeHash(t, routes) != namesBefore {
		t.Fatal("down freed name")
	}
	run(b, false, "up", "--isolated")
	bID := resolve(b, "running")
	run(a, false, "up")
	resumed := resolve(a, "running")
	checkDomain(resumed, "feature.example.test")
	if slot := transactionSlot(t, pool, ns+"-a/template.yml"); slot != 2 {
		t.Fatalf("expected slot reallocation: %d", slot)
	}
	// Exact domain, not alias or pool alone: a distinct configured base is allowed.
	configC := filepath.Join(repoC, ".grove", "config.toml")
	data, _ := os.ReadFile(configC)
	testhelper.WriteFile(t, configC, strings.ReplaceAll(string(data), "example.test", "other.test"))
	run(c, false, "up", "--isolated")
	checkDomain(resolve(c, "running"), "feature.other.test")
	// Naming/base drift cannot reinterpret a recorded teardown.
	configA := filepath.Join(repoA, ".grove", "config.toml")
	original, _ := os.ReadFile(configA)
	testhelper.WriteFile(t, configA, strings.ReplaceAll(string(original), "example.test", "changed.test"))
	run(a, true, "down")
	if resolve(a, "running") != resumed {
		t.Fatal("drift refusal changed runtime")
	}
	testhelper.WriteFile(t, configA, string(original))
	if resolve(b, "running") != bID {
		t.Fatal("other slot changed")
	}
	if dockerRun("inspect", "--format", "{{.Id}} {{.State.StartedAt}}", sentinel) != beforeSentinel {
		t.Fatal("sentinel changed")
	}
	for _, root := range []string{a, b, c} {
		run(root, false, "down")
	}
	// Actual Compose parse failure cannot release the stable name or retry slot.
	templateA := filepath.Join(pool, ns+"-a", "template.yml")
	validTemplate, _ := os.ReadFile(templateA)
	testhelper.WriteFile(t, templateA, "services: [invalid\n")
	namesBefore = namedTreeHash(t, routes)
	run(a, true, "up")
	if namedTreeHash(t, routes) != namesBefore {
		t.Fatal("Compose failure released name")
	}
	testhelper.WriteFile(t, templateA, string(validTemplate))
	run(a, false, "up")
	checkDomain(resolve(a, "running"), "feature.example.test")
	run(a, false, "down")
	// Shared main receives the root domain even with stale isolated exports.
	testhelper.WriteFile(t, filepath.Join(repoA, "sub", "file"), "fixture")
	refused := run(repoA, true, "up", "--isolated")
	if !strings.Contains(refused.text(), "refuses isolated main") {
		t.Fatal(refused.text())
	}
	sharedProject := ns + "-shared"
	sharedFile := filepath.Join(pool, "compose.yaml")
	testhelper.WriteFile(t, sharedFile, "name: "+sharedProject+"\n"+strings.Replace(string(validTemplate), ns+"-a-slot-${AGENT_SLOT}", ns+"-shared", 1))
	t.Cleanup(func() {
		cmd := exec.Command("docker", "compose", "-p", sharedProject, "-f", sharedFile, "down", "--timeout", "1")
		cmd.Env = append(slotDiscoveryEnv(), "APP_DIR="+repoA, "GROVE_CHECKOUT_DOMAIN=example.test")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("shared fixture cleanup: %v %s", err, out)
		}
	})
	run(repoA, false, "up")
	sharedID := dockerRun("ps", "-q", "--filter", "label=com.docker.compose.project="+sharedProject)
	if sharedID == "" {
		t.Fatal("shared startup used stale inherited project")
	}
	checkDomain(sharedID, "example.test")
	if dockerRun("inspect", "--format", "{{.Id}} {{.State.StartedAt}}", sentinel) != beforeSentinel {
		t.Fatal("sentinel changed after recovery/shared startup")
	}
}
