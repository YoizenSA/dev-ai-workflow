package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	agentprofiles "github.com/Yoizen/dev-ai-workflow/ywai/internal/agents"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/gentlai"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/selfupdate"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/skills"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/versionfile"
	"github.com/spf13/cobra"
)

var version = "dev"

var rootCmd = &cobra.Command{
	Use:   "ywai",
	Short: "One command to set up your AI dev environment",
	Long:  "ywai sets up OpenCode and Claude Code with TokenBank, extra skills, MCP servers, and the optional reviewer agent.",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		// Read-only commands must not seed skills/agents (and must not print
		// "no embedded data" noise).
		if skipDataSeeding(cmd) {
			_ = versionfile.Touch(version)
			return
		}

		repo := config.RepoRoot()
		isRealRepo := config.IsOurRepoByPath(repo) && repo != config.DataDir()

		// Seed skills data if skills dir is empty
		if !config.IsDirPopulated(config.DataSkillsDir()) {
			if isRealRepo {
				if err := config.SeedSkillsFrom(repo); err != nil {
					fmt.Printf("Warning: failed to seed skills from repo: %v\n", err)
				}
				if len(config.AvailableSkills()) == 0 {
					if err := config.SeedSkillsFromEmbedded(); err != nil {
						fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
					}
				}
			} else {
				if err := config.SeedSkillsFromEmbedded(); err != nil {
					fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
				}
			}

			if len(config.AvailableSkills()) == 0 && cmd.Name() != "update" {
				fmt.Fprintln(os.Stderr, "")
				fmt.Fprintln(os.Stderr, "Error: no skills available after seeding.")
				fmt.Fprintln(os.Stderr, "This usually means the binary was not built with embedded data.")
				fmt.Fprintln(os.Stderr, "")
				fmt.Fprintln(os.Stderr, "Fix: reinstall ywai from the release installer:")
				fmt.Fprintln(os.Stderr, "  curl -fsSL https://github.com/YoizenSA/dev-ai-workflow/releases/latest/download/install.sh | bash")
				fmt.Fprintln(os.Stderr, "Or, from a source checkout:")
				fmt.Fprintln(os.Stderr, "  cd ywai && bash scripts/prepare-embedded.sh && go install -tags embedded ./cmd/ywai")
			}
		}

		// Seed agent profiles if agents dir is empty
		if !config.IsDirPopulated(config.DataAgentsDir()) {
			if isRealRepo {
				if err := config.SeedAgentsFrom(repo); err != nil {
					fmt.Printf("Warning: failed to seed agents from repo: %v\n", err)
				}
			}
			if !config.IsDirPopulated(config.DataAgentsDir()) {
				if err := config.SeedAgentsFromEmbedded(); err != nil {
					fmt.Fprintf(os.Stderr, "Warning: failed to seed agent profiles: %v\n", err)
				}
			}
		}

		// Keep ~/.ywai/version.json current for the TUI status plugin. Refresh
		// is throttled (24h) and, for beta installs, backfills the prerelease
		// head even when a legacy file only cached GitHub's stable.
		_ = versionfile.Refresh(version, 24*time.Hour)
	},
}

func init() {
	rootCmd.Version = version
}

// skipDataSeeding reports commands that only need the binary + local DBs,
// not ~/.ywai skills/agents seeding.
func skipDataSeeding(cmd *cobra.Command) bool {
	// Walk to the leaf command name (e.g. "add" under "mcp").
	names := make([]string, 0, 4)
	for c := cmd; c != nil; c = c.Parent() {
		if n := c.Name(); n != "" && n != "ywai" {
			names = append(names, n)
		}
	}
	skip := map[string]bool{
		"completion": true, "help": true,
		"version": true, "ui": true,
	}
	for _, n := range names {
		if skip[n] {
			return true
		}
	}
	return false
}

func Execute() int {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func detectAgents(cmd *cobra.Command) []agent.Agent {
	agentFlag, _ := cmd.Flags().GetString("agent")
	if agentFlag != "" {
		a, err := agent.FindByName(agentFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return nil
		}
		return []agent.Agent{*a}
	}

	agents := agent.FilterProfileInstallAgents(agent.Resolve())
	if len(agents) == 0 {
		fmt.Fprintln(os.Stderr, "Error: no supported agents detected.")
		fmt.Fprintln(os.Stderr, "Supported (profile install): "+strings.Join(agent.ProfileInstallHosts, ", "))
		return nil
	}
	return agents
}

func installEcosystem(agents []agent.Agent, dryRun bool, opts gentlai.InstallOptions) {
	for _, a := range agents {
		if dryRun {
			continue
		}
		if removed, err := skills.RemoveStaleYwaiSkillLinks(a.SkillsDir); err != nil {
			fmt.Printf("  Warning: [%s] failed to clean stale legacy skill links: %v\n", a.Name, err)
		} else if len(removed) > 0 {
			fmt.Printf("  [%s] Removed stale legacy skill links: %s\n", a.Name, strings.Join(removed, ", "))
		}
	}

	if dryRun {
		fmt.Println("  Would install Engram once")
		if hosts := engramMCPHostNames(agents); len(hosts) > 0 {
			fmt.Printf("  Would wire engram MCP for %s\n", strings.Join(hosts, ", "))
		}
		return
	}
	if err := gentlai.InstallEcosystem(opts); err != nil {
		fmt.Printf("  Warning: failed to install Engram: %v\n", err)
	}

	hosts := engramMCPHostNames(agents)
	if len(hosts) == 0 {
		return
	}
	fmt.Println("  Wiring Engram MCP into agent configs...")
	if err := plugins.WireEngramMCP(hosts); err != nil {
		fmt.Printf("  Warning: %v\n", err)
		return
	}
	fmt.Printf("  ✓ engram MCP wired for %s\n", strings.Join(hosts, ", "))
}

func engramMCPHostNames(agents []agent.Agent) []string {
	if !mcpSelected("engram") {
		return nil
	}
	var hosts []string
	for _, a := range agents {
		switch a.Name {
		case "opencode", "pi", "omp", "claude-code":
			hosts = append(hosts, a.Name)
		}
	}
	return hosts
}

// summarizeAgents prints one line per phase instead of chattering per agent.
func summarizeAgents(dryRun bool, what string, names []string) {
	if len(names) == 0 {
		return
	}
	verb := "installed"
	if dryRun {
		verb = "would install"
	}
	fmt.Printf("  %s %s for %d agents: %s\n", verb, what, len(names), strings.Join(names, ", "))
}

func copySkillsForAgents(agents []agent.Agent, dryRun bool) {
	var done []string
	// opencode and claude-code share one canonical dir: OpenCode reads
	// ~/.agents/skills natively, Claude Code through per-skill compat links.
	// Every other host keeps its own per-host copy, untouched.
	var canonical []string
	var others []agent.Agent
	for _, a := range agents {
		switch a.Name {
		case "opencode", "claude-code":
			canonical = append(canonical, a.Name)
		default:
			others = append(others, a)
		}
	}
	if len(canonical) > 0 {
		dir := config.AgentsSkillsDir()
		if dryRun {
			fmt.Printf("  Would install ywai extra skills → %s (for %s)\n", dir, strings.Join(canonical, ", "))
			done = append(done, canonical...)
		} else {
			if err := skills.CopyTo(dir); err != nil {
				fmt.Printf("  Warning: failed to copy extra skills to %s: %v\n", dir, err)
			} else {
				done = append(done, canonical...)
			}
			cleanLegacySkillDuplicates(dir)
			ensureClaudeCompatLinks(dir)
		}
	}
	for _, a := range others {
		if dryRun {
			done = append(done, a.Name)
			continue
		}
		if err := skills.CopyTo(a.SkillsDir); err != nil {
			fmt.Printf("  Warning: [%s] failed to copy extra skills: %v\n", a.Name, err)
			continue
		}
		done = append(done, a.Name)
	}
	summarizeAgents(dryRun, "ywai extra skills", done)
}

// cleanLegacySkillDuplicates drops the pre-canonical per-host copies ywai
// used to write: one physical copy in ~/.agents/skills replaced them.
func cleanLegacySkillDuplicates(canonical string) {
	legacy := []string{
		filepath.Join(config.OpenCodeUserConfigDir(), "skills"),
		config.ClaudeSkillsDir(),
	}
	if removed := skills.RemoveLegacyDuplicates(canonical, legacy); len(removed) > 0 {
		fmt.Printf("  Removed %d legacy duplicate skill(s); canonical is %s\n", len(removed), canonical)
	}
}

// ensureClaudeCompatLinks keeps one link per canonical skill in
// ~/.claude/skills, the only location Claude Code guarantees.
func ensureClaudeCompatLinks(canonical string) {
	created, err := skills.EnsureClaudeCompatLinks(canonical, config.ClaudeSkillsDir())
	if err != nil {
		fmt.Printf("  Warning: Claude compat links: %v\n", err)
		return
	}
	if created > 0 {
		fmt.Printf("  Linked %d skill(s) for Claude Code\n", created)
	}
}

// installAgentProfiles installs the agent profiles ywai ships — reviewer only
// (Q1). Existing files are overwritten only when their content differs, and a
// pre-overwrite snapshot goes to ~/.ywai/agent-backups.
func installAgentProfiles(agents []agent.Agent, dryRun bool, overwriteAgents bool) {
	// Read agent profiles: prefer source dir (has latest content when running
	// from source checkout), fall back to seeded data dir.
	sourceDir := config.AgentsSourceDir()
	if !config.IsDirPopulated(sourceDir) {
		if err := config.SeedAgentsFromEmbedded(); err != nil {
			fmt.Printf("  Warning: no agent profiles available: %v\n", err)
			return
		}
		sourceDir = config.DataAgentsDir()
	}
	profiles, err := agentprofiles.LoadProfiles(sourceDir)
	if err != nil {
		fmt.Printf("  Warning: failed to load agent profiles: %v\n", err)
		return
	}
	if len(profiles) == 0 {
		fmt.Println("  No agent profiles to install.")
		return
	}

	if dryRun {
		names := make([]string, 0, len(profiles))
		for name := range profiles {
			names = append(names, filepath.Base(name))
		}
		fmt.Printf("  Would install %d agent profile(s): %s\n", len(profiles), strings.Join(names, ", "))
		return
	}

	home, _ := os.UserHomeDir()

	for _, a := range agents {
		switch a.Name {
		case "opencode":
			configPath := ""
			settingsPaths := agent.SettingsPaths()
			if p, ok := settingsPaths[a.Name]; ok && p != "" {
				configPath = p
			}
			if configPath == "" {
				continue
			}
			agentsDir := config.OpenCodeAgentsDir()

			// OpenCodeAgentsDir may resolve to a host-managed location (e.g.
			// Orca's shared hooks dir). opencode itself always reads
			// ~/.config/opencode/agents, so write the full markdown to both.
			targets := []string{agentsDir}
			if home2, err := os.UserHomeDir(); err == nil {
				canonical := filepath.Join(home2, ".config", "opencode", "agents")
				if canonical != agentsDir {
					targets = append(targets, canonical)
				}
			}
			for _, target := range targets {
				if err := agentprofiles.InstallOpenCodeMarkdown(target, profiles, overwriteAgents); err != nil {
					fmt.Printf("  [%s] Warning: markdown install failed for %s: %v\n", a.Name, target, err)
				} else {
					fmt.Printf("  [%s] Agent profiles installed (markdown) → %s\n", a.Name, target)
				}
			}

			// Sweep up orphans from past installs: any .md whose frontmatter
			// has no description makes opencode reject the whole config
			// ("Expected string | undefined, got null description").
			agentprofiles.RemoveAgentsWithoutDescription(agentsDir)

			// The primary (unnamed) agent has no markdown file, so the root
			// permission block is its only permission source. Without a shell
			// rule it falls back to "ask", which auto-denies headless.
			if err := agentprofiles.EnsureRootShellPermission(configPath); err != nil {
				fmt.Printf("  [%s] Warning: failed to grant primary shell permission: %v\n", a.Name, err)
			}

		case "claude-code":
			agentsDir := filepath.Join(home, ".claude", "agents")
			if err := agentprofiles.InstallClaude(agentsDir, profiles, overwriteAgents); err != nil {
				fmt.Printf("  [%s] Warning: %v\n", a.Name, err)
			} else {
				fmt.Printf("  [%s] Agent profiles installed → %s\n", a.Name, agentsDir)
			}

		case "pi":
			agentsDir := filepath.Join(home, ".pi", "agent", "agents")
			if err := agentprofiles.InstallPi(agentsDir, profiles, overwriteAgents); err != nil {
				fmt.Printf("  [%s] Warning: %v\n", a.Name, err)
			} else {
				fmt.Printf("  [%s] Agent profiles installed\n", a.Name)
			}
			teamProfilesDir := filepath.Join(home, ".pi", "agent")
			if err := agentprofiles.InstallPiTeamProfiles(teamProfilesDir, profiles, overwriteAgents); err != nil {
				fmt.Printf("  [%s] Warning: teammate profiles: %v\n", a.Name, err)
			} else {
				fmt.Printf("  [%s] Teammate profiles generated\n", a.Name)
			}

		case "omp":
			agentsDir := filepath.Join(home, ".omp", "agent", "agents")
			if err := agentprofiles.InstallOmp(agentsDir, profiles, overwriteAgents); err != nil {
				fmt.Printf("  [%s] Warning: %v\n", a.Name, err)
			} else {
				fmt.Printf("  [%s] Agent profiles installed → %s\n", a.Name, agentsDir)
			}
		}
	}
}

// selfUpdate upgrades the binary. When beta is true, uses the newest GitHub
// prerelease; otherwise uses /releases/latest (stable only).
func selfUpdate(beta bool) string {
	var (
		newVersion string
		err        error
	)
	if beta {
		fmt.Println("  Channel: beta (prerelease)")
		newVersion, err = selfupdate.RunBeta(version)
	} else {
		newVersion, err = selfupdate.Run(version)
	}
	if err != nil {
		fmt.Printf("  Warning: self-update failed: %v\n", err)
		if beta {
			fmt.Println("  Tip: pin a tag with install.sh, e.g.")
			fmt.Println("    curl -fsSL https://github.com/YoizenSA/dev-ai-workflow/releases/download/vX.Y.Z-beta.N/install.sh | bash -s -- vX.Y.Z-beta.N")
			return ""
		}
		fmt.Println("  Falling back to go install...")
		selfUpdateViaGo()
		return ""
	}

	if newVersion == "" {
		if beta {
			fmt.Println("  Already on latest beta.")
		} else {
			fmt.Println("  Already up to date.")
		}
		return ""
	}

	fmt.Printf("  Updated: %s → %s\n", version, newVersion)
	return newVersion
}

func selfUpdateViaGo() {
	_, err := os.Executable()
	if err != nil {
		return
	}

	fmt.Println("  Installing via go install with embedded data enabled...")
	cmd := exec.Command("go", "install", "-tags", "embedded", "github.com/Yoizen/dev-ai-workflow/ywai/cmd/ywai@latest")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Printf("  go install failed: %v\n", err)
		fmt.Println("  Try the release installer instead:")
		fmt.Println("    curl -fsSL https://github.com/YoizenSA/dev-ai-workflow/releases/latest/download/install.sh | bash")
	}
}

func reseedData() {
	os.RemoveAll(config.DataSkillsDir())
	os.RemoveAll(config.DataAgentsDir())

	if err := config.EnsureDataDir(); err != nil {
		fmt.Printf("  Warning: failed to create data directory: %v\n", err)
		return
	}

	repo := config.RepoRoot()
	isRealRepo := config.IsOurRepoByPath(repo) && repo != config.DataDir()

	// Reseed skills
	if isRealRepo {
		if err := config.SeedSkillsFrom(repo); err != nil {
			fmt.Printf("  Warning: seed skills from repo failed: %v\n", err)
		} else if len(config.AvailableSkills()) > 0 {
			fmt.Println("  Skills re-seeded from repo.")
		} else {
			fmt.Println("  Repo seed had no skills, falling back to embedded...")
			if err := config.SeedSkillsFromEmbedded(); err != nil {
				fmt.Printf("  Warning: seed skills from embedded failed: %v\n", err)
			}
		}
	} else {
		if err := config.SeedSkillsFromEmbedded(); err != nil {
			fmt.Printf("  Warning: seed skills from embedded failed: %v\n", err)
			fmt.Println("  The updated binary will seed data on next run.")
		} else {
			fmt.Println("  Skills re-seeded from embedded.")
		}
	}

	// Reseed agent profiles
	seededAgents := false
	if isRealRepo {
		if err := config.SeedAgentsFrom(repo); err == nil && config.IsDirPopulated(config.DataAgentsDir()) {
			fmt.Println("  Agent profiles re-seeded from repo.")
			seededAgents = true
		}
	}
	if !seededAgents {
		if err := config.SeedAgentsFromEmbedded(); err != nil {
			// Not fatal — agent profiles are optional
		} else {
			fmt.Println("  Agent profiles re-seeded from embedded.")
		}
	}

	// Reseed plugin bundles. The resolvers in config/data.go only seed when the
	// bundle is missing, so an upgrade used to keep serving the copy the first
	// install wrote.
	if err := config.SeedPluginsFromEmbedded(); err != nil {
		// Not fatal — a source checkout resolves bundles from plugins/*/dist.
	} else {
		fmt.Println("  Plugin bundles re-seeded from embedded.")
	}
}

// installPluginsForAgents installs the ywai plugins (manifest), the selected
// MCP servers, and the companion CLIs (`ado`, `trail`) for every detected
// agent. Q5 policy: defaults engram/trail/context7; opt-ins via config.
func installPluginsForAgents(agents []agent.Agent, dryRun bool, ponytail bool, trailBuild bool, optionalFlags map[string]bool) {
	agentSettingsPaths := agent.SettingsPaths()
	var done []string

	// Resolve the install policy once: the ~/.ywai/plugins.json override when
	// valid, the embedded manifest otherwise. Warnings surface a bad override.
	mf, manifestWarnings := plugins.LoadManifest()
	for _, w := range manifestWarnings {
		fmt.Printf("  Warning: %v\n", w)
	}
	// Flags with a dedicated toggle first; optionalFlags carries the rest.
	flags := map[string]bool{}
	for k, v := range optionalFlags {
		flags[k] = v
	}
	flags["ponytail"] = ponytail
	flags["trail-build"] = trailBuild

	for _, a := range agents {
		// Plugin/MCP handling covers the config formats ywai writes entries
		// for: opencode-style JSON and the claude-code/pi mcpServers shape.
		if a.Name != "opencode" && a.Name != "claude-code" && a.Name != "pi" && a.Name != "omp" {
			continue
		}

		configPath, ok := agentSettingsPaths[a.Name]
		if a.Name == "claude-code" {
			// MCP servers live in ~/.claude.json; settings.json has no
			// mcpServers field. Resolve before the empty check so the gate
			// tests the file the entries actually go to.
			configPath = plugins.MCPConfigPath(a.Name, configPath)
			if _, err := os.Stat(configPath); err != nil {
				configPath = ""
			}
		}
		if !ok || configPath == "" {
			fmt.Printf("  [%s] No config path found, skipping plugins\n", a.Name)
			continue
		}
		if a.Name == "omp" {
			ompPath, err := mcp.EntryTargetPath("omp")
			if err != nil {
				fmt.Printf("  [%s] Warning: cannot resolve MCP config path: %v\n", a.Name, err)
				continue
			}
			configPath = ompPath
		}

		if dryRun {
			done = append(done, a.Name)
			continue
		}

		// Drop MCP servers ywai used to install and has since removed, so the
		// agent stops advertising tools whose backing command is gone.
		if removed, err := plugins.RemoveRetiredMCPs(configPath, a.Name); err != nil {
			fmt.Printf("  [%s] Warning: failed to remove retired MCPs: %v\n", a.Name, err)
		} else if len(removed) > 0 {
			fmt.Printf("  [%s] Removed retired MCP(s): %s\n", a.Name, strings.Join(removed, ", "))
		}

		// Remove legacy mcp-vision MCP (replaced by vision-bridge plugin).
		if err := plugins.RemoveVisionMCP(configPath, a.Name); err != nil {
			fmt.Printf("  [%s] Warning: failed to remove mcp-vision MCP: %v\n", a.Name, err)
		}

		// What installs is policy, not code: the manifest (~/.ywai/plugins.json
		// override, embedded default otherwise) decides per id, agent and flag.
		for _, r := range plugins.RunManifest(mf, a.Name, configPath, flags) {
			switch {
			case r.Err != nil:
				fmt.Printf("  [%s] Warning: failed to install %s: %v\n", a.Name, r.ID, r.Err)
			}
		}

		// Orca runs OpenCode from its own config dir and redeploys the legacy
		// status plugin there, so retire it and install the bridge there too.
		if a.Name == "opencode" {
			if orcaCfg := plugins.OrcaSharedConfigPath(); orcaCfg != "" {
				for _, r := range plugins.RunManifest(plugins.Manifest{Install: []plugins.ManifestEntry{{ID: "orca-status"}}}, a.Name, orcaCfg, flags) {
					if r.Err != nil {
						fmt.Printf("  [%s] Warning: Orca status bridge: %v\n", a.Name, r.Err)
					}
				}
			}
		}

		// Selected MCP servers (defaults + opt-ins from config) into this
		// agent's config. engram/trail are wired below, once, for all hosts.
		applySelectedMCPs(a, configPath, dryRun)

		// Remove leftover Azure DevOps plugin entries from older installs. ywai
		// now drives Azure DevOps through the `ado` skill (Bash CLI) instead of
		// the in-process plugin, so its tools must not stay registered.
		if err := plugins.RemoveAdoPluginFromConfig(configPath, a.Name); err != nil {
			fmt.Printf("  [%s] Warning: failed to remove Azure DevOps plugin entries: %v\n", a.Name, err)
		}
		done = append(done, a.Name)
	}
	summarizeAgents(dryRun, "plugins + MCP", done)

	// Older ywai wrote MCP entries into ~/.claude/settings.json, which
	// Claude Code ignores. Every write now goes to ~/.claude.json; drop
	// the stale copies so only one entry per server remains.
	if !dryRun {
		if removed, err := plugins.RemoveYwaiMCPsFromClaudeSettings(); err != nil {
			fmt.Printf("  Warning: failed to clean stale Claude MCP entries: %v\n", err)
		} else if len(removed) > 0 {
			fmt.Printf("  ✓ Removed stale MCP entr(ies) from ~/.claude/settings.json: %s\n", strings.Join(removed, ", "))
		}

		if err := plugins.RemoveAdoPluginConfigFile(); err != nil {
			fmt.Printf("  Warning: failed to remove ADO plugin config file: %v\n", err)
		}

		// Install the `ado` CLI globally so the agent can drive Azure DevOps via
		// the `ado` skill (Bash). Non-fatal: if npm is missing or it fails, the
		// user can run `npm i -g @cioffinahuel/opencode-ado` manually later.
		fmt.Println("\n  Installing Azure DevOps CLI (`ado`)...")
		if err := plugins.InstallAdoCLI(); err != nil {
			fmt.Printf("  Warning: %v\n", err)
		} else if v, ok := plugins.AdoCLIInfo(); ok {
			if v == "" {
				fmt.Println("  ✓ ado CLI installed (version unknown)")
			} else {
				fmt.Printf("  ✓ ado CLI installed (v%s)\n", v)
			}
		}

		// Install the `trail` CLI (Trail, formerly Graft). Also uninstalls the
		// legacy @nanonets/graft package. Non-fatal: the user can run
		// `npm i -g @trailhq/trail-code` manually later.
		fmt.Println("\n  Installing Trail CLI (`trail`)...")
		if err := plugins.InstallTrailCLI(); err != nil {
			fmt.Printf("  Warning: %v\n", err)
		} else if v, ok := plugins.TrailInfo(); ok {
			if v == "" {
				fmt.Println("  ✓ trail CLI installed (version unknown)")
			} else {
				fmt.Printf("  ✓ trail CLI installed (v%s)\n", v)
			}
		}

		// OpenCode's `browse` (agents drive the real browser). `browse install`
		// writes its own MCP entry per agent. Non-fatal.
		if mcpSelected("browse") {
			fmt.Println("\n  Installing browse (`browse`)...")
			if err := plugins.InstallBrowseCLI(done); err != nil {
				fmt.Printf("  Warning: %v\n", err)
			} else {
				fmt.Println("  ✓ browse wired")
				if !plugins.BrowseExtensionConnected() {
					fmt.Println("  Browser extension not connected: run `browse extension`")
				}
			}
		}

		// Rewrite a pre-rename `graft` MCP entry into `trail`.
		if migrated := plugins.MigrateGraftMCP(); len(migrated) > 0 {
			fmt.Printf("  ✓ graft MCP entry migrated to trail (%s)\n", strings.Join(migrated, ", "))
		}

		// Wire the trail MCP server into the agent config natively
		// (`trail mcp` entry written by ywai, not `trail init`), so no
		// instruction files are rewritten unexpectedly.
		if mcpSelected("trail") {
			fmt.Println("  Wiring Trail MCP into agent configs...")
			if err := plugins.WireTrailMCP(); err != nil {
				fmt.Printf("  Warning: %v\n", err)
			} else {
				fmt.Println("  ✓ trail MCP wired")
			}
		}

		// Learnings go to Engram: drop trail's Stop nudge (re-added by
		// trail init/upgrade, so this runs every time) and write the rule.
		plugins.EnforceTrailLearningsEngram()
	} else {
		fmt.Println("  Would install Azure DevOps CLI (`ado`)")
		fmt.Println("  Would install Trail CLI (`trail`) and remove legacy @nanonets/graft")
		fmt.Println("  Would wire Trail MCP into opencode")
	}
}
