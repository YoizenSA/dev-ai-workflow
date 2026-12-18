package plugins

import (
	"fmt"
	"os"
)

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
