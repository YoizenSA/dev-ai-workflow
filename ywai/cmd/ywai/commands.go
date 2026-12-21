package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/cleanup"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/gentlai"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/selfupdate"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/skills"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// DefaultTokenBankURL is the suggested TokenBank origin during setup. It is a
// prompt default, not a hardcoded endpoint: the user can always edit it.
const DefaultTokenBankURL = "https://tokenbank.local.ysocial.net"

// ---------------------------------------------------------------------------
// setup (hidden alias: install)
// ---------------------------------------------------------------------------

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set up your AI dev environment (TokenBank, skills, MCPs, reviewer)",
	Long: `One command setup:

  1. TokenBank URL + API key (prompts; flags/env for CI)
  2. Optional MCP opt-ins (jam, chrome-devtools); internal ones such as grafana come from TokenBank
  3. Optional: use TokenBank for Claude Code too
  4. Engram, extra skills, the reviewer agent profile, plugins, companion CLIs

Defaults: engram + trail + context7 MCPs. Run again any time to re-apply.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSetup(cmd, applyInstall)
	},
}

// installCmd is the old name of setup, kept as a hidden alias for one release.
var installCmd = &cobra.Command{
	Use:     "install [skill...]",
	Short:   "Set up the ywai environment, or install optional TokenBank skills by name",
	Example: "  ywai install\n  ywai install convert-documents-to-markdown",
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return setSkillOptIn(args, true)
		}
		return runSetup(cmd, applyInstall)
	},
}

// runSetup is the shared body of setup/install. interactive collects the
// TokenBank credentials, the MCP opt-ins and the Claude Code opt-in, persists
// them to config.yaml, then runs the managed pipeline.
func runSetup(cmd *cobra.Command, mode applyMode) error {
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	urlFlag, _ := cmd.Flags().GetString("url")
	keyFlag, _ := cmd.Flags().GetString("key")
	modelFlag, _ := cmd.Flags().GetString("model")
	modelFlag = strings.TrimSpace(modelFlag)

	interactive := isInteractiveTerminal()

	// A non-interactive run must be an explicit request. Without this gate a
	// bare `ywai install` from a script, CI step or test harness performs a
	// real install on whatever machine it runs on.
	if !interactive && !dryRun && agentFlagOf(cmd) == "" && !hasTokenBankInput(urlFlag, keyFlag) {
		return fmt.Errorf("setup needs --dry-run, --agent, or TokenBank credentials (--url/--key or YWAI_TOKENBANK_URL/YWAI_TOKENBANK_KEY) when stdin is not a terminal")
	}

	agents := detectAgents(cmd)
	if agents == nil {
		os.Exit(1)
	}

	// Transition cleanup runs first so the migration in it (config.json →
	// config.yaml) is done before the config below is read.
	// HOME artifacts only: the repo walk (.atl / .codegraph under the cwd)
	// is an explicit `ywai doctor --fix`, never a setup side effect.
	actions := cleanup.Run(cleanup.Options{
		Home:  homeDirForCleanup(),
		Apply: !dryRun,
	})
	if len(actions) > 0 {
		fmt.Println("\n[cleanup] Old-install artifacts")
		for _, a := range actions {
			fmt.Printf("  %s\n", a)
		}
	}

	// Read the config AFTER the migration so old credentials survive.
	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}

	// Snapshot so any prompt that changes cfg is persisted.
	before := *cfg
	before.MCP = slices.Clone(cfg.MCP)

	// ── TokenBank credentials ─────────────────────────────────────────────
	url, key := resolveTokenBank(urlFlag, keyFlag, cfg)
	if url == "" && key == "" && interactive {
		url = promptDefault("TokenBank URL", DefaultTokenBankURL)
		key = strings.TrimSpace(promptHidden("TokenBank API key"))
	}
	haveTokenBank := url != "" && key != ""
	if !haveTokenBank {
		fmt.Println("  No TokenBank credentials: skipping provider configuration (agents keep their current setup).")
	}

	// ── MCP opt-ins (Q5) ──────────────────────────────────────────────────
	if interactive && cfg.MCP == nil {
		promptOptInMCPs(cfg, func(id string) bool {
			return promptYesNo(fmt.Sprintf("Install the %s MCP?", mcpDisplayName(id)), false)
		})
	}

	// ── Claude Code opt-in (Q4) ───────────────────────────────────────────
	claudeDetected := false
	for _, a := range agents {
		if a.Name == "claude-code" {
			claudeDetected = true
			break
		}
	}
	if haveTokenBank && claudeDetected && interactive && !cfg.ClaudeCodeTokenBank {
		fmt.Println()
		fmt.Println("  Use TokenBank for Claude Code too? This replaces your Claude login.")
		if promptYesNo("Configure Claude Code with TokenBank", false) {
			cfg.ClaudeCodeTokenBank = true
		}
	}

	// ── persist what changed ──────────────────────────────────────────────
	if !dryRun {
		if haveTokenBank {
			cfg.TokenBankURL = url
			cfg.TokenBankAPIKey = key
		}
		if modelFlag != "" {
			cfg.DefaultModel = modelFlag
		}
		if cfg.MCP == nil && !interactive {
			// Persist the defaults so `mcp remove` sticks without a prompt.
			cfg.MCP = slices.Clone(config.DefaultMCPs)
		}
		if !reflect.DeepEqual(before, *cfg) {
			if err := config.SaveConfig(cfg); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
		}
	}

	result := applyManaged(applyOpts{
		Mode:            mode,
		Opts:            gentlai.InstallOptions{AgentName: agentFlagOf(cmd), DryRun: dryRun},
		OverwriteAgents: true,
		RestartOpenCode: true,
	})
	// --model is an explicit choice: it overwrites the current `model`.
	if modelFlag != "" && !dryRun {
		if err := tokenbank.SetOpenCodeDefaultModel(modelFlag, "", true); err != nil {
			fmt.Printf("  Warning: default model: %v\n", err)
		}
	}
	result.printFooter(mode)
	if code := result.exitCode(); code != 0 {
		os.Exit(code)
	}
	return nil
}

// resolveTokenBank picks the TokenBank URL and key from flags, then the
// environment, then the stored config. A key with no URL anywhere gets
// DefaultTokenBankURL.
func resolveTokenBank(urlFlag, keyFlag string, cfg *config.UserConfig) (url, key string) {
	url = strings.TrimSpace(urlFlag)
	key = strings.TrimSpace(keyFlag)
	if url == "" {
		url = strings.TrimSpace(os.Getenv("YWAI_TOKENBANK_URL"))
	}
	if key == "" {
		key = strings.TrimSpace(os.Getenv("YWAI_TOKENBANK_KEY"))
	}
	if url == "" {
		url = cfg.TokenBankURL
	}
	if key == "" {
		key = cfg.TokenBankAPIKey
	}
	if url == "" && key != "" {
		url = DefaultTokenBankURL
	}
	return url, key
}

// promptOptInMCPs asks for each opt-in MCP. The selection starts from the
// effective set, so an opt-in adds to the defaults instead of replacing them.
func promptOptInMCPs(cfg *config.UserConfig, ask func(id string) bool) {
	list := cfg.EffectiveMCP()
	for _, id := range config.OptInMCPs {
		if !slices.Contains(list, id) && ask(id) {
			list = append(list, id)
		}
	}
	if cfg.MCP != nil || !slices.Equal(list, config.DefaultMCPs) {
		cfg.MCP = list
	}
}

// mcpSelected reports whether id is in the effective MCP selection. engram
// and trail are wired by their own installers, which must honor it too.
func mcpSelected(id string) bool {
	cfg, err := config.LoadConfig()
	if err != nil {
		return true
	}
	return slices.Contains(cfg.InstalledMCP(), id)
}

// agentFlagOf returns the --agent value the command carries ("" when unset).
func agentFlagOf(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("agent")
	return v
}

// hasTokenBankInput reports whether credentials arrived from a flag or the
// environment — the explicit non-interactive opt-in for setup.
func hasTokenBankInput(urlFlag, keyFlag string) bool {
	return strings.TrimSpace(urlFlag) != "" || strings.TrimSpace(keyFlag) != "" ||
		strings.TrimSpace(os.Getenv("YWAI_TOKENBANK_URL")) != "" ||
		strings.TrimSpace(os.Getenv("YWAI_TOKENBANK_KEY")) != ""
}

// ---------------------------------------------------------------------------
// update
// ---------------------------------------------------------------------------

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update ywai and re-apply managed state",
	Long: `Self-update the ywai binary (latest stable, or --beta for prereleases),
then re-apply everything it manages from the stored configuration:
skills, agent profiles, TokenBank providers, plugins and MCPs.`,
	Run: func(cmd *cobra.Command, args []string) {
		beta, _ := cmd.Flags().GetBool("beta")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		if auto, _ := cmd.Flags().GetBool("auto"); auto && !dryRun {
			os.Exit(runAutoUpdate(agentFlagOf(cmd)))
		}

		fmt.Println("=== ywai update ===")
		if dryRun {
			fmt.Println("\n[DRY RUN] No changes will be made.")
		} else {
			newVersion := selfUpdate(beta)
			// A replaced binary would keep serving the old code if we
			// continued in-process; re-exec so the new build does the work.
			if newVersion != "" {
				exe, err := selfupdate.ResolvedExecutable()
				if err == nil {
					reexecSelf(exe)
				}
			}
		}

		// Transition cleanup runs on every update so an upgrade from an old
		// install lands clean without manual steps.
		// HOME artifacts only, same as setup.
		actions := cleanup.Run(cleanup.Options{
			Home:  homeDirForCleanup(),
			Apply: !dryRun,
		})
		if len(actions) > 0 {
			fmt.Println("\n[cleanup] Old-install artifacts")
			for _, a := range actions {
				fmt.Printf("  %s\n", a)
			}
		}

		result := applyManaged(applyOpts{
			Mode:            applyUpdate,
			Opts:            gentlai.InstallOptions{AgentName: agentFlagOf(cmd), DryRun: dryRun},
			OverwriteAgents: true,
			RestartOpenCode: true,
		})
		result.printFooter(applyUpdate)
		if code := result.exitCode(); code != 0 {
			os.Exit(code)
		}
	},
}

// ---------------------------------------------------------------------------
// info commands
// ---------------------------------------------------------------------------

var agentsCmd = &cobra.Command{
	Use:   "agents",
	Short: "List detected AI agents",
	Run: func(cmd *cobra.Command, args []string) {
		detected := agent.Resolve()
		if len(detected) == 0 {
			fmt.Println("No agents detected.")
			fmt.Println("\nSupported agents:")
			for _, name := range agent.AvailableNames() {
				fmt.Printf("  - %s\n", name)
			}
			return
		}
		fmt.Println("Detected agents:")
		for _, a := range detected {
			fmt.Printf("  - %s (%s)\n", a.Name, a.SkillsDir)
		}
	},
}

var skillsCmd = &cobra.Command{
	Use:   "skills",
	Short: "List your TokenBank skills; add/remove optional ones",
	Run: func(cmd *cobra.Command, args []string) {
		list, err := skillsList()
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		for _, s := range list {
			fmt.Println(s)
		}
		fmt.Printf("\nTotal: %d. Install an optional one with: ywai install <skill>\n", len(list))
	},
}

var skillsSyncCmd = &cobra.Command{
	Use:   "sync [name...]",
	Short: "Compare third-party skills with their upstream (dry-run unless --apply)",
	Long: `For each skill whose .ywai-extra marker records source/source_path/source_ref,
fetch the upstream repo and compare. A skill identical to upstream at source_ref
is updated to upstream HEAD with --apply; one with local edits is never
overwritten, its diffs are printed for review. --apply writes into the repo
checkout's ywai/skills and must run inside the dev-ai-workflow repo.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		apply, _ := cmd.Flags().GetBool("apply")
		dir := skills.UpstreamSourceDir()
		if apply {
			repoDir, err := repoSkillsDir()
			if err != nil {
				return err
			}
			dir = repoDir
		}
		res := skills.SyncUpstream(dir, args, apply)
		counts := map[string]int{}
		for _, r := range res {
			counts[r.Status]++
			line := fmt.Sprintf("%-32s %s", r.Name, r.Status)
			switch r.Status {
			case skills.UpstreamUpdate:
				if apply {
					line += " -> updated to " + r.NewRef
				}
			case skills.UpstreamLocalEdits:
				line += " (needs review)"
			case skills.UpstreamError:
				line += ": " + r.Error
			}
			fmt.Println(line)
			if r.Status == skills.UpstreamLocalEdits || (r.Status == skills.UpstreamUpdate && !apply) {
				fmt.Println(r.Diff)
			}
		}
		fmt.Printf("\n%d up to date, %d update available, %d local edits, %d errors\n",
			counts[skills.UpstreamCurrent], counts[skills.UpstreamUpdate], counts[skills.UpstreamLocalEdits], counts[skills.UpstreamError])
		return nil
	},
}

// repoSkillsDir finds ywai/skills in the dev-ai-workflow checkout containing cwd.
func repoSkillsDir() (string, error) {
	dir, _ := os.Getwd()
	for {
		if config.IsOurRepoByPath(dir) {
			for _, c := range []string{filepath.Join(dir, "ywai", "skills"), filepath.Join(dir, "skills")} {
				if config.IsDirPopulated(c) {
					return c, nil
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("--apply must run inside the dev-ai-workflow repo checkout (no ywai/skills found above %s)", mustGetwd())
		}
		dir = parent
	}
}

func mustGetwd() string { wd, _ := os.Getwd(); return wd }

// skillsList returns the ywai extra skills available to copy, sorted.
func skillsList() ([]string, error) {
	cfg, err := config.LoadConfig()
	if err != nil {
		return nil, err
	}
	catalog, err := skills.Catalog(cfg.TokenBankURL, cfg.TokenBankAPIKey)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(catalog))
	for _, s := range catalog {
		state := s.Install
		if s.Install == "optional" {
			state = "optional, not installed"
			if slices.Contains(cfg.TokenBankSkillsOptIn, s.ID) {
				state = "optional, installed"
			}
		}
		if s.Source != "" {
			state += ", skills.sh " + s.Source
		}
		names = append(names, fmt.Sprintf("%-32s %s", s.ID, state))
	}
	sort.Strings(names)
	return names, nil
}

// ---------------------------------------------------------------------------
// doctor
// ---------------------------------------------------------------------------

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check the ywai environment",
	Long: `Read-only health check: data dir, tool binaries, agents, TokenBank
connectivity, MCP selection, skills, and what a transition cleanup would do.

--fix applies the cleanup and re-applies the managed state from the stored
configuration.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fix, _ := cmd.Flags().GetBool("fix")

		if err := gentlai.Doctor(); err != nil {
			fmt.Printf("  Warning: %v\n", err)
		}
		printTrailDoctor()

		fmt.Println("\n── agents ──")
		detected := agent.Resolve()
		if len(detected) == 0 {
			fmt.Println("  none detected")
		}
		for _, a := range detected {
			fmt.Printf("  [ok]  %-12s %s\n", a.Name, a.SkillsDir)
		}

		fmt.Println("\n── tokenbank ──")
		cfg, err := config.LoadConfig()
		if err != nil {
			fmt.Printf("  [warn] config unreadable: %v\n", err)
			cfg = config.DefaultConfig()
		}
		if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
			fmt.Println("  [warn] not configured (run `ywai setup`)")
		} else {
			fmt.Printf("  [ok]  url %s (key %s)\n", cfg.TokenBankURL, maskKey(cfg.TokenBankAPIKey))
			if models, err := tokenbank.FetchModels(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
				fmt.Printf("  [warn] /v1/models: %v\n", err)
			} else {
				fmt.Printf("  [ok]  /v1/models: %d models reachable\n", len(models.Models))
			}
			if cfg.ClaudeCodeTokenBank {
				fmt.Println("  [ok]  Claude Code opt-in: on")
			}
		}

		fmt.Println("\n── mcp ──")
		installed := installedMCPIDs("opencode")
		for _, id := range cfg.EffectiveMCP() {
			_, known := mcp.CatalogByID(id)
			mark := "ok "
			state := "selected"
			if !known {
				mark = "warn"
				state = "unknown catalog id"
			}
			if contains(installed, id) {
				state += " + installed"
			}
			fmt.Printf("  [%s] %-15s %s\n", mark, id, state)
		}
		for _, id := range installed {
			if !contains(cfg.EffectiveMCP(), id) {
				fmt.Printf("  [ok ] %-15s installed (not selected; `ywai mcp remove %s` to drop)\n", id, id)
			}
		}

		fmt.Println("\n── skills ──")
		if names, err := skillsList(); err == nil {
			fmt.Printf("  [ok]  %d extra skills available (`ywai skills`)\n", len(names))
		} else {
			fmt.Printf("  [warn] skills: %v\n", err)
		}
		wd, _ := os.Getwd()
		for _, sk := range skills.Scan(wd).Skills {
			if len(sk.Entries) < 2 {
				continue
			}
			fmt.Printf("  [warn] %s: %s, %d copies (remove extras in `ywai ui`)\n", sk.Name, sk.Status, len(sk.Entries))
			for _, e := range sk.Entries {
				fmt.Printf("         %s\n", e.Path)
			}
		}

		fmt.Println("\n── transition cleanup ──")
		// The cwd walk (.atl / .codegraph) is part of an explicit --fix only;
		// both passes use the same scope so --fix applies what was listed.
		repo := ""
		if fix {
			repo = repoDirForCleanup()
		}
		actions := cleanup.Run(cleanup.Options{
			Home:  homeDirForCleanup(),
			Repo:  repo,
			Apply: false,
		})
		if len(actions) == 0 {
			fmt.Println("  [ok]  nothing to clean")
		}
		for _, a := range actions {
			fmt.Printf("  %s\n", a)
		}

		if fix {
			fmt.Println("\n── fix ──")
			if len(actions) > 0 {
				applyd := cleanup.Run(cleanup.Options{
					Home:  homeDirForCleanup(),
					Repo:  repo,
					Apply: true,
				})
				fmt.Printf("  ✓ %d cleanup action(s) applied\n", len(applyd))
			}
			// applyManaged re-applies TokenBank itself.
			result := applyManaged(applyOpts{
				Mode:            applyUpdate,
				Opts:            gentlai.InstallOptions{DryRun: false},
				OverwriteAgents: false,
				RestartOpenCode: true,
			})
			_ = result
			fmt.Println("  ✓ managed state re-applied")
		}
		return nil
	},
}

func printTrailDoctor() {
	fmt.Println("\n── trail ──")
	if v, ok := plugins.TrailInfo(); ok {
		if v != "" {
			fmt.Printf("  trail: installed (%s)\n", v)
		} else {
			fmt.Println("  trail: installed (version unknown)")
		}
	} else {
		fmt.Println("  trail: NOT on PATH (run `ywai setup` / npm i -g @trailhq/trail-code)")
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// mcp
// ---------------------------------------------------------------------------

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "List, add, remove, and authenticate MCP servers",
}

var mcpListCmd = &cobra.Command{
	Use:   "list",
	Short: "List MCP servers: selection, tier, and installed state",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		selected := map[string]bool{}
		for _, id := range cfg.EffectiveMCP() {
			selected[id] = true
		}
		installed := installedMCPIDs("opencode")

		entries := mcp.Catalog()
		rows := make([]string, 0, len(entries)+2)
		for _, e := range entries {
			tier := "opt-in"
			if contains(config.DefaultMCPs, e.ID) {
				tier = "default"
			} else if contains(config.OptInMCPs, e.ID) {
				tier = "setup option"
			}
			state := tier
			if selected[e.ID] {
				state += " · selected"
			}
			if contains(installed, e.ID) {
				state += " · installed"
			}
			rows = append(rows, fmt.Sprintf("  %-15s %-38s %s", e.ID, e.Name, state))
		}
		// engram/trail/context7 come from the catalog loop above when present;
		// engram and trail are wired outside the catalog writer, so list them
		// even though Catalog() covers them.
		for _, id := range []string{"engram", "trail"} {
			if _, ok := mcp.CatalogByID(id); ok {
				continue
			}
			state := "default"
			if selected[id] {
				state += " · selected"
			}
			if contains(installed, id) {
				state += " · installed"
			}
			rows = append(rows, fmt.Sprintf("  %-15s %-38s %s", id, id, state))
		}
		loadTokenBankMCPs(cfg)
		for _, e := range mcp.RemoteEntries() {
			state := "tokenbank required"
			if tokenBankOptional[e.ID] {
				state = "tokenbank optional"
				if contains(cfg.TokenBankMCPsOptIn, e.ID) {
					state += " · selected"
				}
			}
			if contains(installed, e.ID) {
				state += " · installed"
			}
			rows = append(rows, fmt.Sprintf("  %-15s %-38s %s", e.ID, e.Name, state))
		}
		sort.Strings(rows)
		for _, r := range rows {
			fmt.Println(r)
		}
		return nil
	},
}

var mcpAddCmd = &cobra.Command{
	Use:   "add <server-id>",
	Short: "Install an MCP server and select it for future runs",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		entry, ok := mcp.CatalogByID(id)
		if !ok {
			if cfg, err := config.LoadConfig(); err == nil {
				loadTokenBankMCPs(cfg)
				entry, ok = mcp.CatalogByID(id)
			}
		}
		if !ok {
			return fmt.Errorf("unknown MCP server %q. Run `ywai mcp list` to see available servers", id)
		}
		if entry.Source == "tokenbank" && entry.Type == "remote" && !entry.ClientAuth {
			if err := mcp.ProbeRemote(entry); err != nil {
				return err
			}
		}
		urlFlag, _ := cmd.Flags().GetString("url")
		envFlags, _ := cmd.Flags().GetStringSlice("env")

		creds := map[string]string{}
		for _, kv := range envFlags {
			k, v, found := strings.Cut(kv, "=")
			if !found {
				return fmt.Errorf("--env expects KEY=VALUE, got %q", kv)
			}
			creds[strings.TrimSpace(k)] = v
		}

		missing := mcp.ValidateCreds(entry.RequiredEnv, creds)
		if len(missing) > 0 && isInteractiveTerminal() {
			for _, spec := range missing {
				v := promptHidden(fmt.Sprintf("%s (%s)", spec.Name, spec.Description))
				creds[spec.Name] = strings.TrimSpace(v)
			}
			missing = mcp.ValidateCreds(entry.RequiredEnv, creds)
		}
		if len(missing) > 0 {
			names := make([]string, 0, len(missing))
			for _, spec := range missing {
				names = append(names, spec.Name+" ("+spec.Description+")")
			}
			return fmt.Errorf("%s needs %s. Re-run with --env KEY=VALUE", entry.ID, strings.Join(names, ", "))
		}

		if entry.URLRequired && urlFlag == "" {
			if isInteractiveTerminal() {
				urlFlag = strings.TrimSpace(promptDefault(fmt.Sprintf("%s URL", entry.Name), ""))
			}
			if urlFlag == "" {
				return fmt.Errorf("%s needs an endpoint URL. Re-run with --url", entry.ID)
			}
		}

		if wiredByYwai[id] {
			return fmt.Errorf("%s is installed by ywai's own wiring; nothing to add", id)
		}

		agents := detectAgents(cmd)
		if agents == nil {
			os.Exit(1)
		}
		for _, a := range agents {
			if err := installCatalogEntry(a, entry, urlFlag, creds); err != nil {
				fmt.Printf("  [%s] Warning: %v\n", a.Name, err)
			} else {
				fmt.Printf("  [%s] ✓ %s installed\n", a.Name, id)
			}
		}
		if entry.Source == "tokenbank" {
			// TokenBank decides who gets it; opting in keeps an optional one
			// across updates (a required one is always kept).
			if cfg, err := config.LoadConfig(); err == nil && !slices.Contains(cfg.TokenBankMCPsOptIn, id) {
				cfg.TokenBankMCPsOptIn = append(cfg.TokenBankMCPsOptIn, id)
				if err := config.SaveConfig(cfg); err != nil {
					return fmt.Errorf("saving selection: %w", err)
				}
			}
			fmt.Printf("\nSelected %s (served by TokenBank; setup/update keep it installed)\n", id)
			return nil
		}
		if err := addMCPSelection(id); err != nil {
			return fmt.Errorf("saving selection: %w", err)
		}
		fmt.Printf("\nSelected %s in ~/.ywai/config.yaml (setup/update keep it installed)\n", id)
		return nil
	},
}

var mcpRemoveCmd = &cobra.Command{
	Use:   "remove <server-id>",
	Short: "Remove an MCP server from the agent configs and the selection",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		agents := detectAgents(cmd)
		if agents == nil {
			os.Exit(1)
		}
		if err := removeMCPFromAgents(id); err != nil {
			fmt.Printf("  Warning: %v\n", err)
		}
		if err := removeMCPSelection(id); err != nil {
			return fmt.Errorf("saving selection: %w", err)
		}
		fmt.Printf("Removed %s\n", id)
		return nil
	},
}

var mcpEnableCmd = &cobra.Command{
	Use:        "enable <server-id>",
	Short:      "Alias of `ywai mcp add`",
	Args:       cobra.ExactArgs(1),
	Deprecated: "use `ywai mcp add`",
	RunE: func(cmd *cobra.Command, args []string) error {
		return mcpAddCmd.RunE(cmd, args)
	},
}

var mcpDisableCmd = &cobra.Command{
	Use:        "disable <server-id>",
	Short:      "Alias of `ywai mcp remove`",
	Args:       cobra.ExactArgs(1),
	Deprecated: "use `ywai mcp remove`",
	RunE: func(cmd *cobra.Command, args []string) error {
		return mcpRemoveCmd.RunE(cmd, args)
	},
}

var mcpAuthCmd = &cobra.Command{
	Use:   "auth <server-id>",
	Short: "Authenticate an MCP server via OAuth",
	Long: `Starts the OAuth Authorization Code flow (with PKCE) for a remote MCP server.

Opens your browser to the server's authorization URL, starts a local
callback server on a random port, exchanges the code for tokens, and
persists them in ~/.ywai/mcp-tokens/.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		entry, ok := mcp.CatalogByID(id)
		if !ok {
			return fmt.Errorf("unknown MCP server %q. Run `ywai mcp list` to see supported servers", id)
		}
		if !entry.HasOAuth() {
			return fmt.Errorf("server %q does not require OAuth (AuthType=%q)", id, entry.AuthType)
		}
		return mcp.StartOAuthFlow(cmd.Context(), entry)
	},
}

// ---------------------------------------------------------------------------
// ui (hidden alias: serve)
// ---------------------------------------------------------------------------

var uiCmd = &cobra.Command{
	Use:          "ui",
	Short:        "Serve the minimal ywai UI (TokenBank key, MCPs, skills)",
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		port, _ := cmd.Flags().GetInt("port")
		return runUIServer(port)
	},
}

// serveCmd is the old name of ui, kept as a hidden alias for one release. The
// legacy flags are accepted and ignored: the UI is foreground-only now.
//
// Old autostart units (systemd, launchd, schtasks) still run `ywai serve` at
// every login, with no terminal. There it retires the legacy control server
// and exits instead of starting the UI and opening a browser.
var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the control ywai server",
	RunE: func(cmd *cobra.Command, args []string) error {
		if !isInteractiveTerminal() {
			for _, a := range cleanup.RetireLegacyControlServer(homeDirForCleanup()) {
				fmt.Println(a)
			}
			fmt.Println("The ywai control server is retired; run `ywai ui` from a terminal.")
			return nil
		}
		port, _ := cmd.Flags().GetInt("port")
		return runUIServer(port)
	},
}

// ---------------------------------------------------------------------------
// tokenbank
// ---------------------------------------------------------------------------

var tokenbankCmd = &cobra.Command{
	Use:   "tokenbank",
	Short: "Configure agents to use TokenBank proxy",
}

var tokenbankSetupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Save TokenBank URL and API key to ywai config",
	RunE: func(cmd *cobra.Command, args []string) error {
		url := mustString(cmd, "url")
		key := mustString(cmd, "key")
		if url == "" {
			return fmt.Errorf("--url is required")
		}
		if key == "" {
			return fmt.Errorf("--key is required")
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		cfg.TokenBankURL = url
		cfg.TokenBankAPIKey = key
		if err := config.SaveConfig(cfg); err != nil {
			return err
		}
		fmt.Println("TokenBank configuration saved.")
		fmt.Printf("  URL: %s\n", url)
		fmt.Printf("  Key: %s\n", maskKey(key))
		fmt.Println("\nVerifying connection...")
		models, err := tokenbank.FetchModels(url, key)
		if err != nil {
			fmt.Printf("  ⚠ Warning: could not connect to TokenBank: %v\n", err)
			fmt.Println("  Config saved anyway. Run 'ywai tokenbank configure' when the server is available.")
			return nil
		}
		fmt.Printf("  ✓ Connected! %d models available (default: %s)\n", len(models.Models), models.DefaultModel)
		return nil
	},
}

var tokenbankConfigureCmd = &cobra.Command{
	Use:   "configure",
	Short: "Configure agents to use TokenBank proxy",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
			return fmt.Errorf("TokenBank not configured. Run 'ywai tokenbank setup --url <url> --key <key>' first")
		}
		fmt.Println("=== TokenBank Configure ===")
		fmt.Printf("  Server: %s\n\n", cfg.TokenBankURL)
		switch agentFlag := mustString(cmd, "agent"); agentFlag {
		case "":
			if err := configureTokenBankProviders(cfg); err != nil {
				return fmt.Errorf("some agents failed:\n%w", err)
			}
		case "opencode":
			if err := tokenbank.ConfigureOpenCode(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
				return fmt.Errorf("error configuring opencode: %w", err)
			}
		case "pi":
			if err := tokenbank.ConfigurePi(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
				return fmt.Errorf("error configuring pi: %w", err)
			}
		case "omp", "oh-my-pi":
			if err := tokenbank.ConfigureOmp(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
				return fmt.Errorf("error configuring omp: %w", err)
			}
		default:
			return fmt.Errorf("unknown agent %q. Use: opencode, pi, omp", agentFlag)
		}
		fmt.Println("\nDone! Restart your agents to pick up the new configuration.")
		return nil
	},
}

// ---------------------------------------------------------------------------
// shared helpers
// ---------------------------------------------------------------------------

// configureTokenBankProviders applies the stored TokenBank credentials to
// opencode/pi/omp, plus Claude Code when opted in (restoring Claude's env
// when not). Returns joined errors so
// callers can warn without aborting the rest of the pipeline.
func configureTokenBankProviders(cfg *config.UserConfig) error {
	var errs []error
	if err := tokenbank.ConfigureOpenCode(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
		errs = append(errs, fmt.Errorf("opencode: %w", err))
	}
	// Re-apply the stored default model; a user's own `model` is kept.
	if err := tokenbank.SetOpenCodeDefaultModel(cfg.DefaultModel, cfg.DefaultModel, false); err != nil {
		errs = append(errs, fmt.Errorf("opencode default model: %w", err))
	}
	if err := tokenbank.ConfigurePi(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
		errs = append(errs, fmt.Errorf("pi: %w", err))
	}
	if err := tokenbank.ConfigureOmp(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
		errs = append(errs, fmt.Errorf("omp: %w", err))
	}
	if cfg.ClaudeCodeTokenBank {
		if err := tokenbank.ConfigureClaudeCode(cfg.TokenBankURL, cfg.TokenBankAPIKey); err != nil {
			errs = append(errs, fmt.Errorf("claude-code: %w", err))
		}
	} else if err := tokenbank.RemoveClaudeCode(); err != nil {
		// Opted out (or never in): restore Claude's previous env. Idempotent.
		errs = append(errs, fmt.Errorf("claude-code restore: %w", err))
	}
	if len(errs) > 0 {
		msgs := make([]string, 0, len(errs))
		for _, e := range errs {
			msgs = append(msgs, "  ✗ "+e.Error())
		}
		return fmt.Errorf("some agents failed:\n%s", strings.Join(msgs, "\n"))
	}
	return nil
}

// reapplyTokenBank re-runs the TokenBank configuration during setup/update
// when credentials are present. ConfigureAll re-fetches the model list, so
// this also refreshes models. It is a no-op when TokenBank was never set up,
// and never fails the run.
func reapplyTokenBank(dryRun bool) {
	cfg, err := config.LoadConfig()
	if err != nil || cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
		return
	}

	fmt.Println("\n[post] Re-applying TokenBank configuration...")
	if dryRun {
		fmt.Printf("  Would refresh models and re-configure agents against %s.\n", cfg.TokenBankURL)
		return
	}

	if err := configureTokenBankProviders(cfg); err != nil {
		fmt.Printf("  Warning: %v\n", err)
		return
	}
	fmt.Printf("  ✓ Models refreshed and agents re-pointed at %s\n", cfg.TokenBankURL)
}

// mcpDisplayName returns a human label for an MCP id.
func mcpDisplayName(id string) string {
	if e, ok := mcp.CatalogByID(id); ok && e.Name != "" {
		return e.Name
	}
	return id
}

// installedMCPIDs lists the MCP server ids present in one agent's config.
func installedMCPIDs(target string) []string {
	servers, err := mcp.ReadAgentConfig(target)
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(servers))
	for id := range servers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func maskKey(key string) string {
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + strings.Repeat("*", len(key)-4)
}

// homeDirForCleanup resolves the cleanup home, isolated for tests.
var homeDirForCleanup = func() string {
	home, _ := os.UserHomeDir()
	return home
}

// repoDirForCleanup resolves the cleanup repo (cwd), isolated for tests.
var repoDirForCleanup = func() string {
	dir, _ := os.Getwd()
	return dir
}

func isInteractiveTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func promptDefault(label, def string) string {
	if def != "" {
		fmt.Printf("  %s [%s]: ", label, def)
	} else {
		fmt.Printf("  %s: ", label)
	}
	var line string
	_, _ = fmt.Scanln(&line)
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptHidden(label string) string {
	fmt.Printf("  %s: ", label)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return ""
	}
	return string(b)
}

// promptYesNo asks a yes/no question; def is the answer for a bare Enter.
func promptYesNo(label string, def bool) bool {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Printf("  %s %s ", label, hint)
	var line string
	_, _ = fmt.Scanln(&line)
	line = strings.ToLower(strings.TrimSpace(line))
	switch line {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	default:
		return def
	}
}

// openBrowser opens url in the default browser; a var so tests can stub it.
var openBrowser = func(url string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", url).Start()
	case "windows":
		_ = exec.Command("cmd", "/c", "start", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

// ---------------------------------------------------------------------------
// registration
// ---------------------------------------------------------------------------

func init() {
	for _, c := range []*cobra.Command{setupCmd, installCmd} {
		c.Flags().StringP("agent", "a", "", "set up a specific agent only (opencode, claude-code, pi, omp)")
		c.Flags().Bool("dry-run", false, "print what would happen without changing anything")
		c.Flags().String("url", "", "TokenBank URL (default: "+DefaultTokenBankURL+")")
		c.Flags().String("key", "", "TokenBank API key (prefer the prompt or YWAI_TOKENBANK_KEY)")
		c.Flags().String("model", "", "TokenBank model id to set as OpenCode's default model")
	}
	// Legacy install-only flags, accepted as deprecated no-ops for one release.
	for _, f := range []string{"tui", "mcp", "meta-mcp", "jev-gate", "jev-compaction", "autostart"} {
		installCmd.Flags().Bool(f, false, "deprecated: no-op")
		_ = installCmd.Flags().MarkHidden(f)
	}
	installCmd.Flags().StringSlice("group", nil, "deprecated: no-op")
	_ = installCmd.Flags().MarkHidden("group")
	installCmd.Flags().Bool("all-groups", false, "deprecated: no-op")
	_ = installCmd.Flags().MarkHidden("all-groups")
	installCmd.Flags().String("profile", "", "deprecated: no-op")
	_ = installCmd.Flags().MarkHidden("profile")

	updateCmd.Flags().Bool("beta", false, "update to the latest beta (prerelease)")
	updateCmd.Flags().StringP("agent", "a", "", "re-apply for a specific agent only")
	updateCmd.Flags().Bool("dry-run", false, "print what would happen without changing anything")
	updateCmd.Flags().Bool("auto", false, "scheduled unattended update (logs to ~/.ywai/auto-update.log)")
	_ = updateCmd.Flags().MarkHidden("auto")
	// ywai installs no OpenCode plugins anymore; the old toggles stay as hidden
	// no-ops so existing scripts passing them keep working.
	for _, c := range []*cobra.Command{setupCmd, installCmd, updateCmd} {
		for _, f := range []string{"ponytail", "trail-build"} {
			c.Flags().Bool(f, false, "deprecated: no-op")
			_ = c.Flags().MarkHidden(f)
		}
	}

	skillsCmd.AddCommand(skillsSyncCmd, skillsAddCmd, skillsRemoveCmd)
	skillsSyncCmd.Flags().Bool("apply", false, "update clean skills to upstream HEAD (repo checkout only)")

	doctorCmd.Flags().Bool("fix", false, "apply the transition cleanup and re-apply managed state")

	mcpCmd.AddCommand(mcpListCmd, mcpAddCmd, mcpRemoveCmd, mcpEnableCmd, mcpDisableCmd, mcpAuthCmd)
	mcpAddCmd.Flags().String("url", "", "endpoint URL for per-deployment MCP servers")
	mcpAddCmd.Flags().StringSlice("env", nil, "credential as KEY=VALUE (repeatable)")

	uiCmd.Flags().IntP("port", "p", 5768, "port for the ywai UI server")
	serveCmd.Flags().IntP("port", "p", 5768, "port for the ywai UI server")
	serveCmd.Flags().BoolP("background", "b", false, "deprecated: the UI runs in the foreground")
	_ = serveCmd.Flags().MarkHidden("background")
	serveCmd.Flags().Bool("no-update", false, "deprecated: no-op")
	_ = serveCmd.Flags().MarkHidden("no-update")

	tokenbankCmd.AddCommand(tokenbankSetupCmd, tokenbankConfigureCmd)
	tokenbankSetupCmd.Flags().String("url", "", "TokenBank instance URL (e.g. https://tokenbank.example.com)")
	tokenbankSetupCmd.Flags().String("key", "", "TokenBank proxy API key")
	tokenbankConfigureCmd.Flags().String("agent", "", "Agent to configure: opencode, pi, omp (default: all)")

	rootCmd.AddCommand(
		setupCmd, installCmd, updateCmd, agentsCmd, skillsCmd, doctorCmd,
		mcpCmd, uiCmd, serveCmd, tokenbankCmd,
	)
}

func mustString(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return strings.TrimSpace(v)
}
