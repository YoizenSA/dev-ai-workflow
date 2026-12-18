package main

import (
	"fmt"
	"os"
	"sort"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
)

// installCatalogEntry writes one catalog server into one agent's config,
// supporting credentials and a per-deployment URL override. It goes through
// mcp.WriteAgentConfig (BuildEntryShape) so creds land in the env map.
func installCatalogEntry(a agent.Agent, entry mcppkg.CatalogEntry, url string, creds map[string]string) error {
	shape := mcppkg.BuildEntryShape(a.Name, entry, creds)
	urlKey := "url"
	if a.Name == "antigravity" {
		urlKey = "serverUrl"
	}
	if entry.URLRequired {
		if url == "" {
			return fmt.Errorf("%s needs an endpoint URL", entry.ID)
		}
		if entry.Type == "remote" {
			shape[urlKey] = url
		}
	} else if url != "" && entry.Type == "remote" {
		shape[urlKey] = url
	}
	if _, err := mcppkg.WriteAgentConfig(a.Name, entry.ID, shape); err != nil {
		return err
	}
	return nil
}

// wiredByYwai are the MCP ids ywai wires itself through dedicated paths:
// engram (installEcosystem → WireEngramMCP) and trail (WireTrailMCP). They are
// still listed in config.mcp so `mcp remove` can turn them off, but the
// generic catalog writer must not double-write them.
var wiredByYwai = map[string]bool{
	"engram": true,
	"trail":  true,
	"browse": true,
}

// applySelectedMCPs installs the MCP servers selected in config into one
// agent's config. engram/trail are wired once by their dedicated installers,
// so they are skipped here.
func applySelectedMCPs(a agent.Agent, configPath string, dryRun bool) {
	cfg, err := config.LoadConfig()
	if err != nil {
		fmt.Printf("  [%s] Warning: cannot read ywai config: %v\n", a.Name, err)
		return
	}
	selected := effectiveMCPSet(cfg)
	for _, id := range selected {
		if wiredByYwai[id] {
			continue
		}
		if dryRun {
			fmt.Printf("  [%s] Would install MCP %s\n", a.Name, id)
			continue
		}
		if err := plugins.InstallCatalogMCP(configPath, a.Name, id); err != nil {
			fmt.Printf("  [%s] Warning: failed to install MCP %s: %v\n", a.Name, id, err)
		}
	}
}

// removeMCPEntry deletes one MCP id from one agent's config, resolving the
// claude-code redirect to ~/.claude.json and omp's mcp.json.
func removeMCPEntry(name, id string) (string, error) {
	return mcppkg.RemoveAgentConfig(name, id)
}

// effectiveMCPSet returns the sorted, de-duplicated MCP ids to install.
func effectiveMCPSet(cfg *config.UserConfig) []string {
	ids := cfg.EffectiveMCP()
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = trimMCPID(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func trimMCPID(id string) string {
	for len(id) > 0 && (id[0] == ' ' || id[0] == '\t') {
		id = id[1:]
	}
	for len(id) > 0 && (id[len(id)-1] == ' ' || id[len(id)-1] == '\t') {
		id = id[:len(id)-1]
	}
	return id
}

// addMCPSelection adds id to the config's mcp list (creating the explicit list
// from the defaults when it was never set) and persists it.
func addMCPSelection(id string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}
	set := map[string]bool{}
	list := make([]string, 0)
	for _, have := range cfg.EffectiveMCP() {
		if !set[have] {
			set[have] = true
			list = append(list, have)
		}
	}
	if !set[id] {
		list = append(list, id)
	}
	cfg.MCP = list
	return config.SaveConfig(cfg)
}

// removeMCPSelection removes id from the config's mcp list and persists it.
func removeMCPSelection(id string) error {
	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}
	list := make([]string, 0, len(cfg.MCP))
	for _, have := range cfg.EffectiveMCP() {
		if have != id {
			list = append(list, have)
		}
	}
	cfg.MCP = list
	return config.SaveConfig(cfg)
}

// removeMCPFromAgents deletes one MCP entry from every agent config ywai
// writes, so the agent stops loading a server the user removed.
func removeMCPFromAgents(id string) error {
	settingsPaths := agent.SettingsPaths()
	var errs []error
	for name, configPath := range settingsPaths {
		switch name {
		case "opencode", "pi", "omp", "claude-code":
		default:
			continue
		}
		if name == "claude-code" {
			configPath = plugins.MCPConfigPath(name, configPath)
		} else if name == "omp" {
			p, err := mcppkg.EntryTargetPath("omp")
			if err != nil {
				continue
			}
			configPath = p
		}
		if configPath == "" {
			continue
		}
		if _, err := os.Stat(configPath); err != nil {
			continue
		}
		if _, err := mcppkg.RemoveAgentConfig(name, id); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// syncTokenBankMCPs installs every required MCP server TokenBank serves, plus
// the optional ones the user opted in to, into every agent (no reachability
// probe: the user may be off VPN), and removes ids ywai installed earlier
// that are no longer served or no longer wanted. A failed
// fetch changes nothing.
func syncTokenBankMCPs(cfg *config.UserConfig, agents []agent.Agent, dryRun bool) {
	if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
		return
	}
	served := fetchTokenBankMCPs(cfg.TokenBankURL, cfg.TokenBankAPIKey)
	if served == nil {
		if os.Getenv("YWAI_DEBUG") != "" {
			fmt.Fprintln(os.Stderr, "debug: tokenbank MCP list unavailable; leaving TokenBank MCPs as they are")
		}
		return
	}
	optIn := map[string]bool{}
	for _, id := range cfg.TokenBankMCPsOptIn {
		optIn[id] = true
	}
	keep := map[string]bool{}
	var ids []string
	for _, m := range served {
		if m.ID == "" || m.URL == "" || (m.Optional() && !optIn[m.ID]) {
			continue
		}
		keep[m.ID] = true
		ids = append(ids, m.ID)
		entry := mcppkg.CatalogEntry{ID: m.ID, Name: m.Name, Description: m.Description, Type: "remote", URL: m.URL, Tools: m.Tools, Source: "tokenbank"}
		if dryRun {
			fmt.Printf("  Would install TokenBank MCP %s\n", m.ID)
			continue
		}
		for _, a := range agents {
			if !mcppkg.SupportsTarget(a.Name) {
				continue
			}
			if err := installCatalogEntry(a, entry, "", nil); err != nil {
				fmt.Printf("  [%s] Warning: install %s: %v\n", a.Name, m.ID, err)
			}
		}
		fmt.Printf("  ✓ TokenBank MCP %s\n", m.ID)
	}
	if dryRun {
		return
	}
	for _, id := range cfg.TokenBankMCPs {
		if !keep[id] {
			_ = removeMCPFromAgents(id)
			fmt.Printf("  ✓ removed TokenBank MCP %s (no longer served or opted out)\n", id)
		}
	}
	cfg.TokenBankMCPs = ids
	if err := config.SaveConfig(cfg); err != nil {
		fmt.Printf("  Warning: cannot save ywai config: %v\n", err)
	}
}
