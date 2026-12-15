package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/lost-in-the/grove/internal/config"
	"github.com/lost-in-the/grove/internal/hooks"
)

// dockerAvailable caches the result of looking up docker in PATH. Repeated
// Plugin.Init calls (e.g. across multiple commands sharing a process or
// tests) would otherwise burn an exec.LookPath each time. Only the docker
// CLI (compose v2) counts — the standalone docker-compose v1 binary is EOL
// and no longer supported (issue #107).
var (
	dockerAvailableOnce   sync.Once
	dockerAvailableResult bool
)

func dockerAvailable() bool {
	dockerAvailableOnce.Do(func() {
		if _, err := exec.LookPath("docker"); err == nil {
			dockerAvailableResult = true
		}
	})
	return dockerAvailableResult
}

// ErrNoComposeFile is returned when no docker-compose file is found
var ErrNoComposeFile = errors.New("no docker-compose file found")

// modeStrategy defines the interface for local vs external docker compose behavior.
type modeStrategy interface {
	OnPreSwitch(ctx *hooks.Context) error
	OnPostSwitch(ctx *hooks.Context) error
	OnPostCreate(ctx *hooks.Context) error
	Up(worktreePath string, detach bool) error
	Down(worktreePath string) error
	Logs(worktreePath string, service string, follow bool) error
	Restart(worktreePath string, service string) error
	Run(worktreePath string, service string, command string, hookEnv []string) error
	Exec(worktreePath string, service string, command string, hookEnv []string) error
}

// Plugin implements the docker plugin for grove
type Plugin struct {
	cfg           *config.Config
	enabled       bool
	strategy      modeStrategy
	resumeOnly    bool
	forceIsolated bool
	transaction   *lifecycleTransaction
}

// New creates a new Docker plugin
func New() *Plugin {
	return &Plugin{
		enabled: true,
	}
}

// Name returns the plugin name
func (p *Plugin) Name() string {
	return "docker"
}

// Init initializes the plugin with configuration
func (p *Plugin) Init(cfg *config.Config) error {
	p.cfg = cfg

	// Check if plugin is disabled in config
	if cfg != nil && cfg.Plugins.Docker.Enabled != nil && !*cfg.Plugins.Docker.Enabled {
		p.enabled = false
		return nil
	}

	// Check if docker is available (LookPath result cached across Init calls).
	if !dockerAvailable() {
		p.enabled = false
		return fmt.Errorf("docker CLI (with compose v2) not found in PATH")
	}

	// Select strategy based on mode
	if cfg != nil && cfg.IsExternalDockerMode() {
		if (p.forceIsolated || isAgentMode(cfg)) && buildSlotManager(cfg) != nil {
			p.strategy = newAgentExternalStrategy(cfg)
		} else {
			p.strategy = newExternalStrategy(cfg)
		}
	} else {
		p.strategy = newLocalStrategy(cfg)
	}

	// Register config-hook action handlers. Idempotent (last write wins) so
	// repeated Init across tests rebinds the closure to the current plugin.
	hooks.RegisterActionHandler("docker:compose", p.composeHandler)
	hooks.RegisterActionHandler("docker:exec", p.dockerExecHandler)

	return nil
}

// RegisterHooks registers docker plugin hooks
func (p *Plugin) RegisterHooks(registry *hooks.Registry) error {
	registry.Register(hooks.EventPostSwitch, func(ctx *hooks.Context) error {
		return p.onPostSwitch(ctx)
	})

	registry.Register(hooks.EventPreSwitch, func(ctx *hooks.Context) error {
		return p.onPreSwitch(ctx)
	})

	registry.Register(hooks.EventPostCreate, func(ctx *hooks.Context) error {
		return p.onPostCreate(ctx)
	})

	registry.Register(hooks.EventPreRemove, func(ctx *hooks.Context) error {
		return p.onPreRemove(ctx)
	})

	return nil
}

// Enabled returns whether the plugin is enabled
func (p *Plugin) Enabled() bool {
	return p.enabled
}

// onPostSwitch handles the post-switch hook
func (p *Plugin) onPostSwitch(ctx *hooks.Context) error {
	if p.strategy == nil || switchHooksOff(ctx) {
		return nil
	}
	if CoordinatedLifecycle(p.cfg) {
		if !confirmSwitchAction(dockerAutoStart(p.cfg, true), ctx, promptStartContainers, true) {
			return nil
		}
		p.resumeOnly = true
		defer func() { p.resumeOnly = false }()
		return p.UpCheckout(context.Background(), ctx.WorktreePath, true)
	}
	return p.strategy.OnPostSwitch(ctx)
}

// onPreSwitch handles the pre-switch hook
func (p *Plugin) onPreSwitch(ctx *hooks.Context) error {
	if p.strategy == nil || switchHooksOff(ctx) {
		return nil
	}
	if CoordinatedLifecycle(p.cfg) {
		if !confirmSwitchAction(dockerAutoStop(p.cfg, false), ctx, promptStopContainers, false) {
			return nil
		}
		if ctx.PrevWorktreePath == "" {
			return fmt.Errorf("auto-stop requires the canonical previous checkout path")
		}
		return p.DownCheckout(context.Background(), ctx.PrevWorktreePath)
	}
	return p.strategy.OnPreSwitch(ctx)
}

// onPostCreate handles the post-create hook
func (p *Plugin) onPostCreate(ctx *hooks.Context) error {
	if p.strategy == nil {
		return nil
	}
	return p.strategy.OnPostCreate(ctx)
}

// onPreRemove handles the pre-remove hook — cleans up env vars and tears down agent stacks.
func (p *Plugin) onPreRemove(ctx *hooks.Context) error {
	if p.strategy == nil {
		return nil
	}
	if ctx.WorktreePath == "" {
		return nil
	}

	if CoordinatedLifecycle(p.cfg) {
		if guarded, ok := ctx.Data["docker_coordinated_removal"].(bool); ok && guarded {
			return nil
		}
		return fmt.Errorf("isolated removal requires the coordinated rm/trim/dashboard path; direct pre-remove teardown is refused")
	}
	if ext, ok := p.strategy.(*externalStrategy); ok {
		return ext.removeEnvVar(ctx.WorktreePath)
	}
	return nil
}

// SetIsolated forces the plugin to use the agent external strategy,
// regardless of the GROVE_AGENT_MODE env var. Used by --isolated flags.
func (p *Plugin) SetIsolated(isolated bool) {
	p.forceIsolated = isolated
}

// IsIsolated returns true if the plugin is using the agent external strategy.
func (p *Plugin) IsIsolated() bool {
	_, ok := p.strategy.(*agentExternalStrategy)
	return ok
}

// HasActiveAgentSlot checks whether the worktree at the given path has an active
// agent stack slot allocated. Used for auto-detecting isolated mode in commands
// like down, logs, and restart.
func HasActiveAgentSlot(cfg *config.Config, worktreePath string) bool {
	return FindWorktreeSlot(cfg, worktreePath) > 0
}

// FindWorktreeSlot returns the agent slot number for a worktree, or 0 if none.
func FindWorktreeSlot(cfg *config.Config, worktreePath string) int {
	sm := buildSlotManager(cfg)
	if sm == nil {
		return 0
	}
	wtName := filepath.Base(worktreePath)
	slot, _ := sm.FindSlot(wtName)
	return slot
}

// ListActiveSlots returns all currently allocated agent slots, as recorded in
// this grove project's own .slots.json. When [plugins.docker.external].path
// is shared with another grove project, this file only ever reflects slots
// THIS project allocated — it cannot see the other project's occupancy. Use
// ListStackSlots for a view that also confirms/corrects attribution against
// running containers (#147).
func ListActiveSlots(cfg *config.Config) ([]SlotInfo, error) {
	sm := buildSlotManager(cfg)
	if sm == nil {
		return nil, ErrAgentStackNotConfigured
	}
	return sm.ListActive()
}

// ErrAgentStackNotConfigured indicates no isolated stack configuration is available.
var ErrAgentStackNotConfigured = errors.New("agent stack not configured")

// StackSlotStatus is one resolved agent slot for `grove ps`, reconciling
// this grove project's own slot records with ground-truth container
// occupancy discovered across the shared external compose stack (#147).
type StackSlotStatus struct {
	URL          string
	Slot         int
	Worktree     string // this project's worktree name; empty when the slot isn't attributed to this project
	CheckoutPath string // canonical checkout path from local slot record, if verified
	Project      string // compose project currently holding the slot (may belong to a different grove project)
	Foreign      bool   // true when Project belongs to a different grove project than this one
	Held         bool   // true when the slot is set aside by a reconciliation hold
	Running      bool   // true when Project has at least one running container right now; false includes stopped containers and local reservations without containers
	Containers   int    // number of Docker containers currently present for Project (0 for a reservation with no containers)
}

// ListStackSlots returns the resolved state of every occupied agent slot for
// the shared compose stack, merging this project's local .slots.json against
// docker container occupancy so callers (`grove ps`) don't misattribute a
// slot another grove project's namespace actually holds. Docker occupancy is
// required: unknown or ambiguous occupancy returns an error rather than stale status.
func ListStackSlots(cfg *config.Config) ([]StackSlotStatus, error) {
	sm := buildSlotManager(cfg)
	if sm == nil {
		return nil, ErrAgentStackNotConfigured
	}
	tx, err := readLifecycle(cfg)
	if err != nil {
		return nil, err
	}
	if tx.registry.Pending != nil {
		return nil, fmt.Errorf("pending reconciliation; inspect grove reconcile --json")
	}
	local, err := sm.ListActive()
	if err != nil {
		return nil, err
	}

	localBySlot := make(map[int]SlotInfo, len(local))
	for _, s := range local {
		localBySlot[s.Slot] = s
	}

	composePath := resolveComposePath(cfg.Plugins.Docker.External.Path)
	occupants, err := stackOccupants(composePath, cfg.Plugins.Docker.External.Agent.TemplatePath)
	if err != nil {
		return nil, fmt.Errorf("failed to discover stack occupancy: %w", err)
	}

	slotNums := make(map[int]struct{}, len(local)+len(occupants))
	for _, s := range local {
		slotNums[s.Slot] = struct{}{}
	}
	for slot := range occupants {
		slotNums[slot] = struct{}{}
	}

	for _, h := range tx.registry.Holds {
		if h.Pool == tx.pool {
			slotNums[h.Slot] = struct{}{}
		}
	}
	result := make([]StackSlotStatus, 0, len(slotNums))
	for slot := range slotNums {
		ownProject := AgentComposeProjectName(cfg, slot)
		occupant, seen := occupants[slot]
		rec, haveLocal := localBySlot[slot]

		status := StackSlotStatus{Slot: slot}
		switch {
		case tx.held(slot, ownProject):
			status.Foreign = true
			status.Held = true
			status.Running = seen && occupant.Running
			if seen {
				status.Project = occupant.Project
				status.Containers = occupant.Containers
			}
		case seen && occupant.Project != ownProject:
			// Ground truth says a different grove project's compose stack
			// holds this slot — trust it over a possibly-stale local record.
			// It's still reported (Foreign=true) even when Running is false:
			// a stopped container with a pinned container_name still blocks
			// this project from using the slot until the holder tears it
			// down, so callers like `grove ps` should keep showing it as
			// held, just no longer implying it's live.
			status.Project = occupant.Project
			status.Foreign = true
			status.Running = occupant.Running
			status.Containers = occupant.Containers
		case seen:
			status.Project = occupant.Project
			status.Running = occupant.Running
			status.Containers = occupant.Containers
			if haveLocal {
				status.Worktree = rec.Worktree
				status.CheckoutPath = rec.CheckoutPath
			}
		case haveLocal:
			// Docker confirmed no containers for this local reservation.
			status.Worktree = rec.Worktree
			status.CheckoutPath = rec.CheckoutPath
			status.Project = ownProject
			status.Running = false
			status.Containers = 0
		default:
			continue // occupant slot with neither a local record nor a resolvable owner
		}
		if !status.Foreign {
			status.URL = AgentURL(cfg, slot)
		}
		result = append(result, status)
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Slot < result[j].Slot })
	return result, nil
}

// AgentURL derives the agent URL for a given slot from the config's URLPattern.
// Returns empty string if no pattern is configured.
func AgentURL(cfg *config.Config, slot int) string {
	if cfg == nil || cfg.Plugins.Docker.External == nil || cfg.Plugins.Docker.External.Agent == nil {
		return ""
	}
	if namedRouting(cfg) != nil {
		tx, err := readLifecycle(cfg)
		if err != nil || tx.registry.Pending != nil {
			return ""
		}
		for _, claim := range tx.registry.Claims {
			if claim.Ledger != tx.ledger || claim.Project != AgentComposeProjectName(cfg, slot) || claim.Slot != slot {
				continue
			}
			id, err := CheckoutIdentity(context.Background(), cfg, claim.Checkout)
			if err != nil {
				return ""
			}
			for _, name := range tx.routes.Claims {
				if name.Checkout == claim.Checkout {
					return formatNamedAgentURL(cfg.Plugins.Docker.External.Agent.URLPattern, slot, &id)
				}
			}
		}
		return ""
	}
	return formatAgentURL(cfg.Plugins.Docker.External.Agent.URLPattern, slot)
}

// formatAgentURL substitutes {slot} in a URL pattern. Returns empty string for empty patterns.
func formatAgentURL(pattern string, slot int) string {
	return formatNamedAgentURL(pattern, slot, nil)
}

func formatNamedAgentURL(pattern string, slot int, id *CheckoutIdentityResult) string {
	if pattern == "" {
		return ""
	}
	for _, token := range []string{"{name}", "{name_prefix}", "{name_suffix}", "{domain}"} {
		if strings.Contains(pattern, token) && id == nil {
			return ""
		}
	}
	if id != nil {
		pattern = strings.NewReplacer("{name}", id.DNS.Label, "{name_prefix}", id.DNS.Prefix, "{name_suffix}", id.DNS.Suffix, "{domain}", id.DNS.Domain).Replace(pattern)
	}
	return strings.ReplaceAll(pattern, "{slot}", fmt.Sprintf("%d", slot))
}

// AgentComposeProjectName returns the compose project name for a given slot.
func AgentComposeProjectName(cfg *config.Config, slot int) string {
	var projectName string
	if cfg != nil {
		projectName = cfg.ProjectName
	}
	return agentComposeProjectName(projectName, slot)
}

// buildSlotManager creates a SlotManager from config, or nil if agent mode
// is not configured.
func buildSlotManager(cfg *config.Config) *SlotManager {
	if cfg == nil || !cfg.IsExternalDockerMode() {
		return nil
	}
	ext := cfg.Plugins.Docker.External
	if ext == nil || ext.Agent == nil || ext.Agent.Enabled == nil || !*ext.Agent.Enabled {
		return nil
	}
	if ext.Agent.TemplatePath == "" {
		return nil
	}
	maxSlots := ext.Agent.MaxSlots
	if maxSlots <= 0 {
		maxSlots = 5
	}
	return NewSlotManager(agentSlotsFile(ext), maxSlots)
}

// isAgentMode returns true when the agent mode env var is set and the config
// has an enabled agent section. Any non-empty GROVE_AGENT_MODE counts, as in
// config.Load; the env check covers configs built without it.
func isAgentMode(cfg *config.Config) bool {
	if cfg.AgentMode || os.Getenv("GROVE_AGENT_MODE") != "" {
		ext := cfg.Plugins.Docker.External
		if ext == nil || ext.Agent == nil {
			return false
		}
		return ext.Agent.Enabled != nil && *ext.Agent.Enabled
	}
	return false
}

// Up starts containers for a worktree
func (p *Plugin) Up(worktreePath string, detach bool) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	if CoordinatedLifecycle(p.cfg) && p.transaction == nil {
		return p.UpCheckout(context.Background(), worktreePath, detach)
	}
	if external, ok := p.strategy.(*externalStrategy); ok {
		external.transaction = p.transaction
	}
	return p.strategy.Up(worktreePath, detach)
}

// Down stops containers for a worktree
func (p *Plugin) Down(worktreePath string) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	if CoordinatedLifecycle(p.cfg) && p.transaction == nil {
		return p.DownCheckout(context.Background(), worktreePath)
	}
	return p.strategy.Down(worktreePath)
}

// Logs tails logs for a service
func (p *Plugin) Logs(worktreePath string, service string, follow bool) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	return p.LogsCheckout(context.Background(), worktreePath, service, follow)
}

// Restart restarts a service
func (p *Plugin) Restart(worktreePath string, service string) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	var services []string
	if service != "" {
		services = []string{service}
	}
	return p.RestartCheckout(context.Background(), worktreePath, services)
}

// Run executes a command in a fresh ephemeral container for a worktree
func (p *Plugin) Run(worktreePath string, service string, command string) error {
	if p.strategy == nil {
		return fmt.Errorf("docker plugin not initialized")
	}
	if CoordinatedLifecycle(p.cfg) {
		return fmt.Errorf("ephemeral Compose run is not coordinated for agent-enabled projects; use a verified running-container exec hook or checkout runtime adapter")
	}
	// `grove test` runs a trusted, config-defined command with no hook vars.
	return p.strategy.Run(worktreePath, service, command, nil)
}
