package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	agentprofiles "github.com/Yoizen/dev-ai-workflow/ywai/internal/agents"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/gentlai"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/versionfile"
)

// applyMode selects which managed phases run after binary upgrades.
type applyMode int

const (
	applyInstall applyMode = iota
	applyUpdate
)

// applyOpts drives the shared setup/update pipeline.
type applyOpts struct {
	Mode applyMode

	Opts            gentlai.InstallOptions
	OverwriteAgents bool

	// RestartOpenCode stops running OpenCode servers so they reload the
	// config this run wrote.
	RestartOpenCode bool
}

// applyResult collects non-fatal warnings; Fatal is a hard stop (e.g. no agents).
type applyResult struct {
	Warnings []string
	Fatal    error
}

func (r *applyResult) warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.Warnings = append(r.Warnings, msg)
	fmt.Printf("  Warning: %s\n", msg)
}

func (r *applyResult) exitCode() int {
	if r.Fatal != nil {
		return 1
	}
	if len(r.Warnings) > 0 {
		return 1
	}
	return 0
}

func (r *applyResult) printFooter(mode applyMode) {
	if r.Fatal != nil {
		fmt.Fprintf(os.Stderr, "\n=== Failed: %v ===\n", r.Fatal)
		return
	}
	if len(r.Warnings) > 0 {
		fmt.Println("\n=== Done with warnings ===")
		for _, msg := range r.Warnings {
			fmt.Printf("  - %s\n", msg)
		}
	} else {
		fmt.Println("\n=== Done! ===")
	}
	fmt.Println()
	if mode == applyUpdate {
		fmt.Println("Next step (once):")
		fmt.Println("  Reopen any OpenCode session listed above so it reloads plugins and agents.")
		return
	}
	fmt.Println("Next steps:")
	fmt.Println("  1. Open your AI agent")
	fmt.Println("  2. Run `ywai skills` to see available skills")
}

type stepCounter struct {
	cur, total int
}

func (s *stepCounter) next(title string) {
	s.cur++
	fmt.Printf("\n[%d/%d] %s...\n", s.cur, s.total, title)
}

func countApplySteps(o applyOpts) int {
	n := 0
	n++ // reseed
	n++ // list agents
	n++ // engram
	n++ // skills
	n++ // profiles
	n++ // tokenbank
	n++ // plugins + MCP
	n++ // version file
	n++ // auto-update schedule
	if o.RestartOpenCode {
		n++
	}
	return n
}

// applyManaged is the shared body for `ywai setup` and `ywai update`.
func applyManaged(o applyOpts) applyResult {
	var r applyResult

	// Update always re-applies managed state with overwrite so refreshed
	// profiles land.
	if o.Mode == applyUpdate {
		o.OverwriteAgents = true
	}

	agents, err := resolveApplyAgents(o.Opts.AgentName)
	if err != nil {
		r.Fatal = err
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return r
	}

	// Gate: OpenCode 2 is the minimum supported host. Runs before any write so
	// a machine with only the retired v1 `opencode` binary fails fast with the
	// withdrawal notice instead of receiving v2-shaped config it rejects.
	for _, a := range agents {
		if a.Name != "opencode" {
			continue
		}
		if err := agent.GateOpenCodeV2(); err != nil {
			r.Fatal = err
			fmt.Fprintf(os.Stderr, "Error: %v.\n", err)
			return r
		}
		break
	}

	// Update already printed its own banner + [pre] steps; just open the
	// managed phase. Setup has no prior banner, so print the full one.
	if o.Mode == applyUpdate {
		fmt.Println("\n[apply] Re-applying managed state...")
	} else {
		fmt.Println("=== ywai setup ===")
	}
	if o.Opts.DryRun {
		fmt.Println("\n[DRY RUN] No changes will be made.")
	}
	steps := stepCounter{total: countApplySteps(o)}

	// ── reseed ────────────────────────────────────────────────────────────
	steps.next("Re-seeding skills + agent profile cache")
	if o.Opts.DryRun {
		fmt.Println("  Would re-seed ~/.ywai skills and agent profiles.")
	} else {
		reseedData()
	}

	// ── agents ────────────────────────────────────────────────────────────
	steps.next("Detecting agents")
	for _, a := range agents {
		fmt.Printf("  Found: %s (%s)\n", a.Name, a.BinaryName)
	}

	// ── engram ────────────────────────────────────────────────────────────
	steps.next("Installing Engram")
	installEcosystem(agents, o.Opts.DryRun, o.Opts)

	// ── extra skills ──────────────────────────────────────────────────────
	steps.next("Copying ywai extra skills")
	copySkillsForAgents(agents, o.Opts.DryRun)
	if o.Opts.DryRun {
		fmt.Println("  Would install /learn-ywai + skill slash commands")
	} else if err := plugins.InstallLearnYwaiCommand(plugins.DefaultLearnYwaiCommandDirs()...); err != nil {
		fmt.Printf("  Warning: failed to install /learn-ywai: %v\n", err)
	} else if err := plugins.InstallSkillCommands("workflow-retro", plugins.DefaultLearnYwaiCommandDirs()...); err != nil {
		fmt.Printf("  Warning: failed to install /workflow-retro: %v\n", err)
	}

	// ── profiles ──────────────────────────────────────────────────────────
	steps.next("Installing agent profiles (reviewer)")
	installAgentProfiles(agents, o.Opts.DryRun, o.OverwriteAgents)

	// ── tokenbank ─────────────────────────────────────────────────────────
	steps.next("Configuring TokenBank providers")
	reapplyTokenBank(o.Opts.DryRun)

	// ── MCP + CLIs ────────────────────────────────────────────────────────
	steps.next("Installing MCP + companion CLIs")
	installPluginsForAgents(agents, o.Opts.DryRun)
	if cfg, err := config.LoadConfig(); err == nil {
		syncTokenBankMCPs(cfg, agents, o.Opts.DryRun)
	}

	// ── auto-update schedule ──────────────────────────────────────────────
	steps.next("Scheduling automatic updates")
	if cfg, err := config.LoadConfig(); err == nil {
		applyScheduler(cfg, o.Opts.DryRun)
	}

	// ── version file ──────────────────────────────────────────────────────
	steps.next("Refreshing version info")
	if o.Opts.DryRun {
		fmt.Println("  Would refresh ~/.ywai/version.json")
	} else if err := versionfile.Refresh(version, 24*time.Hour); err != nil {
		r.warnf("failed to write version info: %v", err)
	} else {
		fmt.Println("  ✓ version info refreshed")
	}

	// ── OpenCode restart ──────────────────────────────────────────────────
	// Plugins, MCP servers and agent frontmatter are read once at startup, so
	// everything written above is inert in an already-running OpenCode. Servers
	// are stopped here; interactive sessions are only reported.
	if o.RestartOpenCode {
		steps.next("Restarting OpenCode so it reloads plugins and agents")
		restartOpenCodeServers(&r, o.Opts.DryRun)
	}

	// ── strip agent frontmatter keys opencode v2 rejects ──────────────────
	// Runs after every writer: several of them rebuild these files by keeping
	// existing frontmatter lines, so a stale key survives until swept.
	if !o.Opts.DryRun {
		// OpenCodeAgentsDir may point at a host-managed location (e.g. Orca's
		// shared hooks dir). opencode itself always reads ~/.config/opencode/
		// agents, and other tooling syncs into it, so sweep both.
		seen := map[string]bool{}
		dirs := []string{config.OpenCodeAgentsDir()}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, ".config", "opencode", "agents"))
		}
		cleaned := 0
		for _, dir := range dirs {
			if dir == "" || seen[dir] {
				continue
			}
			seen[dir] = true
			cleaned += agentprofiles.StripLegacyAgentKeys(dir)
		}
		if cleaned > 0 {
			fmt.Printf("  Cleaned legacy frontmatter keys in %d agent files\n", cleaned)
		}
	}

	return r
}

// resolveApplyAgents returns the agents to install for this run.
func resolveApplyAgents(agentName string) ([]agent.Agent, error) {
	if agentName != "" {
		a, err := agent.FindByName(agentName)
		if err != nil {
			return nil, err
		}
		return []agent.Agent{*a}, nil
	}
	agents := agent.Resolve()
	if len(agents) == 0 {
		return nil, fmt.Errorf("no supported agents detected")
	}
	return agents, nil
}
