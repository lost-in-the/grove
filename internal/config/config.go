package config

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lost-in-the/grove/internal/fsutil"
	"github.com/lost-in-the/grove/internal/grove"
)

// TestConfig controls test command behavior
type TestConfig struct {
	Command     string `toml:"command"`
	Service     string `toml:"service"`
	IncludeDeps *bool  `toml:"include_deps"` // resolve depends_on services when running compose; default false (skip)
	BindMount   string `toml:"bind_mount"`   // container path for the worktree bind mount; empty disables
}

// IncludeDepsValue returns the effective IncludeDeps value, defaulting to false.
func (t TestConfig) IncludeDepsValue() bool {
	if t.IncludeDeps == nil {
		return false
	}
	return *t.IncludeDeps
}

// SessionConfig controls session command behavior for grove open
type SessionConfig struct {
	Command string `toml:"command"`
	// OpenIn is the placement: where you land when you open a worktree.
	// "session" (default) is the worktree's own session, "here" is the shell
	// or pane you are in, with only a directory change.
	//
	// It is backend-neutral: the worktree's own session is a tmux session
	// under tmux and a workspace under herdr. It is distinct from [tmux] mode,
	// which decides whether grove manages sessions at all. --here is the
	// one-run form.
	//
	// The file may still say "new" or "current", so read it through
	// EffectiveOpenIn.
	OpenIn      string `toml:"open_in"`
	Popup       *bool  `toml:"popup"`
	PopupWidth  string `toml:"popup_width"`
	PopupHeight string `toml:"popup_height"`
}

// Session open_in values.
const (
	// OpenInSession lands in the worktree's own session.
	OpenInSession = "session"
	// OpenInHere stays in the calling shell and only changes directory.
	OpenInHere = "here"
)

// openInOldSpellings maps the open_in values grove used before "session" and
// "here" to their replacements. They still work.
var openInOldSpellings = map[string]string{
	"new":     OpenInSession,
	"current": OpenInHere,
}

// EffectiveOpenIn returns the configured placement, defaulting to "session".
func (c *Config) EffectiveOpenIn() string {
	if c.Session.OpenIn == "" {
		return OpenInSession
	}
	if renamed, old := c.OpenInRename(); old {
		return renamed
	}
	return c.Session.OpenIn
}

// OpenInRename reports whether open_in uses an old spelling, and the value
// that replaces it.
func (c *Config) OpenInRename() (string, bool) {
	renamed, old := openInOldSpellings[c.Session.OpenIn]
	return renamed, old
}

// Config represents the complete grove configuration
type Config struct {
	ProjectName   string           `toml:"project_name"`
	ProjectsDir   string           `toml:"projects_dir"`
	DefaultBranch string           `toml:"default_base_branch"`
	Switch        SwitchConfig     `toml:"switch"`
	Naming        NamingConfig     `toml:"naming"`
	Mux           MuxConfig        `toml:"mux"`
	Tmux          TmuxConfig       `toml:"tmux"`
	Plugins       PluginsConfig    `toml:"plugins"`
	Protection    ProtectionConfig `toml:"protection"`
	TUI           TUIConfig        `toml:"tui"`
	Test          TestConfig       `toml:"test"`
	Session       SessionConfig    `toml:"session"`

	// Runtime settings (from env vars, not persisted)
	NoColor        bool `toml:"-"` // GROVE_NO_COLOR - disable colored output
	Debug          bool `toml:"-"` // GROVE_DEBUG - enable debug logging
	NonInteractive bool `toml:"-"` // GROVE_NONINTERACTIVE - disable prompts
	AgentMode      bool `toml:"-"` // GROVE_AGENT_MODE - agent isolation mode
}

// TUIConfig controls TUI behavior preferences
type TUIConfig struct {
	SkipBranchNotice       *bool  `toml:"skip_branch_notice"`        // Don't show "branch exists" notice
	DefaultBranchAction    string `toml:"default_branch_action"`     // "split" or "fork" — used when notice is skipped
	WorktreeNameFromBranch string `toml:"worktree_name_from_branch"` // "last_segment" (default) — how to derive name from branch
	CompactList            *bool  `toml:"compact_list"`              // One-line dashboard rows (default); false adds the commit message
	ListSecondary          string `toml:"list_secondary"`            // Text after the alias: "branch" (default), "dir", or "off"
}

// ProtectionConfig controls worktree protection settings
type ProtectionConfig struct {
	Protected []string `toml:"protected"` // Cannot rm without --force --unprotect
	Immutable []string `toml:"immutable"` // Cannot apply changes to
}

// SwitchConfig controls worktree switching behavior
type SwitchConfig struct {
	DirtyHandling   string `toml:"dirty_handling"`   // warn, ignore, prompt, refuse, auto-stash
	ContainerSwitch string `toml:"container_switch"` // auto, prompt, off
}

// NamingConfig controls worktree naming conventions
type NamingConfig struct {
	// Pattern is the worktree directory naming template. Placeholders
	// {project} and {name} must each appear exactly once; literal characters
	// are limited to [A-Za-z0-9._-] (validated in worktree.ValidateNamePattern;
	// invalid values fall back to the default). Tmux session names always use
	// the canonical {project}-{name} form regardless.
	Pattern string `toml:"pattern"`
}

// MuxConfig selects which terminal multiplexer grove drives.
type MuxConfig struct {
	// Backend is one of auto, tmux, herdr, off. Empty means auto, which
	// prefers the multiplexer grove is already running inside and otherwise
	// falls back to whichever binary is installed (herdr winning ties).
	Backend string `toml:"backend"`
}

// TmuxConfig controls session behavior.
//
// The section name predates herdr support. Mode and OnSwitch are backend-
// neutral behavior knobs that apply to whichever multiplexer is active;
// ControlMode is tmux-only and is ignored by backends without a control
// protocol.
type TmuxConfig struct {
	Mode        string `toml:"mode"`         // auto, manual, off
	Prefix      string `toml:"prefix"`       // Prefix for tmux session names
	OnSwitch    string `toml:"on_switch"`    // reset (default), warn, ignore — directory drift behavior
	ControlMode *bool  `toml:"control_mode"` // nil/true = auto-detect iTerm2 for tmux -CC, false = disabled
}

// PluginsConfig controls plugin behavior
type PluginsConfig struct {
	Docker DockerPluginConfig `toml:"docker"`
}

// DockerPluginConfig controls docker plugin behavior
type DockerPluginConfig struct {
	Enabled   *bool                  `toml:"enabled"`
	AutoStart *bool                  `toml:"auto_start"`
	AutoStop  *bool                  `toml:"auto_stop"`
	AutoUp    *bool                  `toml:"auto_up"`
	Mode      string                 `toml:"mode"` // "" or "local" = local compose, "external" = external compose
	External  *ExternalComposeConfig `toml:"external"`
}

// ExternalComposeConfig configures external Docker Compose mode where services
// are defined in a shared compose setup outside the project directory.
type ExternalComposeConfig struct {
	Path                string            `toml:"path"`                  // Path to external compose directory
	EnvVar              string            `toml:"env_var"`               // Environment variable name (e.g., "APP_DIR")
	EnvFile             string            `toml:"env_file"`              // File to write env vars to (default: ".env")
	Services            []string          `toml:"services"`              // Service names to manage
	NonBlockingServices []string          `toml:"non_blocking_services"` // Services allowed to exit (one-shot init, etc.) without marking stack unhealthy
	CopyFiles           []string          `toml:"copy_files"`            // Files to copy from main on worktree create
	SymlinkFiles        []string          `toml:"symlink_files"`         // Files to symlink from main on create
	SymlinkDirs         []string          `toml:"symlink_dirs"`          // Directories to symlink from main on create
	MountDest           string            `toml:"mount_dest"`            // Container path where worktree source is bind-mounted (default "/app")
	MountDests          map[string]string `toml:"mount_dests"`           // Per-service override of mount_dest
	Agent               *AgentStackConfig `toml:"agent"`                 // Optional agent stack configuration
}

// EnvFileName returns the configured env file name, defaulting to ".env".
func (e *ExternalComposeConfig) EnvFileName() string {
	if e.EnvFile != "" {
		return e.EnvFile
	}
	return ".env"
}

// MountDestPath returns the configured mount destination, defaulting to "/app".
// This is the container path that grove will inspect to detect drift between
// the env-configured source directory and the actually-mounted source.
func (e *ExternalComposeConfig) MountDestPath() string {
	if e.MountDest != "" {
		return e.MountDest
	}
	return "/app"
}

// AgentStackConfig configures agent stack support for external compose mode.
type AgentStackConfig struct {
	NamedRouting *NamedRoutingConfig `toml:"named_routing" json:",omitempty"`
	PoolPath     string              `toml:"pool_path"` // Shared resource-pool directory; defaults to external.path.
	Enabled      *bool               `toml:"enabled"`
	MaxSlots     int                 `toml:"max_slots"`
	Services     []string            `toml:"services"`
	// TemplatePath is the base compose file for an agent stack. Required.
	TemplatePath string `toml:"template_path"`
	// TemplateOverlays are additional compose files merged on top of TemplatePath
	// in declared order. Each becomes an extra `-f` flag on docker compose
	// invocations — useful for per-project overrides (volume mounts, env files,
	// per-slot tweaks) without forking the base template.
	TemplateOverlays []string `toml:"template_overlays"`
	URLPattern       string   `toml:"url_pattern"`
	Network          string   `toml:"network"` // External Docker network that must exist for agent stacks
	// ExportGitMetadata opts a slot into GROVE_SLOT_GIT_SHA/GROVE_SLOT_GIT_BRANCH
	// exports, computed host-side from the slot's worktree path (see
	// plugins/docker/agent_external.go). Off by default — it's an extra `git`
	// invocation per slot start that not every project wants.
	ExportGitMetadata *bool `toml:"export_git_metadata"`
}

// NamedRoutingConfig explicitly enables checkout-derived domains and cooperative name claims.
type NamedRoutingConfig struct {
	BaseDomain string `toml:"base_domain"`
}

// GetConfigPaths returns the paths to check for config files
// Returns global config path and project config path.
//
// The project path anchors at the MAIN worktree's .grove directory
// (grove.FindRoot), so every command reads — and `grove config set`/the TUI
// settings editor WRITE — the same project config no matter which worktree or
// subdirectory they run from. The old cwd-relative path made a linked
// worktree read defaults instead of the project config, and worse, made
// config writes materialize a private .grove/config.toml inside the linked
// worktree, silently forking it from the project's. Falls back to cwd/.grove
// when not inside a grove project (e.g. before `grove init`).
func GetConfigPaths() (string, string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}

	globalConfig := filepath.Join(homeDir, ".config", "grove", "config.toml")

	if groveDir, err := grove.FindRoot(""); err == nil && groveDir != "" {
		return globalConfig, filepath.Join(groveDir, "config.toml"), nil
	}

	// Not in a grove project — fall back to cwd for pre-init flows.
	cwd, err := os.Getwd()
	if err != nil {
		return globalConfig, "", err
	}
	projectConfig := filepath.Join(cwd, ".grove", "config.toml")

	return globalConfig, projectConfig, nil
}

// Load loads the configuration from the default locations
// It starts with defaults, then loads global config, then project config,
// and finally applies environment variable overrides.
func Load() (*Config, error) {
	cfg := LoadDefaults()

	globalPath, projectPath, err := GetConfigPaths()
	if err != nil {
		return cfg, err
	}

	localPath := localOverlayPathFor(projectPath)
	return loadFromPaths(cfg, globalPath, projectPath, localPath)
}

// LoadFromGroveDir loads config using an explicit .grove directory path
// instead of discovering it from cwd. This is needed when running from
// a secondary worktree where .grove/ doesn't exist locally.
func LoadFromGroveDir(groveDir string) (*Config, error) {
	cfg := LoadDefaults()

	// Check for broken config symlink before attempting to load
	projectPath := filepath.Join(groveDir, "config.toml")
	if target, err := os.Readlink(projectPath); err == nil {
		// It's a symlink — verify the target exists
		if _, statErr := os.Stat(projectPath); statErr != nil {
			return nil, fmt.Errorf("config symlink broken: %s → %s (target missing)", projectPath, target)
		}
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return cfg, err
	}
	globalPath := filepath.Join(homeDir, ".config", "grove", "config.toml")

	localPath := filepath.Join(groveDir, "config.local.toml")
	return loadFromPaths(cfg, globalPath, projectPath, localPath)
}

// localOverlayPathFor returns the per-developer overlay path that sits next to
// the given project config (.grove/config.toml → .grove/config.local.toml).
// Returns empty string when projectPath is empty.
func localOverlayPathFor(projectPath string) string {
	if projectPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(projectPath), "config.local.toml")
}

// loadFromPaths is the shared config loading logic.
func loadFromPaths(cfg *Config, globalPath, projectPath, localPath string) (*Config, error) {

	// GROVE_CONFIG overrides the global config path
	if envConfig := os.Getenv("GROVE_CONFIG"); envConfig != "" {
		globalPath = envConfig
	}

	// Load global config if it exists
	globalCfg, err := LoadConfigFromPath(globalPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if globalCfg != nil {
		if err := resolveProjectPaths(globalCfg, projectRootFor(globalPath)); err != nil {
			return nil, err
		}
		cfg = mergeConfigs(cfg, globalCfg)
	}

	// Load project config if it exists (overrides global)
	projectCfg, err := LoadConfigFromPath(projectPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if projectCfg != nil {
		if err := resolveProjectPaths(projectCfg, projectRootFor(projectPath)); err != nil {
			return nil, err
		}
		cfg = mergeConfigs(cfg, projectCfg)
	}

	// Load per-developer local overlay if it exists (overrides project).
	// Missing file is silent; a present-but-corrupt file is a hard error.
	if localPath != "" {
		localCfg, err := LoadConfigFromPath(localPath)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("config.local.toml: %w", err)
		}
		if localCfg != nil {
			if err := resolveProjectPaths(localCfg, projectRootFor(localPath)); err != nil {
				return nil, fmt.Errorf("config.local.toml: %w", err)
			}
			cfg = mergeConfigs(cfg, localCfg)
		}
	}

	// Apply environment variable overrides for runtime settings
	cfg.NoColor = envBool("GROVE_NO_COLOR")
	cfg.Debug = envBool("GROVE_DEBUG")
	cfg.NonInteractive = envBool("GROVE_NONINTERACTIVE")
	cfg.AgentMode = envBool("GROVE_AGENT_MODE")

	// Validate the final configuration
	if err := Validate(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

// envBool returns true if the environment variable is set and non-empty.
// Common truthy values like "1", "true", "yes" all return true.
// An empty string or unset variable returns false.
func envBool(name string) bool {
	val := os.Getenv(name)
	if val == "" {
		return false
	}
	// Any non-empty value is considered true
	// This matches common Unix conventions (e.g., TERM, NO_COLOR)
	return true
}

// mergeConfigs merges two configs, with the second overriding the first
func mergeConfigs(base, override *Config) *Config {
	result := *base

	mergeTopLevel(&result, override)
	mergeSwitchConfig(&result.Switch, &override.Switch)
	mergeMuxConfig(&result.Mux, &override.Mux)
	mergeTmuxConfig(&result.Tmux, &override.Tmux)
	mergeDockerConfig(&result.Plugins.Docker, &override.Plugins.Docker)
	mergeTUIConfig(&result.TUI, &override.TUI)
	mergeProtectionConfig(&result.Protection, &override.Protection)
	mergeTestConfig(&result.Test, &override.Test)
	mergeSessionConfig(&result.Session, &override.Session)

	return &result
}

func mergeTopLevel(result *Config, override *Config) {
	if override.ProjectName != "" {
		result.ProjectName = override.ProjectName
	}
	if override.ProjectsDir != "" {
		result.ProjectsDir = override.ProjectsDir
	}
	if override.DefaultBranch != "" {
		result.DefaultBranch = override.DefaultBranch
	}
	if override.Naming.Pattern != "" {
		result.Naming.Pattern = override.Naming.Pattern
	}
}

func mergeSwitchConfig(result, override *SwitchConfig) {
	if override.DirtyHandling != "" {
		result.DirtyHandling = override.DirtyHandling
	}
	if override.ContainerSwitch != "" {
		result.ContainerSwitch = override.ContainerSwitch
	}
}

func mergeMuxConfig(result, override *MuxConfig) {
	if override.Backend != "" {
		result.Backend = override.Backend
	}
}

func mergeTmuxConfig(result, override *TmuxConfig) {
	if override.Mode != "" {
		result.Mode = override.Mode
	}
	if override.Prefix != "" {
		result.Prefix = override.Prefix
	}
	if override.OnSwitch != "" {
		result.OnSwitch = override.OnSwitch
	}
	if override.ControlMode != nil {
		result.ControlMode = override.ControlMode
	}
}

func mergeDockerConfig(result, override *DockerPluginConfig) {
	if override.Enabled != nil {
		result.Enabled = override.Enabled
	}
	if override.AutoStart != nil {
		result.AutoStart = override.AutoStart
	}
	if override.AutoStop != nil {
		result.AutoStop = override.AutoStop
	}
	if override.AutoUp != nil {
		result.AutoUp = override.AutoUp
	}
	if override.Mode != "" {
		result.Mode = override.Mode
	}
	mergeExternalComposeConfig(&result.External, override.External)
}

// mergeExternalComposeConfig field-merges an [plugins.docker.external] override
// onto the base. Previously the whole struct was replaced when an override
// existed, so a config.local.toml that set a single external field wiped the
// rest — the merged config then failed validation and grove silently fell back
// to full defaults (local mode). Merge field-by-field like every other section
// so "only the fields you set are overridden" holds (B29).
//
// The merge builds a fresh struct and clones every slice/pointer field:
// *result may alias the caller's base config (mergeConfigs shallow-copies
// Config, sharing the External pointer), so writing through it — or adopting
// the override's slices by reference — would let one config layer corrupt
// another. Merging must never mutate its inputs.
func mergeExternalComposeConfig(result **ExternalComposeConfig, override *ExternalComposeConfig) {
	if override == nil {
		return
	}
	var merged ExternalComposeConfig
	if *result != nil {
		merged = **result
	}
	if override.Path != "" {
		merged.Path = override.Path
	}
	if override.EnvVar != "" {
		merged.EnvVar = override.EnvVar
	}
	if override.EnvFile != "" {
		merged.EnvFile = override.EnvFile
	}
	if len(override.Services) > 0 {
		merged.Services = override.Services
	}
	if len(override.NonBlockingServices) > 0 {
		merged.NonBlockingServices = override.NonBlockingServices
	}
	if len(override.CopyFiles) > 0 {
		merged.CopyFiles = override.CopyFiles
	}
	if len(override.SymlinkFiles) > 0 {
		merged.SymlinkFiles = override.SymlinkFiles
	}
	if len(override.SymlinkDirs) > 0 {
		merged.SymlinkDirs = override.SymlinkDirs
	}
	if override.MountDest != "" {
		merged.MountDest = override.MountDest
	}
	if len(override.MountDests) > 0 {
		merged.MountDests = override.MountDests
	}
	merged.Agent = mergeAgentStackConfig(merged.Agent, override.Agent)

	// Detach all shared backing, wherever each field came from.
	merged.Services = slices.Clone(merged.Services)
	merged.NonBlockingServices = slices.Clone(merged.NonBlockingServices)
	merged.CopyFiles = slices.Clone(merged.CopyFiles)
	merged.SymlinkFiles = slices.Clone(merged.SymlinkFiles)
	merged.SymlinkDirs = slices.Clone(merged.SymlinkDirs)
	merged.MountDests = maps.Clone(merged.MountDests)
	if merged.Agent != nil {
		agent := *merged.Agent
		agent.Services = slices.Clone(agent.Services)
		agent.TemplateOverlays = slices.Clone(agent.TemplateOverlays)
		if agent.Enabled != nil {
			enabled := *agent.Enabled
			agent.Enabled = &enabled
		}
		if agent.ExportGitMetadata != nil {
			exportGitMetadata := *agent.ExportGitMetadata
			agent.ExportGitMetadata = &exportGitMetadata
		}
		if agent.NamedRouting != nil {
			named := *agent.NamedRouting
			agent.NamedRouting = &named
		}
		merged.Agent = &agent
	}

	*result = &merged
}

// mergeAgentStackConfig field-merges an [plugins.docker.external.agent]
// override onto the base, returning a fresh struct (never one of the inputs).
// Wholesale pointer replacement meant a config.local.toml that set only
// max_slots wiped the required template_path — the B29 partial-override wipe
// one section deeper. "Only the fields you set are overridden" applies at
// every nesting level.
func mergeAgentStackConfig(base, override *AgentStackConfig) *AgentStackConfig {
	if override == nil {
		return base
	}
	var merged AgentStackConfig
	if base != nil {
		merged = *base
	}
	if override.Enabled != nil {
		merged.Enabled = override.Enabled
	}
	if override.MaxSlots != 0 {
		merged.MaxSlots = override.MaxSlots
	}
	if len(override.Services) > 0 {
		merged.Services = override.Services
	}
	if override.PoolPath != "" {
		merged.PoolPath = override.PoolPath
	}
	if override.TemplatePath != "" {
		merged.TemplatePath = override.TemplatePath
	}
	if len(override.TemplateOverlays) > 0 {
		merged.TemplateOverlays = override.TemplateOverlays
	}
	if override.URLPattern != "" {
		merged.URLPattern = override.URLPattern
	}
	if override.Network != "" {
		merged.Network = override.Network
	}
	if override.ExportGitMetadata != nil {
		merged.ExportGitMetadata = override.ExportGitMetadata
	}
	if override.NamedRouting != nil {
		merged.NamedRouting = override.NamedRouting
	}
	return &merged
}

func mergeTUIConfig(result, override *TUIConfig) {
	if override.SkipBranchNotice != nil {
		result.SkipBranchNotice = override.SkipBranchNotice
	}
	if override.DefaultBranchAction != "" {
		result.DefaultBranchAction = override.DefaultBranchAction
	}
	if override.WorktreeNameFromBranch != "" {
		result.WorktreeNameFromBranch = override.WorktreeNameFromBranch
	}
	if override.CompactList != nil {
		result.CompactList = override.CompactList
	}
	if override.ListSecondary != "" {
		result.ListSecondary = override.ListSecondary
	}
}

func mergeProtectionConfig(result, override *ProtectionConfig) {
	if len(override.Protected) > 0 {
		result.Protected = deduplicatedUnion(result.Protected, override.Protected)
	}
	if len(override.Immutable) > 0 {
		result.Immutable = deduplicatedUnion(result.Immutable, override.Immutable)
	}
}

func mergeTestConfig(result, override *TestConfig) {
	if override.Command != "" {
		result.Command = override.Command
	}
	if override.Service != "" {
		result.Service = override.Service
	}
	if override.IncludeDeps != nil {
		result.IncludeDeps = override.IncludeDeps
	}
	if override.BindMount != "" {
		result.BindMount = override.BindMount
	}
}

func mergeSessionConfig(result, override *SessionConfig) {
	if override.Command != "" {
		result.Command = override.Command
	}
	if override.OpenIn != "" {
		result.OpenIn = override.OpenIn
	}
	if override.Popup != nil {
		result.Popup = override.Popup
	}
	if override.PopupWidth != "" {
		result.PopupWidth = override.PopupWidth
	}
	if override.PopupHeight != "" {
		result.PopupHeight = override.PopupHeight
	}
}

// deduplicatedUnion merges two string slices, preserving order and removing duplicates.
func deduplicatedUnion(base, override []string) []string {
	seen := make(map[string]bool, len(base))
	result := make([]string, 0, len(base)+len(override))
	for _, s := range base {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}
	for _, s := range override {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}
	return result
}

// IsProtected checks if a worktree is in the protected list
func (c *Config) IsProtected(name string) bool {
	for _, p := range c.Protection.Protected {
		if p == name {
			return true
		}
	}
	return false
}

// SetProjectConfigValues updates specific key-value pairs in .grove/config.toml
// without disturbing the rest of the file (comments, ordering, unrelated keys).
// Keys use dotted notation: "tui.skip_branch_notice" updates skip_branch_notice
// under the [tui] section. Keys without a dot update top-level values.
func SetProjectConfigValues(updates map[string]string) error {
	_, projectPath, err := GetConfigPaths()
	if err != nil {
		return err
	}

	dir := filepath.Dir(projectPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// Read existing file or start empty
	data, err := os.ReadFile(projectPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	lines := []string{}
	if len(data) > 0 {
		lines = strings.Split(string(data), "\n")
	}

	for key, val := range updates {
		section, field := splitKey(key)
		lines = setValueInLines(lines, section, field, val)
	}

	content := strings.Join(lines, "\n")
	// Ensure file ends with a newline
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return fsutil.AtomicWriteFile(projectPath, []byte(content), 0o644)
}

// splitKey splits "section.field" into ("section", "field"), at the last
// dot, so "plugins.docker.enabled" is enabled under [plugins.docker].
// A key without a dot returns ("", key) for top-level fields.
func splitKey(key string) (string, string) {
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		return key[:i], key[i+1:]
	}
	return "", key
}

// lineMatchesField returns true if the trimmed line is an assignment for field.
func lineMatchesField(trimmed, field string) bool {
	return strings.HasPrefix(trimmed, field+" =") || strings.HasPrefix(trimmed, field+"=")
}

// assignment returns the index of the = that ends the key on line, or -1
// when the line assigns nothing (blank, comment, section header). A quoted
// key may hold an = of its own.
func assignment(line string) int {
	var quote byte
	for k := 0; k < len(line); k++ {
		switch c := line[k]; {
		case quote != 0:
			if c == '\\' && quote == '"' {
				k++ // an escape: skip the escaped character
			} else if c == quote {
				quote = 0
			}
		case c == '"', c == '\'':
			quote = c
		case c == '#', c == '[':
			return -1
		case c == '=':
			return k
		}
	}
	return -1
}

// valueEnd returns the index of the last line of the value assigned on line
// i, so a multi-line array or string is read whole. A line that assigns
// nothing ends where it starts.
func valueEnd(lines []string, i int) int {
	eq := assignment(lines[i])
	if eq < 0 {
		return i
	}
	depth := 0     // open [ and {
	var str string // the open string's delimiter, if any
	for j, line := i, lines[i][eq+1:]; ; j++ {
		for k := 0; k < len(line); k++ {
			rest := line[k:]
			switch {
			case str == "":
				switch {
				case rest[0] == '#':
					k = len(line)
				case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
					str, k = rest[:3], k+2
				case rest[0] == '"', rest[0] == '\'':
					str = rest[:1]
				case rest[0] == '[', rest[0] == '{':
					depth++
				case rest[0] == ']', rest[0] == '}':
					depth--
				}
			case rest[0] == '\\' && str[0] == '"':
				k++ // an escape: skip the escaped character
			case strings.HasPrefix(rest, str):
				k += len(str) - 1
				str = ""
			}
		}
		if len(str) == 1 {
			str = "" // a single-line string cannot run past its line
		}
		if (depth <= 0 && str == "") || j+1 == len(lines) {
			return j
		}
		line = lines[j+1]
	}
}

// replaceValue replaces the assignment starting on line i, every line of
// it, with formattedLine.
func replaceValue(lines []string, i int, formattedLine string) []string {
	end := valueEnd(lines, i)
	out := make([]string, 0, len(lines)-(end-i))
	out = append(out, lines[:i]...)
	out = append(out, formattedLine)
	return append(out, lines[end+1:]...)
}

// setTopLevelValue handles the section=="" case for setValueInLines. Top-level
// keys come before the first section header, so the search stops there, and
// a new key goes just above it.
func setTopLevelValue(lines []string, field, formattedLine string) []string {
	for i := 0; i < len(lines); i = valueEnd(lines, i) + 1 {
		trimmed := strings.TrimSpace(lines[i])
		if lineMatchesField(trimmed, field) {
			return replaceValue(lines, i, formattedLine)
		}
		if strings.HasPrefix(trimmed, "[") {
			inserted := make([]string, 0, len(lines)+1)
			inserted = append(inserted, lines[:i]...)
			inserted = append(inserted, formattedLine)
			inserted = append(inserted, lines[i:]...)
			return inserted
		}
	}
	return append(lines, formattedLine)
}

// findSectionBounds returns the start index of the section header and the end
// index (exclusive) of the section body. Returns -1, -1 if the section is not found.
func findSectionBounds(lines []string, sectionHeader string) (start, end int) {
	start = -1
	for i := 0; i < len(lines); i = valueEnd(lines, i) + 1 {
		if strings.TrimSpace(lines[i]) == sectionHeader {
			start = i
			break
		}
	}
	if start == -1 {
		return -1, -1
	}
	end = len(lines)
	for i := start + 1; i < len(lines); i = valueEnd(lines, i) + 1 {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, "]") {
			end = i
			break
		}
	}
	return start, end
}

// setSectionValue handles the section!="" case for setValueInLines.
func setSectionValue(lines []string, section, field, formattedLine string) []string {
	sectionHeader := "[" + section + "]"
	sectionStart, sectionEnd := findSectionBounds(lines, sectionHeader)

	if sectionStart == -1 {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, sectionHeader)
		lines = append(lines, formattedLine)
		return lines
	}

	for i := sectionStart + 1; i < sectionEnd; i = valueEnd(lines, i) + 1 {
		if lineMatchesField(strings.TrimSpace(lines[i]), field) {
			return replaceValue(lines, i, formattedLine)
		}
	}

	inserted := make([]string, 0, len(lines)+1)
	inserted = append(inserted, lines[:sectionStart+1]...)
	inserted = append(inserted, formattedLine)
	inserted = append(inserted, lines[sectionStart+1:]...)
	return inserted
}

// setValueInLines inserts or replaces a key=value in the given lines.
// If section is empty, the key is placed before any section header (top-level).
func setValueInLines(lines []string, section, field, value string) []string {
	formattedLine := field + " = " + value
	if section == "" {
		return setTopLevelValue(lines, field, formattedLine)
	}
	return setSectionValue(lines, section, field, formattedLine)
}

// IsExternalDockerMode returns true if the docker plugin is configured for external compose mode.
func (c *Config) IsExternalDockerMode() bool {
	return c.Plugins.Docker.Mode == "external"
}

// IsImmutable checks if a worktree is in the immutable list
func (c *Config) IsImmutable(name string) bool {
	for _, p := range c.Protection.Immutable {
		if p == name {
			return true
		}
	}
	return false
}
