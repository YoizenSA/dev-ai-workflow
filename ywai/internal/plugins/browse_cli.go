package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
)

// BrowseNPMPackage ships OpenCode's `browse` CLI, which lets agents drive the
// user's real browser. `browse install` writes its own MCP entry per agent, so
// ywai only installs the binary and runs that wiring.
const BrowseNPMPackage = "@opencode/browse"

// browseAgentNames maps ywai agent names to `browse install -a` names. Agents
// browse does not support are left out.
var browseAgentNames = map[string]string{
	"opencode":    "opencode",
	"claude-code": "claude",
	"codex":       "codex",
	"cursor":      "cursor",
}

// browseInstallArgs builds the non-interactive `browse install` argv for the
// given ywai agents, or nil when none of them is supported.
func browseInstallArgs(agents []string) []string {
	var names []string
	for _, a := range agents {
		if n, ok := browseAgentNames[a]; ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil
	}
	args := append([]string{"install", "-a"}, names...)
	return append(args, "--no-open", "--no-wait")
}

// InstallBrowseCLI installs `browse` via npm when missing, then wires it into
// the given agents. Non-fatal: callers print the error as a warning.
func InstallBrowseCLI(agents []string) error {
	if _, err := exec.LookPath("browse"); err != nil {
		if _, err := exec.LookPath("npm"); err != nil {
			return fmt.Errorf("npm not found in PATH — install Node.js, then run `npm install -g %s`", BrowseNPMPackage)
		}
		cmd := exec.Command("npm", "install", "-g", BrowseNPMPackage)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("npm install %s failed: %w", BrowseNPMPackage, err)
		}
	}
	args := browseInstallArgs(agents)
	if args == nil {
		return nil
	}
	bin, err := exec.LookPath("browse")
	if err != nil {
		return fmt.Errorf("browse installed but not on PATH (expected in ~/.local/bin)")
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("browse install failed: %w", err)
	}
	return nil
}

// BrowseExtensionConnected reports whether `browse status` sees the browser
// extension. False on any error.
func BrowseExtensionConnected() bool {
	out, err := exec.Command("browse", "status", "--json").Output()
	if err != nil {
		return false
	}
	var st struct {
		Extension struct {
			Connected bool `json:"connected"`
		} `json:"extension"`
	}
	return json.Unmarshal(out, &st) == nil && st.Extension.Connected
}
