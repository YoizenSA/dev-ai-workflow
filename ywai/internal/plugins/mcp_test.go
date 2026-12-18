package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRemoveRetiredMCPs covers RemoveRetiredMCPs across agent config formats.
// Retired servers must be deleted from existing configs without disturbing
// sibling entries, or the agent keeps advertising tools that fail on call.
func TestRemoveRetiredMCPs(t *testing.T) {
	t.Run("opencode_removes_entry", func(t *testing.T) {
		path := writeAgentConfig(t, "opencode.json", map[string]any{
			"mcp": map[string]any{
				"ywai-kanban": map[string]any{
					"type":    "local",
					"command": []any{"ywai", "serve", "--mcp-only"},
					"enabled": true,
				},
				"context7": map[string]any{
					"type":    "remote",
					"url":     "https://mcp.context7.com/mcp",
					"enabled": true,
				},
			},
		})

		if _, err := RemoveRetiredMCPs(path, "opencode"); err != nil {
			t.Fatalf("RemoveRetiredMCPs() error = %v", err)
		}
		root := readConfigRoot(t, path)
		servers := opencodeServers(t, root)
		if _, ok := servers["ywai-kanban"]; ok {
			t.Fatalf("ywai-kanban still present: %v", servers["ywai-kanban"])
		}
		if _, ok := servers["context7"]; !ok {
			t.Fatal("context7 was removed; only ywai-kanban should be deleted")
		}
	})

	t.Run("claude_code_removes_entry", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		path := filepath.Join(home, ".claude.json")
		writeJSON(t, path, map[string]any{
			"mcpServers": map[string]any{
				"ywai-kanban": map[string]any{
					"command": "ywai",
					"args":    []any{"serve", "--mcp-only"},
				},
			},
		})
		// The caller resolves the agent's settings path; the cleanup must
		// still read the file Claude Code actually uses.
		if _, err := RemoveRetiredMCPs(filepath.Join(home, ".claude", "settings.json"), "claude-code"); err != nil {
			t.Fatalf("RemoveRetiredMCPs() error = %v", err)
		}
		root := readConfigRoot(t, path)
		mcp, _ := root["mcpServers"].(map[string]any)
		if _, ok := mcp["ywai-kanban"]; ok {
			t.Fatalf("ywai-kanban still present: %v", mcp["ywai-kanban"])
		}
	})

	t.Run("noop_when_missing", func(t *testing.T) {
		path := writeAgentConfig(t, "opencode.json", map[string]any{})
		if _, err := RemoveRetiredMCPs(path, "opencode"); err != nil {
			t.Fatalf("RemoveRetiredMCPs() error = %v", err)
		}
	})
}

func TestRemoveVisionMCP(t *testing.T) {
	t.Run("opencode_removes_entry", func(t *testing.T) {
		path := writeAgentConfig(t, "opencode.json", map[string]any{
			"mcp": map[string]any{
				"mcp-vision": map[string]any{
					"type":    "local",
					"command": []any{"mcp-vision"},
					"enabled": true,
				},
				"ywai-kanban": map[string]any{
					"type":    "local",
					"command": []any{"ywai", "serve", "--mcp-only"},
					"enabled": true,
				},
			},
		})

		if err := RemoveVisionMCP(path, "opencode"); err != nil {
			t.Fatalf("RemoveVisionMCP() error = %v", err)
		}
		root := readConfigRoot(t, path)
		servers := opencodeServers(t, root)
		if _, ok := servers["mcp-vision"]; ok {
			t.Fatalf("mcp-vision still present: %v", servers["mcp-vision"])
		}
		if _, ok := servers["ywai-kanban"]; !ok {
			t.Fatal("ywai-kanban was removed; only mcp-vision should be deleted")
		}
	})

	t.Run("noop_when_missing", func(t *testing.T) {
		path := writeAgentConfig(t, "opencode.json", map[string]any{})
		if err := RemoveVisionMCP(path, "opencode"); err != nil {
			t.Fatalf("RemoveVisionMCP() error = %v", err)
		}
	})

	t.Run("claude_code_removes_entry", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		path := filepath.Join(home, ".claude.json")
		writeJSON(t, path, map[string]any{
			"mcpServers": map[string]any{
				"mcp-vision": map[string]any{"command": "mcp-vision"},
			},
		})
		if err := RemoveVisionMCP(filepath.Join(home, ".claude", "settings.json"), "claude-code"); err != nil {
			t.Fatalf("RemoveVisionMCP() error = %v", err)
		}
		root := readConfigRoot(t, path)
		mcp, _ := root["mcpServers"].(map[string]any)
		if _, ok := mcp["mcp-vision"]; ok {
			t.Fatalf("mcp-vision still present: %v", mcp["mcp-vision"])
		}
	})
}

// Claude Code reads user-scope MCP servers from ~/.claude.json. The settings
// file has no mcpServers field in its schema, so an entry written there is
// silently ignored. Every MCP write must resolve to the Claude JSON file.
func TestMCPConfigPath_ClaudeCodeUsesClaudeJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")

	got := MCPConfigPath("claude-code", settings)

	want := filepath.Join(home, ".claude.json")
	if got != want {
		t.Fatalf("MCPConfigPath(claude-code) = %q, want %q", got, want)
	}
}

func TestMCPConfigPath_OtherHostsKeepTheirPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	for _, name := range []string{"opencode", "pi", "omp"} {
		if got := MCPConfigPath(name, path); got != path {
			t.Errorf("MCPConfigPath(%s) = %q, want %q", name, got, path)
		}
	}
}

// Older ywai wrote trail, chrome-devtools and grafana into settings.json.
// Claude Code ignores them there, and leaving them behind keeps a second,
// stale copy of each server. Cleanup must remove only the ids ywai owns;
// grafana now comes from TokenBank, so a user's grafana entry is left alone.
func TestRemoveYwaiMCPsFromClaudeSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, settings, map[string]any{
		"mcpServers": map[string]any{
			"trail":           map[string]any{"command": "trail", "args": []any{"mcp"}},
			"chrome-devtools": map[string]any{"command": "npx"},
			"grafana":         map[string]any{"type": "http", "url": "https://grafana.example/mcp"},
			"my-server":       map[string]any{"command": "mine"},
		},
		"model": "opus",
	})

	removed, err := RemoveYwaiMCPsFromClaudeSettings()
	if err != nil {
		t.Fatalf("RemoveYwaiMCPsFromClaudeSettings: %v", err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed = %v, want trail, chrome-devtools", removed)
	}

	root := readConfigRoot(t, settings)
	servers, _ := root["mcpServers"].(map[string]any)
	if _, ok := servers["trail"]; ok {
		t.Error("trail survived in settings.json")
	}
	if _, ok := servers["chrome-devtools"]; ok {
		t.Error("chrome-devtools survived in settings.json")
	}
	if _, ok := servers["grafana"]; !ok {
		t.Error("a user's grafana entry must survive")
	}
	if _, ok := servers["my-server"]; !ok {
		t.Error("a server ywai does not own must survive")
	}
	if root["model"] != "opus" {
		t.Error("unrelated settings must survive")
	}

	// Idempotent: a second pass removes nothing and does not rewrite the file.
	before, _ := os.ReadFile(settings)
	removed, err = RemoveYwaiMCPsFromClaudeSettings()
	if err != nil || len(removed) != 0 {
		t.Fatalf("second run = %v, %v; want none, nil", removed, err)
	}
	after, _ := os.ReadFile(settings)
	if string(before) != string(after) {
		t.Error("second run rewrote settings.json")
	}
}

// Every MCP write for claude-code must land in ~/.claude.json even when the
// caller resolved ~/.claude/settings.json for the agent. An entry written to
// settings.json is invisible to Claude Code.
func TestInstallCatalogMCP_ClaudeCodeWritesClaudeJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, settings, map[string]any{"model": "opus"})
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{})

	if err := InstallCatalogMCP(settings, "claude-code", "trail"); err != nil {
		t.Fatalf("installCatalogMCP: %v", err)
	}

	root := readConfigRoot(t, filepath.Join(home, ".claude.json"))
	servers, _ := root["mcpServers"].(map[string]any)
	if _, ok := servers["trail"]; !ok {
		t.Fatalf("trail missing from ~/.claude.json: %#v", root)
	}

	settingsRoot := readConfigRoot(t, settings)
	if _, ok := settingsRoot["mcpServers"]; ok {
		t.Error("install wrote mcpServers into settings.json")
	}
}

// Retired-server cleanup has to read the same file the entries were written
// to, or an upgrade leaves the dead server advertised forever.
func TestRemoveRetiredMCPs_ClaudeCodeReadsClaudeJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, settings, map[string]any{"model": "opus"})
	writeJSON(t, filepath.Join(home, ".claude.json"), map[string]any{
		"mcpServers": map[string]any{
			"ywai-kanban": map[string]any{"command": "ywai"},
			"context7":    map[string]any{"type": "http", "url": "https://mcp.context7.com/mcp"},
		},
	})

	removed, err := RemoveRetiredMCPs(settings, "claude-code")
	if err != nil {
		t.Fatalf("RemoveRetiredMCPs: %v", err)
	}
	if len(removed) != 1 || removed[0] != "ywai-kanban" {
		t.Fatalf("removed = %v, want [ywai-kanban]", removed)
	}

	root := readConfigRoot(t, filepath.Join(home, ".claude.json"))
	servers, _ := root["mcpServers"].(map[string]any)
	if _, ok := servers["ywai-kanban"]; ok {
		t.Error("ywai-kanban survived in ~/.claude.json")
	}
	if _, ok := servers["context7"]; !ok {
		t.Error("context7 must survive")
	}
}

func TestRemoveYwaiMCPsFromClaudeSettings_DropsEmptySection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, settings, map[string]any{
		"mcpServers": map[string]any{
			"trail": map[string]any{"command": "trail"},
		},
	})

	if _, err := RemoveYwaiMCPsFromClaudeSettings(); err != nil {
		t.Fatalf("RemoveYwaiMCPsFromClaudeSettings: %v", err)
	}
	root := readConfigRoot(t, settings)
	if _, ok := root["mcpServers"]; ok {
		t.Error("empty mcpServers must be removed from settings.json")
	}
}

// ─── helpers ───────────────────────────────────────────────────────────────

// writeAgentConfig writes a JSON config file inside a fresh temp dir and
// returns its absolute path. The file is created with the content from data
// (a map[string]any shaped as the agent would write it).
// opencodeServers returns the nested mcp.servers map — the v2 layout, now the
// only one ywai writes. Siblings such as "timeout" stay at the mcp level and
// are not part of the result.
func opencodeServers(t *testing.T, root map[string]any) map[string]any {
	t.Helper()
	mcp, _ := root["mcp"].(map[string]any)
	if mcp == nil {
		t.Fatal("missing mcp")
	}
	servers, ok := mcp["servers"].(map[string]any)
	if !ok {
		t.Fatalf("mcp.servers missing: %v", mcp)
	}
	return servers
}

// A config still carrying the v1 flat layout (mcp.<id> with "enabled") is
// migrated on contact: the new server lands nested under mcp.servers and the
// legacy "enabled" flag is not written back.
func TestInstallCatalogMCP_MigratesFlatSeed(t *testing.T) {
	path := writeAgentConfig(t, "opencode.json", map[string]any{
		"mcp": map[string]any{
			"timeout": 30,
			"jam": map[string]any{
				"type": "remote",
				"url":  "https://mcp.jam.dev/mcp",
			},
		},
	})
	if err := InstallCatalogMCP(path, "opencode", "context7"); err != nil {
		t.Fatalf("InstallCatalogMCP: %v", err)
	}
	root := readConfigRoot(t, path)
	servers := opencodeServers(t, root)
	if _, ok := servers["context7"]; !ok {
		t.Fatal("context7 missing under mcp.servers")
	}
	if _, ok := servers["jam"]; !ok {
		t.Fatal("jam missing under mcp.servers")
	}
	entry := servers["context7"].(map[string]any)
	if _, hasEnabled := entry["enabled"]; hasEnabled {
		t.Fatalf("v1 enabled flag must not be written back, got %v", entry)
	}
	mcp := root["mcp"].(map[string]any)
	if mcp["timeout"] != float64(30) && mcp["timeout"] != 30 {
		t.Fatalf("timeout must stay mcp-level, got %v", mcp["timeout"])
	}
}

func TestInstallCatalogMCP_StripsLegacyEnabled(t *testing.T) {
	path := writeAgentConfig(t, "opencode.json", map[string]any{
		"mcp": map[string]any{
			"jam": map[string]any{
				"type":    "remote",
				"url":     "https://mcp.jam.dev/mcp",
				"enabled": false,
			},
		},
	})
	if err := InstallCatalogMCP(path, "opencode", "context7"); err != nil {
		t.Fatalf("InstallMicrosoftLearnMCP: %v", err)
	}
	root := readConfigRoot(t, path)
	entry := opencodeServers(t, root)["jam"].(map[string]any)
	// v2 expresses a disabled server with the disabled key; the v1 enabled
	// flag is never written back.
	if entry["disabled"] != true {
		t.Fatalf("disabled server must persist as disabled:true, got %v", entry)
	}
	if _, has := entry["enabled"]; has {
		t.Fatalf("v1 enabled key must not be written back, got %v", entry)
	}
}

func writeAgentConfig(t *testing.T, filename string, data map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, filename)
	writeJSON(t, path, data)
	return path
}

// readConfigRoot reads the entire config back as map[string]any.
func readConfigRoot(t *testing.T, path string) map[string]any {
	t.Helper()
	var root map[string]any
	readJSON(t, path, &root)
	return root
}

// Every retired server must be swept in one pass, and the caller needs to know
// what changed — an upgrade that silently rewrites the user's MCP config with
// no output is indistinguishable from one that did nothing.
func TestRemoveRetiredMCPs_RemovesAllAndReports(t *testing.T) {
	path := writeAgentConfig(t, "opencode.json", map[string]any{
		"mcp": map[string]any{
			"ywai-kanban": map[string]any{"type": "local", "enabled": true},
			"ywai-fastfs": map[string]any{"type": "local", "enabled": true},
			"codegraph":   map[string]any{"type": "local", "enabled": true},
			"graft":       map[string]any{"type": "local", "enabled": true},
		},
		"model": "provider/model",
	})

	removed, err := RemoveRetiredMCPs(path, "opencode")
	if err != nil {
		t.Fatalf("RemoveRetiredMCPs() error = %v", err)
	}
	if len(removed) != 3 {
		t.Fatalf("removed = %v, want all retired servers", removed)
	}

	root := readConfigRoot(t, path)
	servers := opencodeServers(t, root)
	if _, still := servers["ywai-fastfs"]; still {
		t.Error("ywai-fastfs survived — the removed feature stays advertised")
	}
	if _, still := servers["ywai-kanban"]; still {
		t.Error("ywai-kanban survived")
	}
	if _, still := servers["codegraph"]; still {
		t.Error("codegraph survived — replaced by graft, must be swept")
	}
	if _, ok := servers["graft"]; !ok {
		t.Error("a live MCP server must not be collateral damage")
	}
	if root["model"] != "provider/model" {
		t.Error("unrelated top-level keys must be preserved")
	}
}

// A config with nothing retired must not be rewritten at all: touching the file
// on every install churns the user's config and its formatting for no reason.
func TestRemoveRetiredMCPs_NoOpWhenClean(t *testing.T) {
	path := writeAgentConfig(t, "opencode.json", map[string]any{
		"mcp": map[string]any{"graft": map[string]any{"enabled": true}},
	})

	removed, err := RemoveRetiredMCPs(path, "opencode")
	if err != nil {
		t.Fatalf("RemoveRetiredMCPs() error = %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want nothing", removed)
	}
}
