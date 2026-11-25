package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/lost-in-the/grove/internal/cli"
	"github.com/lost-in-the/grove/internal/cmdexec"
	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/hooks"
	"github.com/lost-in-the/grove/internal/worktree"
)

// agentExternalStrategy implements the docker mode for agent worktrees that run
// independent stacks (not sharing the main compose services).
type agentExternalStrategy struct {
	routing          *CheckoutIdentityResult
	cfg              *config.Config
	ext              *config.ExternalComposeConfig
	agent            *config.AgentStackConfig
	slots            *SlotManager
	lifecyclePath    string
	lifecycleSlot    int
	transaction      *lifecycleTransaction
	lifecycleContext context.Context
}

func newAgentExternalStrategy(cfg *config.Config) *agentExternalStrategy {
	ext := cfg.Plugins.Docker.External
	agent := ext.Agent

	maxSlots := agent.MaxSlots
	if maxSlots <= 0 {
		maxSlots = 5
	}

	return &agentExternalStrategy{
		cfg:   cfg,
		ext:   ext,
		agent: agent,
		slots: NewSlotManager(agentSlotsFile(ext), maxSlots),
	}
}

// agentSlotsFile returns the slot ledger path: next to the agent template,
// which is relative to the compose directory unless template_path is absolute.
func agentSlotsFile(ext *config.ExternalComposeConfig) string {
	templateDir := filepath.Dir(ext.Agent.TemplatePath)
	if filepath.IsAbs(ext.Agent.TemplatePath) {
		return filepath.Join(templateDir, ".slots.json")
	}
	return filepath.Join(resolveComposePath(ext.Path), templateDir, ".slots.json")
}

// OnPreSwitch is a no-op for agent mode — agent stacks are independent.
func (s *agentExternalStrategy) OnPreSwitch(_ *hooks.Context) error {
	return nil
}

// OnPostSwitch emits COMPOSE_PROJECT_NAME and the configured env_var for the
// agent stack assigned to this worktree, so the user's shell always has the
// correct project name and worktree path after switching.
func (s *agentExternalStrategy) OnPostSwitch(ctx *hooks.Context) error {
	if ctx.WorktreePath == "" {
		return nil
	}
	wtName := filepath.Base(ctx.WorktreePath)
	slot, err := s.slots.FindSlot(wtName)
	if err != nil {
		// Slots file unreadable or malformed — surface so the user knows to
		// investigate rather than silently routing compose commands to the
		// wrong project. Don't block the switch on it.
		fmt.Fprintf(os.Stderr, "warning: could not read agent slots: %v\n", err)
		return nil
	}
	if slot == 0 {
		// Agent mode must not move the stack a human is using, so there is
		// nothing to bring here. Say so: otherwise the switch looks successful
		// while the stack stays on another worktree.
		s.warnNoIsolatedStack(ctx.WorktreePath)
		return nil
	}
	cli.EnvDirective("COMPOSE_PROJECT_NAME", s.composeProjectName(slot))
	if s.ext.EnvVar != "" {
		cli.EnvDirective(s.ext.EnvVar, ctx.WorktreePath)
	}
	return nil
}

// warnNoIsolatedStack reports on stderr (stdout carries JSON and shell
// directives) that a switch in agent mode left the stack where it was.
func (s *agentExternalStrategy) warnNoIsolatedStack(worktreePath string) {
	wtName := filepath.Base(worktreePath)
	composePath := s.composePath()
	envValue := readEnvVar(composePath, s.ext.EnvFileName(), s.ext.EnvVar)

	if pathMatchesEnv(worktreePath, envValue, composePath) {
		fmt.Fprintf(os.Stderr, "agent mode: '%s' has no isolated stack, but the stack is already on '%s'.\n", wtName, wtName)
		return
	}

	configured := ""
	if envValue != "" {
		resolved := envValue
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(composePath, resolved)
		}
		configured = fmt.Sprintf(" (it is on '%s')", filepath.Base(filepath.Clean(resolved)))
	}
	fmt.Fprintf(os.Stderr, "agent mode: '%s' has no isolated stack. The stack was not brought here%s.\n", wtName, configured)
	fmt.Fprintln(os.Stderr, "Run `grove up --isolated` here to start an isolated stack.")
}

// OnPostCreate is a no-op. File setup is worktree.SetupFiles, run by
// worktree.Bootstrap for every create and adopt path whenever the config has
// [plugins.docker.external].
func (s *agentExternalStrategy) OnPostCreate(_ *hooks.Context) error {
	return nil
}

// Up starts a persistent agent stack for the worktree (full stack mode).
func (s *agentExternalStrategy) Up(worktreePath string, detach bool) error {
	if namedRouting(s.cfg) != nil && (s.transaction == nil || s.routing == nil) {
		return fmt.Errorf("named routing requires coordinated checkout startup")
	}
	wtName := filepath.Base(worktreePath)
	composePath := s.composePath()

	// Ground-truth occupancy across the whole shared stack, not just this
	// grove project's own .slots.json — a slot this project has never heard
	// of can already be running under a different grove project's compose
	// namespace if [plugins.docker.external].path is shared between them
	// (#147). Unknown occupancy must block allocation.
	// Excludes foreign slots whether their containers are running or merely
	// stopped-but-not-removed — a pinned container_name conflicts with a new
	// `docker compose up` either way (see stackOccupants/foreignOccupants).
	occupants, err := stackOccupants(composePath, s.agent.TemplatePath)
	if err != nil {
		return fmt.Errorf("failed to discover stack occupancy: %w", err)
	}
	foreign := foreignOccupants(occupants, s.cfg.ProjectName)
	excluded := make(map[int]bool, len(foreign))
	for slot := range foreign {
		excluded[slot] = true
	}

	var slot int
	if s.lifecyclePath != "" {
		for occupied := range occupants {
			if occupied != s.lifecycleSlot {
				excluded[occupied] = true
			}
		}
		if s.transaction != nil {
			slot, err = s.transaction.allocate(s.lifecyclePath, excluded)
		} else {
			slot, err = s.slots.allocateCheckout(s.lifecyclePath, excluded)
		}
	} else {
		slot, err = s.slots.AllocateExcluding(wtName, excluded)
	}
	if err != nil {
		return fmt.Errorf("failed to allocate agent slot: %w", err)
	}

	projectName := s.composeProjectName(slot)
	cli.EnvDirective("COMPOSE_PROJECT_NAME", projectName)
	if s.ext.EnvVar != "" {
		cli.EnvDirective(s.ext.EnvVar, worktreePath)
	}
	templatePaths := s.resolveTemplatePaths()

	// Check that the required external Docker network exists (if configured)
	if s.agent.Network != "" {
		if err := checkDockerNetwork(s.agent.Network); err != nil {
			_ = s.releaseStartupSlot(wtName, slot)
			return err
		}
	}

	// Show slot usage
	active, _ := s.slots.ListActive()
	fmt.Fprintf(os.Stderr, "Using slot %d/%d", slot, s.slots.maxSlots)
	if len(active) > 1 {
		fmt.Fprintf(os.Stderr, " (%d active)", len(active))
	}
	fmt.Fprintln(os.Stderr)

	// Warn about memory if possible
	warnMemoryUsage(len(active))

	env := s.agentEnv(worktreePath, slot)

	args := []string{"up"}
	if detach {
		args = append(args, "-d")
	}
	args = append(args, s.agent.Services...)

	stderrScan := newUnsetVarScanWriter(os.Stderr)
	cmd := agentComposeCommand(composePath, templatePaths, projectName, env, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = stderrScan
	run := cmd.Run
	if s.transaction != nil {
		run = func() error { return s.transaction.run(s.lifecycleContext, cmd) }
	}
	if err := run(); err != nil {
		stderrScan.Flush()
		if holder, ok := s.foreignSlotHolder(composePath, slot, projectName); ok {
			if s.lifecyclePath != "" {
				return fmt.Errorf("slot %d is held by compose project %q; reservation retained, reconcile ownership before retry: %w", slot, holder, err)
			}
			// The pre-allocation occupancy check missed this — most likely a
			// race where the other grove project started its stack in the
			// gap between our check and `docker compose up`. Release so a
			// retry picks a different slot instead of failing the same way
			// forever (#147). This specific cause wins over the generic
			// unset-variable enrichment below.
			_ = s.releaseStartupSlot(wtName, slot)
			return fmt.Errorf("slot %d is already in use by compose project %q — "+
				"another grove project mounting this shared stack holds it; "+
				"run 'grove up' again to retry with a different slot: %w", slot, holder, err)
		}
		return enrichAgentStackStartError(stderrScan.UnsetVars(), env, err)
	}

	fmt.Fprintf(os.Stderr, "Agent stack started (slot %d)\n", slot)
	if s.agent.URLPattern != "" {
		if url := formatNamedAgentURL(s.agent.URLPattern, slot, s.routing); url != "" {
			fmt.Fprintf(os.Stderr, "Available at: %s\n", url)
		}
	}

	return nil
}

// Down stops and removes a persistent agent stack.
func (s *agentExternalStrategy) Down(worktreePath string) error {
	if namedRouting(s.cfg) != nil {
		return fmt.Errorf("named routing requires coordinated checkout lifecycle operations")
	}
	wtName := filepath.Base(worktreePath)

	slot, err := s.slots.FindSlot(wtName)
	if err != nil {
		return fmt.Errorf("failed to find agent slot: %w", err)
	}
	if slot == 0 {
		return fmt.Errorf("no agent stack running for worktree %q", wtName)
	}

	projectName := s.composeProjectName(slot)
	templatePaths := s.resolveTemplatePaths()
	composePath := s.composePath()

	env := s.agentEnv(worktreePath, slot)

	cmd := agentComposeCommand(composePath, templatePaths, projectName, env, "down")
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to stop agent stack: %w", err)
	}

	if err := s.slots.Release(wtName); err != nil {
		return fmt.Errorf("failed to release agent slot: %w", err)
	}

	fmt.Fprintf(os.Stderr, "Agent stack stopped (slot %d)\n", slot)
	return nil
}

// agentCtx holds the resolved context needed to run agent compose commands.
type agentCtx struct {
	composePath   string
	templatePaths []string
	projectName   string
	env           []string
	wtName        string
}

// agentContext resolves compose paths, project name, and base env for a worktree.
// Uses an existing slot if allocated; falls back to the ephemeral project name.
func (s *agentExternalStrategy) agentContext(worktreePath string) agentCtx {
	wtName := filepath.Base(worktreePath)
	slot, _ := s.slots.FindSlot(wtName)
	return agentCtx{
		composePath:   s.composePath(),
		templatePaths: s.resolveTemplatePaths(),
		projectName:   s.composeProjectName(slot),
		env:           s.agentEnv(worktreePath, slot),
		wtName:        wtName,
	}
}

// Run executes a command in an ephemeral container using the agent compose project.
func (s *agentExternalStrategy) Run(worktreePath string, service string, command string, hookEnv []string) error {
	if namedRouting(s.cfg) != nil {
		return fmt.Errorf("named routing requires coordinated checkout lifecycle operations")
	}
	ac := s.agentContext(worktreePath)

	env := ac.env
	// Add TEST_ENV_NUMBER for test commands
	if isTestCommand(command) {
		envNum := worktree.TestEnvNumber(ac.wtName)
		env = append(env, fmt.Sprintf("TEST_ENV_NUMBER=%d", envNum))
	}

	runArgs := append([]string{"run", "--rm"}, dockerEnvArgs(hookEnv)...)
	runArgs = append(runArgs, service, "bash", "-cil", command)
	cmd := agentComposeCommand(ac.composePath, ac.templatePaths, ac.projectName, env, runArgs...)
	return runWithErrorTranslation(cmd, s.cfg.Test.IncludeDepsValue())
}

// Exec runs a command in an already-running agent container.
func (s *agentExternalStrategy) Exec(worktreePath string, service string, command string, hookEnv []string) error {
	if namedRouting(s.cfg) != nil {
		return fmt.Errorf("named routing requires coordinated checkout lifecycle operations")
	}
	ac := s.agentContext(worktreePath)

	env := ac.env
	if isTestCommand(command) {
		envNum := worktree.TestEnvNumber(ac.wtName)
		env = append(env, fmt.Sprintf("TEST_ENV_NUMBER=%d", envNum))
	}

	execArgs := append([]string{"exec"}, dockerEnvArgs(hookEnv)...)
	execArgs = append(execArgs, service, "bash", "-cil", command)
	cmd := agentComposeCommand(ac.composePath, ac.templatePaths, ac.projectName, env, execArgs...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// Logs tails logs for agent-specific containers.
func (s *agentExternalStrategy) Logs(worktreePath string, service string, follow bool) error {
	ac := s.agentContext(worktreePath)

	args := []string{"logs"}
	if follow {
		args = append(args, "-f")
	}
	if service != "" {
		args = append(args, service)
	} else {
		args = append(args, s.agent.Services...)
	}

	cmd := agentComposeCommand(ac.composePath, ac.templatePaths, ac.projectName, ac.env, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// Restart restarts agent containers.
func (s *agentExternalStrategy) Restart(worktreePath string, service string) error {
	if namedRouting(s.cfg) != nil {
		return fmt.Errorf("named routing requires coordinated checkout lifecycle operations")
	}
	ac := s.agentContext(worktreePath)

	args := []string{"restart"}
	if service != "" {
		args = append(args, service)
	} else {
		args = append(args, s.agent.Services...)
	}

	cmd := agentComposeCommand(ac.composePath, ac.templatePaths, ac.projectName, ac.env, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// composeProjectName returns the compose project name for a given slot.
func (s *agentExternalStrategy) composeProjectName(slot int) string {
	return agentComposeProjectName(s.cfg.ProjectName, slot)
}

// foreignSlotHolder re-queries stack occupancy after a `docker compose up`
// failure to find out whether the failure was actually a cross-project slot
// conflict (#147) — a container-name collision reports as an opaque docker
// daemon error otherwise. Returns the holding compose project name and
// ok=true only when the slot is confirmed held by a project other than
// ownProjectName; ok=false covers both "not a conflict" and "occupancy
// couldn't be determined" so callers fall back to the original error.
func (s *agentExternalStrategy) foreignSlotHolder(composePath string, slot int, ownProjectName string) (string, bool) {
	occupants, err := stackOccupants(composePath, s.agent.TemplatePath)
	if err != nil {
		return "", false
	}
	occ, ok := occupants[slot]
	if !ok || occ.Project == ownProjectName {
		return "", false
	}
	return occ.Project, true
}

// agentComposeProjectName is the shared naming logic used by both the strategy
// and the public AgentComposeProjectName function.
func agentComposeProjectName(projectName string, slot int) string {
	if projectName == "" {
		projectName = "grove"
	}
	if slot > 0 {
		return fmt.Sprintf("%s-agent-%d", projectName, slot)
	}
	return fmt.Sprintf("%s-agent-ephemeral", projectName)
}

// composePath returns the resolved absolute path to the external compose directory.
func (s *agentExternalStrategy) composePath() string {
	return resolveComposePath(s.ext.Path)
}

// resolveTemplatePaths returns the absolute paths to the agent compose template
// and its overlays in declared order. The base template is always element 0,
// followed by each overlay. Relative paths are joined against the compose
// directory; absolute paths are returned as-is.
func (s *agentExternalStrategy) resolveTemplatePaths() []string {
	composeDir := s.composePath()
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(composeDir, p)
	}
	paths := make([]string, 0, 1+len(s.agent.TemplateOverlays))
	paths = append(paths, resolve(s.agent.TemplatePath))
	for _, overlay := range s.agent.TemplateOverlays {
		paths = append(paths, resolve(overlay))
	}
	return paths
}

// agentEnv builds the environment variables for agent compose commands.
func (s *agentExternalStrategy) agentEnv(worktreePath string, slot int) []string {
	env := []string{
		s.ext.EnvVar + "=" + worktreePath,
	}
	if s.routing != nil {
		env = append(env, s.routing.env()...)
	}
	if slot > 0 {
		env = append(env, fmt.Sprintf("AGENT_SLOT=%d", slot))
	}
	if s.agent.ExportGitMetadata != nil && *s.agent.ExportGitMetadata {
		// agentEnv backs Up, Down, Run, and Exec, so this resolves on every
		// agent-stack compose command, not just start. That's intentional:
		// docker compose re-interpolates the template on every invocation, so
		// if the template references ${GROVE_SLOT_GIT_SHA}/${GROVE_SLOT_GIT_BRANCH},
		// down/exec/run must export the same variables Up() did or compose
		// would warn about unset variables and render a different config than
		// what's actually running. Scoping this to Up() would be the bug.
		sha, branch := slotGitMetadata(worktreePath)
		env = append(env, "GROVE_SLOT_GIT_SHA="+sha, "GROVE_SLOT_GIT_BRANCH="+branch)
	}
	return env
}

// slotGitMetadata resolves the host-side git SHA and branch for a slot's
// worktree path. Grove is the only component in the agent-stack pipeline that
// both knows the slot's worktree path and runs on the host: mise evaluates
// per-directory rather than per-slot, and an in-container `git` invocation
// fails because a linked worktree's .git file points outside the container's
// mount. This is advisory metadata for the container's environment, so a
// resolution failure is logged and degrades to an empty string rather than
// failing stack start.
//
// branch is empty on a detached HEAD (`git rev-parse --abbrev-ref HEAD`
// reports the literal string "HEAD" in that case, which isn't a real branch
// name) — sha is still populated so the commit is identifiable either way.
func slotGitMetadata(worktreePath string) (sha, branch string) {
	shaOut, err := cmdexec.Output(context.TODO(), "git", []string{"-C", worktreePath, "rev-parse", "HEAD"}, "", cmdexec.GitLocal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not resolve slot git SHA for %s: %v\n", worktreePath, err)
	} else {
		sha = strings.TrimSpace(string(shaOut))
	}

	branchOut, err := cmdexec.Output(context.TODO(), "git", []string{"-C", worktreePath, "rev-parse", "--abbrev-ref", "HEAD"}, "", cmdexec.GitLocal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not resolve slot git branch for %s: %v\n", worktreePath, err)
	} else if b := strings.TrimSpace(string(branchOut)); b != "HEAD" {
		branch = b
	}

	return sha, branch
}

// resolveComposePath resolves ~ in a compose directory path. Configs loaded
// through internal/config.Load already have absolute paths, so this function
// is a no-op for those callers. It remains for correctness in edge cases where
// a caller constructs an ExternalComposeConfig directly (e.g. tests or future
// callers that bypass config.Load) and passes a ~/-prefixed path.
func resolveComposePath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	return path
}

// agentComposeCommand creates a docker compose command with one -f flag per
// template file (in order) and a -p project flag. The base template plus any
// overlays merge via docker compose's standard `-f a.yml -f b.yml` semantics.
func agentComposeCommand(composePath string, templateFiles []string, projectName string, env []string, args ...string) *exec.Cmd {
	cmdArgs := make([]string, 0, 3+2*len(templateFiles)+len(args))
	cmdArgs = append(cmdArgs, "compose")
	for _, tmpl := range templateFiles {
		cmdArgs = append(cmdArgs, "-f", tmpl)
	}
	cmdArgs = append(cmdArgs, "-p", projectName)
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = composePath
	cmd.Env = routingComposeEnvironment(env)
	return cmd
}

// checkDockerNetwork verifies that the named external Docker network exists.
func checkDockerNetwork(networkName string) error {
	output, err := cmdexec.Output(context.TODO(), "docker", []string{"network", "ls", "--format", "{{.Name}}"}, "", cmdexec.Docker)
	if err != nil {
		return fmt.Errorf("failed to list Docker networks: %w", err)
	}

	for _, line := range strings.Split(string(output), "\n") {
		if strings.TrimSpace(line) == networkName {
			return nil
		}
	}

	return fmt.Errorf("main infrastructure must be running: Docker network %q not found\nEnsure the shared compose stack is running first", networkName)
}

// estimatedRAMPerStack is the approximate RAM per full agent stack in GB.
const estimatedRAMPerStack = 1.5

// warnMemoryUsage prints a warning if system memory is low relative to active stacks.
// This is best-effort — silently does nothing if memory info is unavailable.
func warnMemoryUsage(activeStacks int) {
	totalGB := totalSystemMemoryGB()
	if totalGB <= 0 {
		return
	}

	estimatedUsage := float64(activeStacks) * estimatedRAMPerStack
	// Rough estimate: base system + main stack needs ~8GB
	available := totalGB - 8.0 - estimatedUsage

	if available < 2.0 {
		fmt.Fprintf(os.Stderr, "Warning: low memory — %.0fGB total with %d active stack(s)\n", totalGB, activeStacks)
		fmt.Fprintf(os.Stderr, "  Consider stopping unused stacks with 'grove down'\n")
	}
}

// totalSystemMemoryGB returns total system RAM in GB, or 0 if unavailable.
func totalSystemMemoryGB() float64 {
	switch runtime.GOOS {
	case "darwin":
		return darwinMemoryGB()
	case "linux":
		return linuxMemoryGB()
	default:
		return 0
	}
}

func darwinMemoryGB() float64 {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0
	}
	bytes, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0
	}
	return float64(bytes) / (1024 * 1024 * 1024)
}

func linuxMemoryGB() float64 {
	out, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return float64(kb) / (1024 * 1024)
	}
	return 0
}

func (s *agentExternalStrategy) releaseStartupSlot(name string, slot int) error {
	if s.lifecyclePath != "" {
		// Keep exact identity across failed startup; down can release it safely.
		return nil
	}
	return s.slots.Release(name)
}
