package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// DefaultMCPs are the MCP servers ywai installs when the user has not chosen
// their own set (Q5): persistent memory, repo context graph, and library docs.
var DefaultMCPs = []string{"engram", "trail", "context7", "browse"}

// OptInMCPs are the MCP servers setup offers as an explicit choice. They are
// never installed silently; `mcp add` or the UI turn them on.
var OptInMCPs = []string{"jam", "chrome-devtools"}

// UserConfig is the single ywai configuration file (~/.ywai/config.yaml).
// After the simplification it carries only what setup/ui need: TokenBank
// credentials, which agents ywai manages, the enabled MCP servers, and the Claude Code opt-in.
type UserConfig struct {
	// Agents is an explicit list of agents ywai should manage.
	// When non-empty, ywai will only operate on these agents instead of auto-detecting.
	Agents []string `yaml:"agents,omitempty" json:"agents,omitempty"`

	// MCP lists the MCP server ids ywai installs (defaults + opt-ins).
	// nil (key absent) means the DefaultMCPs; an empty list is an explicit
	// "no MCPs" and is persisted as `mcp: []`.
	MCP []string `yaml:"-" json:"mcp,omitempty"`

	// TokenBank proxy configuration
	TokenBankURL    string `yaml:"tokenbank_url,omitempty" json:"tokenbank_url,omitempty"`
	TokenBankAPIKey string `yaml:"tokenbank_api_key,omitempty" json:"tokenbank_api_key,omitempty"`

	// ClaudeCodeTokenBank opts Claude Code into TokenBank: setup writes
	// ANTHROPIC_* env into ~/.claude/settings.json (replacing the Claude
	// login). Opt-in, off by default; removal restores the previous env.
	ClaudeCodeTokenBank bool `yaml:"claude_code_tokenbank,omitempty" json:"claude_code_tokenbank,omitempty"`

	// DefaultModel is the TokenBank model id ywai writes as OpenCode's root
	// `model` (setup/update re-apply it). Empty leaves `model` alone.
	DefaultModel string `yaml:"default_model,omitempty" json:"default_model,omitempty"`

	// TokenBankMCPs are the MCP ids ywai installed because TokenBank served
	// them; only these are removed when TokenBank stops serving them.
	TokenBankMCPs []string `yaml:"tokenbank_mcps,omitempty" json:"tokenbank_mcps,omitempty"`

	// TokenBankMCPsOptIn are the optional TokenBank MCP ids the user chose.
	TokenBankMCPsOptIn []string `yaml:"tokenbank_mcps_optin,omitempty" json:"tokenbank_mcps_optin,omitempty"`

	// AutoUpdate schedules a daily `ywai update --auto`. nil means on.
	AutoUpdate *bool `yaml:"auto_update,omitempty" json:"auto_update,omitempty"`
}

// AutoUpdateEnabled reports whether the daily auto-update is on (default).
func (c *UserConfig) AutoUpdateEnabled() bool {
	return c == nil || c.AutoUpdate == nil || *c.AutoUpdate
}

// userConfigYAML is UserConfig's on-disk shape: MCP is a pointer so a nil
// selection is omitted while an empty one is written.
type userConfigYAML struct {
	Agents              []string  `yaml:"agents,omitempty"`
	MCP                 *[]string `yaml:"mcp,omitempty"`
	TokenBankURL        string    `yaml:"tokenbank_url,omitempty"`
	TokenBankAPIKey     string    `yaml:"tokenbank_api_key,omitempty"`
	ClaudeCodeTokenBank bool      `yaml:"claude_code_tokenbank,omitempty"`
	DefaultModel        string    `yaml:"default_model,omitempty"`
	TokenBankMCPs       []string  `yaml:"tokenbank_mcps,omitempty"`
	TokenBankMCPsOptIn  []string  `yaml:"tokenbank_mcps_optin,omitempty"`
	AutoUpdate          *bool     `yaml:"auto_update,omitempty"`
}

// MarshalYAML implements yaml.Marshaler.
func (c UserConfig) MarshalYAML() (any, error) {
	out := userConfigYAML{
		Agents: c.Agents, TokenBankURL: c.TokenBankURL, TokenBankAPIKey: c.TokenBankAPIKey,
		ClaudeCodeTokenBank: c.ClaudeCodeTokenBank,
		DefaultModel:        c.DefaultModel,
		TokenBankMCPs:       c.TokenBankMCPs,
		TokenBankMCPsOptIn:  c.TokenBankMCPsOptIn,
		AutoUpdate:          c.AutoUpdate,
	}
	if c.MCP != nil {
		mcp := c.MCP
		out.MCP = &mcp
	}
	return out, nil
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (c *UserConfig) UnmarshalYAML(node *yaml.Node) error {
	var in userConfigYAML
	if err := node.Decode(&in); err != nil {
		return err
	}
	*c = UserConfig{
		Agents: in.Agents, TokenBankURL: in.TokenBankURL, TokenBankAPIKey: in.TokenBankAPIKey,
		ClaudeCodeTokenBank: in.ClaudeCodeTokenBank,
		DefaultModel:        in.DefaultModel,
		TokenBankMCPs:       in.TokenBankMCPs,
		TokenBankMCPsOptIn:  in.TokenBankMCPsOptIn,
		AutoUpdate:          in.AutoUpdate,
	}
	if in.MCP != nil {
		c.MCP = append([]string{}, (*in.MCP)...)
	}
	return nil
}

// EffectiveMCP returns the MCP ids ywai should have installed: the user's
// chosen set when set (even empty), the defaults otherwise.
func (c *UserConfig) EffectiveMCP() []string {
	if c != nil && c.MCP != nil {
		return append([]string{}, c.MCP...)
	}
	return append([]string(nil), DefaultMCPs...)
}

// ConfigPath returns the path to the user config file
func ConfigPath() string {
	return filepath.Join(DataDir(), "config.yaml")
}

// LoadConfig loads the user configuration from ~/.ywai/config.yaml.
// Returns a default config if the file doesn't exist.
func LoadConfig() (*UserConfig, error) {
	configPath := ConfigPath()

	// If config doesn't exist, return defaults
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return DefaultConfig(), nil
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var config UserConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return &config, nil
}

// SaveConfig saves the user configuration to ~/.ywai/config.yaml (0600).
func SaveConfig(config *UserConfig) error {
	configPath := ConfigPath()

	// Ensure data directory exists
	if err := EnsureDataDir(); err != nil {
		return err
	}

	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}
	return os.Chmod(configPath, 0o600)
}

// DefaultConfig returns a default configuration
func DefaultConfig() *UserConfig {
	return &UserConfig{}
}
