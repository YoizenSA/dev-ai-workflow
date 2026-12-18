package plugins

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// autoDiscoveredPluginsSubdir is where OpenCode auto-discovers plain plugin
// files. Anything placed in <config>/plugins/ is loaded without a config entry.
const autoDiscoveredPluginsSubdir = "plugins"

// ywaiPluginsSubdir is where old ywai versions used to vendor plugin bundles
// and register them explicitly. v2 rejects those entries, so the installer
// purges them when it re-vendors.
const ywaiPluginsSubdir = "ywai-plugins"

// tuiConfigName is OpenCode's client config. TUI plugins are listed by
// absolute path in the "plugins" array.
const tuiConfigName = "cli.json"

// tuiEntryName is the filename the loader resolves inside a plugin directory
// to find its TUI half. Must stay in sync with the loader's candidate list
// ("tui"); the extension is resolved by the host.
const tuiEntryName = "tui.tsx"

// copyFile copies src to dst with the source's permissions.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	info, err := os.Stat(src)
	mode := os.FileMode(0o644)
	if err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return os.Chmod(dst, mode)
}

// installTuiPluginDir vendors a TUI plugin source as <config>/plugins/<dir>/tui.tsx
// and returns the plugin directory, which is what the TUI client config must
// reference. The loader resolves the TUI entry against a directory, so the
// directory — not the file — is the unit a plugin entry names.
func installTuiPluginDir(configPath, bundleSrc, pluginDir string) (string, error) {
	cfgDir := filepath.Dir(configPath)

	destDir := filepath.Join(cfgDir, autoDiscoveredPluginsSubdir, pluginDir)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("create plugin dir %s: %w", destDir, err)
	}
	if err := copyFile(bundleSrc, filepath.Join(destDir, tuiEntryName)); err != nil {
		return "", fmt.Errorf("copy tui entry: %w", err)
	}

	return destDir, nil
}

// patchTuiPlugin registers pluginPath in the TUI client config's plugin array
// (idempotently), preserving existing entries including the array-form ones
// opencode uses for parameterized plugins. Safe to call repeatedly.
func patchTuiPlugin(tuiConfigPath, pluginPath string, enableMouse bool) error {
	root := map[string]any{}
	if _, err := os.Stat(tuiConfigPath); err == nil {
		var readErr error
		root, readErr = config.ReadJSONC(tuiConfigPath)
		if readErr != nil {
			return fmt.Errorf("read %s: %w", tuiConfigPath, readErr)
		}
	}

	if err := os.MkdirAll(filepath.Dir(tuiConfigPath), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	plugins := pluginArray(root)
	kept := plugins[:0]
	for _, raw := range plugins {
		// The published opencode-subagent-statusline package's peer range
		// excludes OpenCode 2; the vendored port replaces it.
		if s, ok := raw.(string); ok && s == "opencode-subagent-statusline" {
			continue
		}
		kept = append(kept, raw)
	}
	plugins = kept
	if !containsPluginPath(plugins, pluginPath) {
		plugins = append(plugins, pluginPath)
	}
	writePluginArray(root, plugins)

	// Enable mouse capture only for plugins that need it, and only when the
	// user has not explicitly opted out (no existing key).
	if enableMouse {
		if _, ok := root["mouse"]; !ok {
			root["mouse"] = true
		}
	}

	if err := config.WriteJSONC(tuiConfigPath, root); err != nil {
		return fmt.Errorf("write %s: %w", tuiConfigPath, err)
	}
	return nil
}

// pluginArray reads the config's TUI plugin array, whichever key it is under.
func pluginArray(root map[string]any) []any {
	if v, ok := root["plugins"].([]any); ok {
		return v
	}
	return nil
}

// writePluginArray stores the plugin array under "plugins", dropping the
// retired "plugin" alias only when it held the same list.
func writePluginArray(root map[string]any, plugins []any) {
	root["plugins"] = plugins
	delete(root, "plugin")
}

// containsPluginPath reports whether the array already references pluginPath,
// comparing normalized paths.
func containsPluginPath(plugins []any, pluginPath string) bool {
	want := filepath.Clean(pluginPath)
	for _, raw := range plugins {
		s, ok := raw.(string)
		if !ok {
			continue
		}
		if filepath.Clean(s) == want {
			return true
		}
	}
	return false
}
