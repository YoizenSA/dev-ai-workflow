package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/cleanup"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/skills"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
	"github.com/spf13/cobra"
)

var uninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Remove what ywai installed (agents, skills, plugins, MCPs, config refs)",
	Long: `Removes ywai's own artifacts from your agents: the reviewer agent file
(only when it matches the ywai template), extra skills, plugin bundles and
config entries, MCP servers ywai installed, and the Claude Code TokenBank env
(if opted in, restoring the previous env). Session databases are never touched.

--purge also deletes ~/.ywai (config, caches, backups).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		purge, _ := cmd.Flags().GetBool("purge")
		yes, _ := cmd.Flags().GetBool("yes")

		fmt.Println("=== ywai uninstall ===")
		if dryRun {
			fmt.Println("\n[DRY RUN] No changes will be made.")
		} else if !yes && isInteractiveTerminal() {
			if !promptYesNo("Remove ywai-managed artifacts?", false) {
				fmt.Println("Cancelled.")
				return nil
			}
		}

		// 1. Agent profile files (name + template match only).
		if removed := removeYwaiAgents(dryRun); removed > 0 {
			fmt.Printf("  ✓ removed %d ywai agent profile file(s)\n", removed)
		} else {
			fmt.Println("  no ywai agent profile files to remove")
		}

		// 2. Extra skills ywai installed.
		removedSkills := removeYwaiSkills(dryRun)
		fmt.Printf("  ✓ removed %d ywai extra skill(s)\n", len(removedSkills))

		// 3. Plugin bundles + config entries.
		removeYwaiPlugins(dryRun)

		// 4. MCP servers ywai installed.
		removeYwaiMCPs(dryRun)

		// 4b. Daily auto-update job.
		off := false
		applyScheduler(&config.UserConfig{AutoUpdate: &off}, dryRun)

		// 5. Claude Code TokenBank env (restores previous values).
		restoreClaudeTokenBank(dryRun)

		// 5b. The trail-learnings section is re-added by install, so it is
		// excluded from the transition sweep; uninstall drops it explicitly.
		for _, md := range []string{
			filepath.Join(config.OpenCodeConfigDir(), "AGENTS.md"),
			filepath.Join(config.ClaudeConfigDir(), "CLAUDE.md"),
		} {
			if dryRun {
				fmt.Printf("  Would drop ywai:trail-learnings from %s\n", md)
				continue
			}
			if err := plugins.RemoveAgentsSection(md, "trail-learnings"); err != nil {
				fmt.Printf("  Warning: trail-learnings section: %v\n", err)
			}
		}

		// 6. ~/.ywai (config + caches) — only with --purge.
		if purge {
			dataDir := config.DataDir()
			if dryRun {
				fmt.Printf("  Would delete %s\n", dataDir)
			} else {
				if err := os.RemoveAll(dataDir); err != nil {
					fmt.Printf("  Warning: could not delete %s: %v\n", dataDir, err)
				} else {
					fmt.Printf("  ✓ deleted %s\n", dataDir)
				}
			}
		}

		fmt.Println("\nDone. Your agents keep their own settings; only ywai's artifacts were removed.")
		return nil
	},
}

func init() {
	uninstallCmd.Flags().Bool("purge", false, "also delete ~/.ywai (config, caches, backups)")
	uninstallCmd.Flags().Bool("dry-run", false, "print what would be removed without changing anything")
	uninstallCmd.Flags().Bool("yes", false, "skip the confirmation prompt")
	rootCmd.AddCommand(uninstallCmd)
}

// restoreClaudeTokenBank undoes the Claude Code TokenBank opt-in. ywai's env
// backup is the proof it was applied; the config flag may already be off
// (or ~/.ywai half gone) while Claude still points at TokenBank.
func restoreClaudeTokenBank(dryRun bool) {
	backup, _ := tokenbank.ClaudeBackupPath()
	_, statErr := os.Stat(backup)
	cfg, _ := config.LoadConfig()
	if statErr != nil && (cfg == nil || !cfg.ClaudeCodeTokenBank) {
		return
	}
	if dryRun {
		fmt.Println("  Would restore the Claude Code env")
		return
	}
	if err := tokenbank.RemoveClaudeCode(); err != nil {
		fmt.Printf("  Warning: Claude env restore: %v\n", err)
	} else {
		fmt.Println("  ✓ Claude Code env restored")
	}
}

// removeYwaiAgents deletes agent files that match ywai's shipped templates
// (the retired set plus the reviewer profile). Edited or user-written files
// stay.
func removeYwaiAgents(dryRun bool) int {
	// The transition sweep already knows which files are ywai's: run it in
	// apply mode so retired role agents + workflow exports + retired plugins
	// + AGENTS.md markers + default_agent are gone in one pass.
	// HOME artifacts only: uninstall never walks the current directory.
	actions := cleanup.Run(cleanup.Options{
		Home:  homeDirForCleanup(),
		Apply: !dryRun,
	})
	agents := 0
	for _, a := range actions {
		if strings.Contains(a, "retired ywai agent") || strings.Contains(a, "workflow") {
			agents++
		}
	}
	return agents
}

// removeYwaiSkills deletes the extra skills ywai copied into the canonical
// skills dir (ownership proven by the .ywai-extra marker, never guessed).
func removeYwaiSkills(dryRun bool) []string {
	if dryRun {
		names, _ := skills.ListAvailable()
		return names
	}
	return skills.PruneYwaiSkills(config.AgentsSkillsDir())
}

var removeYwaiPluginsBundles = []string{
	"vision-bridge.js",
	"trail-build.js",
}

// removeYwaiPlugins deletes ywai's plugin bundles and their config entries.
func removeYwaiPlugins(dryRun bool) {
	for _, a := range agent.Resolve() {
		if a.Name != "opencode" {
			continue
		}
		cfgDir := filepath.Dir(config.FindJSONCPath(config.OpenCodeConfigDir(), "opencode"))
		pluginsDir := filepath.Join(cfgDir, "plugins")
		for _, name := range removeYwaiPluginsBundles {
			path := filepath.Join(pluginsDir, name)
			if dryRun {
				fmt.Printf("  Would remove %s\n", path)
				continue
			}
			if err := os.RemoveAll(path); err == nil {
				fmt.Printf("  ✓ removed %s\n", path)
			}
		}
	}
}

// uninstallMCPIDs filters an agent's installed MCP ids down to ywai's: the
// ids ywai writes itself, plus catalog ids selected through ywai. Anything
// else is the user's or another tool's.
func uninstallMCPIDs(installed []string, cfg *config.UserConfig) []string {
	owned := map[string]bool{}
	for _, id := range plugins.YwaiMCPIDs() {
		owned[id] = true
	}
	for _, id := range cfg.EffectiveMCP() {
		if _, ok := mcp.CatalogByID(id); ok {
			owned[id] = true
		}
	}
	// Servers TokenBank served and ywai installed.
	for _, id := range cfg.TokenBankMCPs {
		owned[id] = true
	}
	var out []string
	for _, id := range installed {
		if owned[id] {
			out = append(out, id)
		}
	}
	return out
}

// removeYwaiMCPs deletes the MCP servers ywai owns from every agent config,
// and clears the selection from config.yaml.
func removeYwaiMCPs(dryRun bool) {
	for _, a := range agent.Resolve() {
		switch a.Name {
		case "opencode", "pi", "omp", "claude-code":
		default:
			continue
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			cfg = config.DefaultConfig()
		}
		for _, id := range uninstallMCPIDs(installedMCPIDs(a.Name), cfg) {
			if dryRun {
				fmt.Printf("  [%s] Would remove MCP %s\n", a.Name, id)
				continue
			}
			if _, err := removeMCPEntry(a.Name, id); err != nil {
				fmt.Printf("  [%s] Warning: remove MCP %s: %v\n", a.Name, id, err)
			} else {
				fmt.Printf("  [%s] ✓ removed MCP %s\n", a.Name, id)
			}
		}
	}
	if dryRun {
		return
	}
	if cfg, err := config.LoadConfig(); err == nil {
		cfg.MCP = nil
		_ = config.SaveConfig(cfg)
	}
}
