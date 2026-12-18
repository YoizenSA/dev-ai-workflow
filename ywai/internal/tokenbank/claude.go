package tokenbank

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Claude Code environment keys ywai writes when the user opts in to
// TokenBank. TokenBank exposes an Anthropic-native endpoint (/v1/messages)
// that authenticates with `Authorization: Bearer <key>`; /v1/models has no
// claude* ids, so the three tier models must point at TokenBank model ids.
const (
	claudeBaseURLKey     = "ANTHROPIC_BASE_URL"
	claudeAuthTokenKey   = "ANTHROPIC_AUTH_TOKEN"
	claudeOpusModelKey   = "ANTHROPIC_DEFAULT_OPUS_MODEL"
	claudeSonnetModelKey = "ANTHROPIC_DEFAULT_SONNET_MODEL"
	claudeHaikuModelKey  = "ANTHROPIC_DEFAULT_HAIKU_MODEL"
)

var claudeOwnedEnvKeys = []string{
	claudeBaseURLKey,
	claudeAuthTokenKey,
	claudeOpusModelKey,
	claudeSonnetModelKey,
	claudeHaikuModelKey,
}

// ClaudeSettingsPath returns Claude Code's settings.json (honors CLAUDE_CONFIG_DIR).
func ClaudeSettingsPath() (string, error) {
	return config.ClaudeSettingsPath(), nil
}

// ClaudeBackupPath returns the sidecar that remembers the pre-ywai env values
// so opting out (or uninstall) can restore them exactly.
func ClaudeBackupPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ywai", "claude-tokenbank-backup.json"), nil
}

// ClaudeOrigin normalizes a TokenBank URL to the origin Claude Code expects:
// no trailing slash and no /v1 suffix.
func ClaudeOrigin(baseURL string) string {
	origin := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	origin = strings.TrimSuffix(origin, "/v1")
	return strings.TrimRight(origin, "/")
}

// PickClaudeModels selects the main (opus/sonnet) and fast (haiku) model ids
// from TokenBank's /v1/models catalog. Prefer a "pro" model for the main tier
// and a "flash" model for the fast tier; fall back deterministically.
func PickClaudeModels(models []ModelInfo) (main, fast string) {
	var candidates []string
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if id == "" || !m.ToolCalling {
			continue
		}
		if strings.Contains(strings.ToLower(id), "embedding") {
			continue
		}
		candidates = append(candidates, id)
	}
	if len(candidates) == 0 {
		for _, m := range models {
			if id := strings.TrimSpace(m.ID); id != "" {
				candidates = append(candidates, id)
			}
		}
	}
	if len(candidates) == 0 {
		return "", ""
	}
	for _, id := range candidates {
		if strings.Contains(strings.ToLower(id), "pro") {
			main = id
			break
		}
	}
	if main == "" {
		for _, id := range candidates {
			l := strings.ToLower(id)
			if !strings.Contains(l, "flash") && !strings.Contains(l, "free") && !strings.Contains(l, "mini") {
				main = id
				break
			}
		}
	}
	if main == "" {
		main = candidates[0]
	}
	for _, id := range candidates {
		if id != main && strings.Contains(strings.ToLower(id), "flash") {
			fast = id
			break
		}
	}
	if fast == "" {
		for _, id := range candidates {
			if id != main {
				fast = id
				break
			}
		}
	}
	if fast == "" {
		fast = main
	}
	return main, fast
}

type claudeEnvBackup struct {
	EnvExisted bool               `json:"env_existed"`
	Previous   map[string]*string `json:"previous"`
}

func readClaudeBackup(path string) (*claudeEnvBackup, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var b claudeEnvBackup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if b.Previous == nil {
		b.Previous = map[string]*string{}
	}
	return &b, nil
}

func writeClaudeBackup(path string, b *claudeEnvBackup) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// ConfigureClaudeCode writes Claude Code's TokenBank env into
// ~/.claude/settings.json, preserving every other setting and env key. The
// first run records the previous values of the keys ywai touches so
// RemoveClaudeCode can restore them.
func ConfigureClaudeCode(baseURL, apiKey string) error {
	baseURL = strings.TrimSpace(baseURL)
	apiKey = strings.TrimSpace(apiKey)
	if baseURL == "" || apiKey == "" {
		return fmt.Errorf("tokenbank URL and API key are required")
	}
	origin := ClaudeOrigin(baseURL)
	if origin == "" {
		return fmt.Errorf("invalid tokenbank URL %q", baseURL)
	}
	modelsResp, err := FetchModels(origin, apiKey)
	if err != nil {
		return fmt.Errorf("fetching models for claude code: %w", err)
	}
	mainModel, fastModel := PickClaudeModels(modelsResp.Models)
	if mainModel == "" {
		return fmt.Errorf("tokenbank returned no usable models for claude code")
	}

	settingsPath, err := ClaudeSettingsPath()
	if err != nil {
		return err
	}
	root, err := config.ReadJSONC(settingsPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		root = map[string]any{}
	}
	if root == nil {
		root = map[string]any{}
	}
	env, _ := root["env"].(map[string]any)
	envExisted := false
	if _, ok := root["env"]; ok {
		envExisted = true
	}

	backupPath, err := ClaudeBackupPath()
	if err != nil {
		return err
	}
	backup, err := readClaudeBackup(backupPath)
	if err != nil {
		return err
	}
	if backup == nil {
		backup = &claudeEnvBackup{EnvExisted: envExisted, Previous: map[string]*string{}}
	}
	for _, k := range claudeOwnedEnvKeys {
		if _, recorded := backup.Previous[k]; recorded {
			continue
		}
		if v, ok := env[k]; ok {
			if s, isStr := v.(string); isStr {
				val := s
				backup.Previous[k] = &val
			} else {
				val := fmt.Sprint(v)
				backup.Previous[k] = &val
			}
		} else {
			backup.Previous[k] = nil
		}
	}

	if env == nil {
		env = map[string]any{}
	}
	env[claudeBaseURLKey] = origin
	env[claudeAuthTokenKey] = apiKey
	env[claudeOpusModelKey] = mainModel
	env[claudeSonnetModelKey] = mainModel
	env[claudeHaikuModelKey] = fastModel
	root["env"] = env

	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return err
	}
	if err := writeClaudeBackup(backupPath, backup); err != nil {
		return fmt.Errorf("saving claude env backup: %w", err)
	}
	if err := config.WriteJSONC(settingsPath, root); err != nil {
		return err
	}
	// settings.json now holds the API key.
	if err := os.Chmod(settingsPath, 0o600); err != nil {
		return err
	}
	fmt.Printf("  ✓ Claude Code configured for TokenBank: %s\n", settingsPath)
	fmt.Printf("    %s → %s (opus/sonnet: %s, haiku: %s)\n", claudeBaseURLKey, origin, mainModel, fastModel)
	return nil
}

// RemoveClaudeCode restores the env values recorded before ywai configured
// Claude Code. Without a backup (older install) it removes only keys that
// match the credentials stored in ywai's config so user-owned values survive.
func RemoveClaudeCode() error {
	settingsPath, err := ClaudeSettingsPath()
	if err != nil {
		return err
	}
	backupPath, err := ClaudeBackupPath()
	if err != nil {
		return err
	}
	backup, err := readClaudeBackup(backupPath)
	if err != nil {
		return err
	}
	root, err := config.ReadJSONC(settingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if backup != nil {
				_ = os.Remove(backupPath)
			}
			return nil
		}
		return err
	}
	if root == nil {
		return nil
	}
	env, _ := root["env"].(map[string]any)
	if env == nil {
		if backup != nil {
			_ = os.Remove(backupPath)
		}
		return nil
	}

	changed := false
	if backup != nil {
		for k, prev := range backup.Previous {
			if prev == nil {
				if _, ok := env[k]; ok {
					delete(env, k)
					changed = true
				}
			} else {
				if env[k] != *prev {
					env[k] = *prev
					changed = true
				}
			}
		}
		// A key ywai created (backup nil) that still carries the stored
		// credentials is ours to clean; restored values are the user's.
		removeMatchingCredentials(env, &changed, func(k string) bool {
			prev, recorded := backup.Previous[k]
			return !recorded || prev == nil
		})
		if !backup.EnvExisted && len(env) == 0 {
			delete(root, "env")
			changed = true
		} else if changed {
			root["env"] = env
		}
	} else {
		removeMatchingCredentials(env, &changed, func(string) bool { return true })
		if len(env) == 0 && changed {
			delete(root, "env")
		} else if changed {
			root["env"] = env
		}
	}
	if changed {
		if err := config.WriteJSONC(settingsPath, root); err != nil {
			return err
		}
	}
	if backup != nil {
		if err := os.Remove(backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func removeMatchingCredentials(env map[string]any, changed *bool, ours func(key string) bool) {
	cfg, err := config.LoadConfig()
	if err != nil || cfg == nil {
		return
	}
	origin := ClaudeOrigin(cfg.TokenBankURL)
	if origin == "" || cfg.TokenBankAPIKey == "" {
		return
	}
	if env[claudeBaseURLKey] == origin && env[claudeAuthTokenKey] == cfg.TokenBankAPIKey {
		for _, k := range claudeOwnedEnvKeys {
			if _, ok := env[k]; ok && ours(k) {
				delete(env, k)
				*changed = true
			}
		}
	}
}
