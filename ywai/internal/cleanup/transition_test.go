package cleanup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func retiredTemplate(t *testing.T, name string) string {
	t.Helper()
	return strings.TrimSpace(mustRead(t, filepath.Join("retired_agents", name+".md")))
}

func withFrontmatter(body string) string {
	return "---\ndescription: \"test\"\nmode: all\n---\n\n" + body
}

// TestCleanRetiredRoleAgentsOnlyOnTemplateMatch pins Q7: old role agents are
// removed only when the file name is a retired name AND the prompt body still
// matches the template ywai shipped. reviewer stays; edited files and unrelated
// agents stay.
func TestCleanRetiredRoleAgentsOnlyOnTemplateMatch(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	ocAgents := filepath.Join(home, ".config", "opencode", "agents")
	claudeAgents := filepath.Join(home, ".claude", "agents")
	piAgents := filepath.Join(home, ".pi", "agent", "agents")
	ompAgents := filepath.Join(home, ".omp", "agent", "agents")

	askBody := retiredTemplate(t, "ask")
	devBody := retiredTemplate(t, "dev")
	orchBody := retiredTemplate(t, "orchestrator")

	// Template matches with non-canonical frontmatter (model line, permissions).
	mustWrite(t, filepath.Join(ocAgents, "ask.md"), withFrontmatter(askBody))
	mustWrite(t, filepath.Join(ocAgents, "orchestrator.md"),
		withFrontmatter(orchBody+"\n\n<!-- ywai:orchestration-policy -->\npolicy\n<!-- /ywai:orchestration-policy -->"))
	mustWrite(t, filepath.Join(claudeAgents, "core", "ask.md"), withFrontmatter(askBody))
	mustWrite(t, filepath.Join(piAgents, "dev.md"), withFrontmatter(devBody))
	mustWrite(t, filepath.Join(ompAgents, "dev.md"), withFrontmatter(devBody))

	// Kept: reviewer is no longer retired; edited role agents and user agents stay.
	mustWrite(t, filepath.Join(ocAgents, "reviewer.md"), withFrontmatter("# Reviewer\ncustom"))
	mustWrite(t, filepath.Join(ocAgents, "dev.md"), withFrontmatter(devBody+"\n\nMy own edits."))
	mustWrite(t, filepath.Join(ocAgents, "my-agent.md"), withFrontmatter(askBody))
	mustWrite(t, filepath.Join(claudeAgents, "reviewer.md"), withFrontmatter("# Reviewer"))

	// Legacy sidecars are ywai artifacts and are removed with the templates.
	mustWrite(t, filepath.Join(ocAgents, ".ywai-groups.json"), `{"ask":"core","reviewer":"core"}`)
	mustWrite(t, filepath.Join(ocAgents, "delegations.json"), `{}`)

	actions := Run(Options{Home: home, Repo: repo, Apply: true})
	if len(actions) == 0 {
		t.Fatal("expected actions")
	}

	for _, p := range []string{
		filepath.Join(ocAgents, "ask.md"),
		filepath.Join(ocAgents, "orchestrator.md"),
		filepath.Join(claudeAgents, "core", "ask.md"),
		filepath.Join(piAgents, "dev.md"),
		filepath.Join(ompAgents, "dev.md"),
		filepath.Join(ocAgents, ".ywai-groups.json"),
		filepath.Join(ocAgents, "delegations.json"),
	} {
		if exists(p) {
			t.Errorf("%s should have been removed", p)
		}
	}
	for _, p := range []string{
		filepath.Join(ocAgents, "reviewer.md"),
		filepath.Join(ocAgents, "dev.md"),
		filepath.Join(ocAgents, "my-agent.md"),
		filepath.Join(claudeAgents, "reviewer.md"),
	} {
		if !exists(p) {
			t.Errorf("%s must be kept", p)
		}
	}
	if !strings.Contains(mustRead(t, filepath.Join(ocAgents, "dev.md")), "My own edits.") {
		t.Error("edited dev.md content changed")
	}
}

// TestCleanWorkflowsRemovesJsonAndExports pins Q7: workflow JSONs under
// ~/.ywai/workflows and the agents/commands they exported are removed, while
// unrelated user files stay.
func TestCleanWorkflowsRemovesJsonAndExports(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	oc := filepath.Join(home, ".config", "opencode")
	claude := filepath.Join(home, ".claude")
	workflows := filepath.Join(home, ".ywai", "workflows")

	wf := `{
  "id": "patrol",
  "name": "patrol",
  "nodes": [
    {"id": "start", "type": "start"},
    {"id": "runner", "type": "subAgent", "name": "scenario-runner", "data": {"name": "scenario-runner"}},
    {"id": "feedback", "type": "subAgent", "data": {"name": "QA Feedback"}},
    {"id": "end", "type": "end"}
  ],
  "connections": []
}`
	mustWrite(t, filepath.Join(workflows, "patrol.json"), wf)
	mustWrite(t, filepath.Join(workflows, "notes.txt"), "keep me")
	mustWrite(t, filepath.Join(oc, "agents", "patrol-orchestrator.md"), "---\ndescription: x\n---\n\nx")
	mustWrite(t, filepath.Join(oc, "agents", "patrol-scenario-runner.md"), "---\ndescription: x\n---\n\nx")
	mustWrite(t, filepath.Join(oc, "agents", "patrol-qa-feedback.md"), "---\ndescription: x\n---\n\nx")
	mustWrite(t, filepath.Join(oc, "agents", ".ywai-groups.json"),
		`{"patrol-orchestrator":"patrol","patrol-scenario-runner":"patrol","patrol-qa-feedback":"patrol"}`)
	mustWrite(t, filepath.Join(oc, "commands", "patrol.md"), "---\ndescription: x\nagent: patrol-orchestrator\n---\n\nrun patrol")
	mustWrite(t, filepath.Join(claude, "commands", "patrol.md"), "---\nagent: patrol-orchestrator\n---\nrun patrol")

	// Same names, no ownership proof: a user file stays.
	mustWrite(t, filepath.Join(claude, "agents", "patrol-orchestrator.md"), "x")
	mustWrite(t, filepath.Join(claude, "commands", "ship.md"), "my own ship command")
	mustWrite(t, filepath.Join(workflows, "ship.json"), `{"id":"ship","name":"ship","nodes":[]}`)

	// Unrelated user agent/command that share no workflow prefix.
	mustWrite(t, filepath.Join(oc, "agents", "patrol-custom.md"), "user agent")
	mustWrite(t, filepath.Join(oc, "commands", "my-command.md"), "user command")

	Run(Options{Home: home, Repo: repo, Apply: true})

	for _, p := range []string{
		filepath.Join(workflows, "patrol.json"),
		filepath.Join(oc, "agents", "patrol-orchestrator.md"),
		filepath.Join(oc, "agents", "patrol-scenario-runner.md"),
		filepath.Join(oc, "agents", "patrol-qa-feedback.md"),
		filepath.Join(oc, "commands", "patrol.md"),
		filepath.Join(claude, "commands", "patrol.md"),
	} {
		if exists(p) {
			t.Errorf("%s should have been removed", p)
		}
	}
	for _, p := range []string{
		filepath.Join(workflows, "notes.txt"),
		filepath.Join(oc, "agents", "patrol-custom.md"),
		filepath.Join(oc, "commands", "my-command.md"),
		filepath.Join(claude, "agents", "patrol-orchestrator.md"),
		filepath.Join(claude, "commands", "ship.md"),
	} {
		if !exists(p) {
			t.Errorf("%s must be kept", p)
		}
	}
}

// TestCleanRetiredPluginsKeepsActive pins Q7: retired plugin bundles, entries,
// command, skill and key file are removed; trail-build and other active plugins
// stay.
func TestCleanRetiredPluginsKeepsUserPlugins(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	oc := filepath.Join(home, ".config", "opencode")
	plugins := filepath.Join(oc, "plugins")

	for _, p := range []string{
		"advisor.js",
		"background-agents.js",
		"background-agents-notify/index.js",
		"jev-gate.js",
		"jev-compaction.js",
		"ywai-logo/index.tsx",
		"trail-build.js",
		"vision-bridge.js",
		"orca-status/index.tsx",
		"user-plugin.js",
	} {
		mustWrite(t, filepath.Join(plugins, p), "x")
	}
	mustWrite(t, filepath.Join(oc, "commands", "advisor.md"), "x")
	mustWrite(t, filepath.Join(home, ".agents", "skills", "jev-gate", "SKILL.md"), "x")
	mustWrite(t, filepath.Join(home, ".ywai", "jev-gate.json"), `{"apiKey":"k"}`)
	seeded := filepath.Join(home, ".ywai", "plugins")
	mustWrite(t, filepath.Join(seeded, "vision-bridge.js"), "x")
	mustWrite(t, filepath.Join(seeded, "trail-build.js"), "x")
	mustWrite(t, filepath.Join(seeded, "tui", "orca-status.tsx"), "x")

	mustWrite(t, filepath.Join(oc, "opencode.json"), `{
  "plugins": [
    "advisor.js",
    "/home/u/.config/opencode/plugins/background-agents.js",
    "/home/u/.config/opencode/plugins/ywai-logo",
    "/home/u/.config/opencode/plugins/trail-build.js",
    "/home/u/.config/opencode/plugins/vision-bridge.js",
    "/home/u/.config/opencode/plugins/orca-status",
    "@dietrichgebert/ponytail"
  ],
  "model": "keep-me"
}`)
	mustWrite(t, filepath.Join(oc, "cli.json"), `{"plugins": ["/x/plugins/ywai-logo", "/x/plugins/background-agents-notify", "/x/plugins/orca-status"]}`)
	mustWrite(t, filepath.Join(oc, "tui.json"), `{"plugin": ["/x/plugins/background-agents-notify", "/x/plugins/orca-status"]}`)

	actions := Run(Options{Home: home, Repo: repo, Apply: true})
	if len(actions) == 0 {
		t.Fatal("expected actions")
	}

	for _, p := range []string{
		filepath.Join(plugins, "advisor.js"),
		filepath.Join(plugins, "background-agents.js"),
		filepath.Join(plugins, "background-agents-notify"),
		filepath.Join(plugins, "jev-gate.js"),
		filepath.Join(plugins, "jev-compaction.js"),
		filepath.Join(plugins, "ywai-logo"),
		filepath.Join(oc, "commands", "advisor.md"),
		filepath.Join(home, ".agents", "skills", "jev-gate"),
		filepath.Join(home, ".ywai", "jev-gate.json"),
		filepath.Join(plugins, "trail-build.js"),
		filepath.Join(plugins, "vision-bridge.js"),
		filepath.Join(plugins, "orca-status"),
		filepath.Join(seeded, "vision-bridge.js"),
		filepath.Join(seeded, "trail-build.js"),
		filepath.Join(seeded, "tui", "orca-status.tsx"),
	} {
		if exists(p) {
			t.Errorf("%s should have been removed", p)
		}
	}
	if !exists(filepath.Join(plugins, "user-plugin.js")) {
		t.Error("user plugin must be kept")
	}

	root := readJSON(t, filepath.Join(oc, "opencode.json"))
	got := toStrings(root["plugins"])
	if len(got) != 0 {
		t.Errorf("opencode.json plugins = %v, want none", got)
	}
	if root["model"] != "keep-me" {
		t.Error("unrelated opencode.json key lost")
	}

	cli := readJSON(t, filepath.Join(oc, "cli.json"))
	if got := toStrings(cli["plugins"]); len(got) != 0 {
		t.Errorf("cli.json plugins = %v, want none", got)
	}
	tui := readJSON(t, filepath.Join(oc, "tui.json"))
	if got := toStrings(tui["plugin"]); len(got) != 0 {
		t.Errorf("tui.json plugin = %v, want none", got)
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}

// TestCleanDefaultAgentOnlyManagedValues pins Q7: default_agent is removed
// only when it holds a value ywai itself could have written — or when it
// names a ywai role agent that the sweep removed and that no longer exists as
// a file. A default that points at nothing is ywai's breakage to undo; a
// default that points at an agent the user still has is theirs to keep.
func TestCleanDefaultAgentOnlyManagedValues(t *testing.T) {
	cases := []struct {
		value string
		gone  bool
		// agentFile, when set, is created under agents/ so the default points
		// at an agent that still exists.
		agentFile string
	}{
		{"orchestrator", true, ""},
		{"gentle-orchestrator", true, ""},
		{"qa-orchestrator", true, ""},
		{"build", true, ""},
		{"plan", true, ""},
		{"qa", true, ""},
		// Only the agreed set: any other value is the user's.
		{"dev", false, ""},
		{"dev", false, "dev.md"},
		{"my-agent", false, ""},
	}
	for _, tc := range cases {
		name := "value_" + tc.value
		if tc.agentFile != "" {
			name += "_with_file"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			oc := filepath.Join(home, ".config", "opencode")
			if tc.agentFile != "" {
				mustWrite(t, filepath.Join(oc, "agents", tc.agentFile), "---\ndescription: mine\n---\n\nmine\n")
			}
			mustWrite(t, filepath.Join(oc, "opencode.json"),
				`{"default_agent":"`+tc.value+`","model":"keep"}`)
			Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
			root := readJSON(t, filepath.Join(oc, "opencode.json"))
			_, present := root["default_agent"]
			if tc.gone && present {
				t.Errorf("default_agent %q should have been removed", tc.value)
			}
			if !tc.gone {
				if !present || root["default_agent"] != tc.value {
					t.Errorf("default_agent %q must be preserved, got %v", tc.value, root["default_agent"])
				}
			}
			if root["model"] != "keep" {
				t.Error("unrelated key lost")
			}
		})
	}
}

// TestCleanAgentsMdTemplateAndMarkers pins Q7: the curated template is removed
// only on exact match; ywai marker blocks are stripped without touching the
// rest; custom files are left alone.
func TestCleanAgentsMdTemplateAndMarkers(t *testing.T) {
	template := strings.TrimSpace(mustRead(t, "agents_md_template.md"))

	t.Run("exact template removed", func(t *testing.T) {
		home := t.TempDir()
		path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
		mustWrite(t, path, template+"\n")
		Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
		if exists(path) {
			t.Error("exact template AGENTS.md should be removed")
		}
	})

	t.Run("markers stripped and rest kept", func(t *testing.T) {
		home := t.TempDir()
		path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
		content := template + "\n\n" +
			"<!-- BEGIN ywai:trail-learnings -->\nrule\n<!-- END ywai:trail-learnings -->\n\n" +
			"<!-- BEGIN ywai:sdd -->old<!-- END ywai:sdd -->\n\n" +
			"<!-- gentle-ai:persona -->\nmy persona\n<!-- /gentle-ai:persona -->\n"
		mustWrite(t, path, content)
		Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
		if !exists(path) {
			t.Fatal("AGENTS.md must not be removed when it holds non-ywai content")
		}
		got := mustRead(t, path)
		if strings.Contains(got, "BEGIN ywai:sdd") {
			t.Errorf("other ywai marker block survived:\n%s", got)
		}
		// The installer still writes the trail-learnings section on every
		// setup/update, so the sweep must not fight it.
		if !strings.Contains(got, "BEGIN ywai:trail-learnings") {
			t.Errorf("trail-learnings block should be kept for the installer:\n%s", got)
		}
		if !strings.Contains(got, "my persona") {
			t.Errorf("non-ywai content was lost:\n%s", got)
		}
	})

	t.Run("custom file untouched", func(t *testing.T) {
		home := t.TempDir()
		path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
		mustWrite(t, path, "# My rules\n\n- be nice\n")
		actions := Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
		if len(actions) != 0 {
			t.Errorf("custom AGENTS.md produced actions: %v", actions)
		}
		if mustRead(t, path) != "# My rules\n\n- be nice\n" {
			t.Error("custom AGENTS.md must not be modified")
		}
	})

	t.Run("claude markdown marker stripped", func(t *testing.T) {
		home := t.TempDir()
		path := filepath.Join(home, ".claude", "CLAUDE.md")
		mustWrite(t, path, "# Mine\n\n<!-- BEGIN ywai:sdd-old -->\nrule\n<!-- END ywai:sdd-old -->\n\ntail\n")
		Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
		got := mustRead(t, path)
		if strings.Contains(got, "BEGIN ywai:") || !strings.Contains(got, "# Mine") || !strings.Contains(got, "tail") {
			t.Errorf("unexpected CLAUDE.md after cleanup:\n%s", got)
		}
	})
}

// TestCleanMigratesLegacyConfigJSON pins Q7/Q10: config.json fields merge into
// config.yaml (yaml wins), retired yaml keys are dropped, permissions are 0600
// and the JSON file is deleted.
func TestCleanMigratesLegacyConfigJSON(t *testing.T) {
	home := t.TempDir()
	yw := filepath.Join(home, ".ywai")
	jsonPath := filepath.Join(yw, "config.json")
	yamlPath := filepath.Join(yw, "config.yaml")
	mustWrite(t, jsonPath, `{
  "provider": "opencode",
  "tokenbank_url": "https://json.example",
  "tokenbank_api_key": "secret-key",
  "agents": ["opencode", "claude-code"],
  "default_mcp": true
}`)
	mustWrite(t, yamlPath, `role_defaults:
  dev:
    agent: dev
active_orchestrator_profile: deep
vision_model: keep-me
tokenbank_url: https://yaml.example
`)

	// Dry run reports but changes nothing.
	dry := Run(Options{Home: home, Repo: t.TempDir(), Apply: false})
	if len(dry) == 0 {
		t.Fatal("dry run should report config migration")
	}
	if !exists(jsonPath) {
		t.Fatal("dry run removed config.json")
	}

	Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
	if exists(jsonPath) {
		t.Error("legacy config.json should be removed")
	}
	data, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["tokenbank_url"] != "https://yaml.example" {
		t.Errorf("yaml tokenbank_url = %v, want existing yaml value to win", got["tokenbank_url"])
	}
	if got["tokenbank_api_key"] != "secret-key" {
		t.Errorf("tokenbank_api_key = %v, want migrated secret", got["tokenbank_api_key"])
	}
	for _, retired := range []string{"vision_model", "role_defaults", "active_orchestrator_profile", "provider", "default_mcp"} {
		if _, ok := got[retired]; ok {
			t.Errorf("retired key %q survived in config.yaml", retired)
		}
	}
	agents, _ := got["agents"].([]any)
	if len(agents) != 2 || agents[0] != "opencode" || agents[1] != "claude-code" {
		t.Errorf("agents = %v", got["agents"])
	}
	info, err := os.Stat(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config.yaml mode = %o, want 600", info.Mode().Perm())
	}

	if again := Run(Options{Home: home, Repo: t.TempDir(), Apply: true}); len(again) != 0 {
		t.Errorf("second run not idempotent: %v", again)
	}
}

func TestCleanLegacyConfigJSONOnlyUnknownKeys(t *testing.T) {
	home := t.TempDir()
	yw := filepath.Join(home, ".ywai")
	jsonPath := filepath.Join(yw, "config.json")
	yamlPath := filepath.Join(yw, "config.yaml")
	mustWrite(t, jsonPath, `{"provider":"opencode"}`)
	Run(Options{Home: home, Repo: t.TempDir(), Apply: true})
	if exists(jsonPath) {
		t.Error("unknown-only config.json should still be removed")
	}
	if exists(yamlPath) {
		t.Error("no config.yaml should be created when no known keys migrate")
	}
}

// TestCleanRemovesGeneratedAgentsInEveryHost pins ownership: in Claude Code,
// cursor, pi and omp an agent file goes only when its prompt body matches a
// template ywai shipped, or when a ywai group sidecar in that directory lists
// it. A name and a ywai-looking frontmatter are not proof: a hand-written
// architect.md with name/description/tools stays.
func TestCleanRemovesGeneratedAgentsInEveryHost(t *testing.T) {
	home := t.TempDir()
	claude := filepath.Join(home, ".claude", "agents")
	cursor := filepath.Join(home, ".cursor", "agents")
	pi := filepath.Join(home, ".pi", "agent", "agents")
	omp := filepath.Join(home, ".omp", "agent", "agents")
	devBody := retiredTemplate(t, "dev")

	mustWrite(t, filepath.Join(omp, ".ywai-groups.json"), `{"architect":"core","reviewer":"core"}`)

	gone := map[string]string{
		// Template body under ywai's generated frontmatter.
		filepath.Join(claude, "core", "dev.md"): "---\nname: core/dev\ndescription: >\n  Dev.\ntools: Read, Edit\nmodel: opencode-admin/x\n---\n\n" + devBody + "\n",
		filepath.Join(cursor, "dev.md"):         withFrontmatter(devBody),
		filepath.Join(pi, "core", "dev.md"):     withFrontmatter(devBody),
		// Listed in the omp sidecar: ywai installed it.
		filepath.Join(omp, "architect.md"): "---\nname: architect\ndescription: >\n  Architecture.\ntools: read, glob\n---\n\n# Architect\n",
	}
	keep := map[string]string{
		// Hand-written agents that share a ywai name and frontmatter shape.
		filepath.Join(claude, "architect.md"):      "---\nname: architect\ndescription: My architect.\ntools: Read, Glob, Grep\n---\n\nmine\n",
		filepath.Join(claude, "core", "memory.md"): "---\nname: core/memory\ndescription: >\n  Memory.\ntools: Read, Glob\nmodel: opencode-admin/x\n---\n\n# Memory\n",
		filepath.Join(claude, "goal-backend.md"):   "---\nname: goal-backend\ndescription: Backend.\ntools: bash,trail_*,read\n---\n\n# Dev Agent\n",
		filepath.Join(pi, "core", "architect.md"):  "---\nname: core/architect\ndescription: >\n  Arch.\ntools: read, glob\n---\n\n# Architect Agent\n",
		filepath.Join(omp, "reviewer.md"):          withFrontmatter("# Reviewer Agent"),
		filepath.Join(claude, "dev.md"):            "---\nname: dev\ndescription: Mine.\ntools: Read\n---\n\nmine\n",
		// pi keeps packages and skills under ~/.pi/agent: never walked.
		filepath.Join(home, ".pi", "agent", "node_modules", "pkg", "dev.md"): withFrontmatter(devBody),
		filepath.Join(home, ".pi", "agent", "skills", "x", "dev.md"):         withFrontmatter(devBody),
	}
	for p, body := range gone {
		mustWrite(t, p, body)
	}
	for p, body := range keep {
		mustWrite(t, p, body)
	}

	Run(Options{Home: home, Apply: true})

	for p := range gone {
		if exists(p) {
			t.Errorf("ywai agent should have been removed: %s", p)
		}
	}
	for p, body := range keep {
		if !exists(p) {
			t.Errorf("file that is not provably ywai's was removed: %s", p)
		} else if mustRead(t, p) != body {
			t.Errorf("file that is not ywai's was modified: %s", p)
		}
	}
	if exists(filepath.Join(omp, ".ywai-groups.json")) {
		t.Error("sidecar should be removed after it was used")
	}
}

// TestCleanRemovesOrphanedWorkflowCommands pins the command half: the
// workflow JSONs under ~/.ywai are the index for exports, but once they are
// gone the slash commands other hosts still hold must still be recognizable.
// A ywai export names its orchestrator agent in the frontmatter.
func TestCleanRemovesOrphanedWorkflowCommands(t *testing.T) {
	home := t.TempDir()
	piCmd := filepath.Join(home, ".pi", "agent", "commands")
	ompCmd := filepath.Join(home, ".omp", "agent", "commands")
	claudeCmd := filepath.Join(home, ".claude", "commands")

	gone := map[string]string{
		filepath.Join(piCmd, "goal.md"):     "---\ndescription: Technical lead orchestrating the feature delivery cycle.\nagent: goal-orchestrator\n---\n\nExecute the **goal** workflow.\n\nArguments: `$ARGUMENTS`\n",
		filepath.Join(ompCmd, "goal.md"):    "---\ndescription: Technical lead orchestrating the feature delivery cycle.\nagent: goal-orchestrator\n---\n\nExecute the **goal** workflow.\n",
		filepath.Join(claudeCmd, "ship.md"): "---\ndescription: Lead.\nagent: ship-orchestrator\n---\n\nExecute the **ship** workflow.\n",
	}
	keep := map[string]string{
		filepath.Join(piCmd, "workflow-retro.md"): "---\ndescription: Weekly dev-AI workflow retro\n---\n\nThe user ran `/workflow-retro`.\n",
		// Same file name as a ywai export, but not one: no ywai orchestrator.
		filepath.Join(piCmd, "patrol.md"): "---\ndescription: My own patrol command.\n---\n\nmine\n",
	}
	for p, body := range gone {
		mustWrite(t, p, body)
	}
	for p, body := range keep {
		mustWrite(t, p, body)
	}

	Run(Options{Home: home, Repo: t.TempDir(), Apply: true})

	for p := range gone {
		if exists(p) {
			t.Errorf("ywai workflow command should have been removed: %s", p)
		}
	}
	for p, body := range keep {
		if !exists(p) {
			t.Errorf("command that is not ywai's was removed: %s", p)
		} else if mustRead(t, p) != body {
			t.Errorf("command that is not ywai's was modified: %s", p)
		}
	}
}

func TestCleanDefaultAgentInJSONC(t *testing.T) {
	home := t.TempDir()
	oc := filepath.Join(home, ".config", "opencode")
	mustWrite(t, filepath.Join(oc, "opencode.jsonc"), "{\n  // mine\n  \"default_agent\": \"orchestrator\",\n  \"model\": \"keep\"\n}\n")
	Run(Options{Home: home, Apply: true})
	got := mustRead(t, filepath.Join(oc, "opencode.jsonc"))
	if strings.Contains(got, "default_agent") || !strings.Contains(got, "keep") {
		t.Errorf("opencode.jsonc default_agent not cleaned:\n%s", got)
	}
}

func TestCleanAgentsMdTemplatePlusTrailBlockRemoved(t *testing.T) {
	home := t.TempDir()
	template := strings.TrimSpace(mustRead(t, "agents_md_template.md"))
	path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	mustWrite(t, path, template+"\n\n<!-- BEGIN ywai:trail-learnings -->\nrule\n<!-- END ywai:trail-learnings -->\n")
	Run(Options{Home: home, Apply: true})
	if exists(path) {
		t.Error("template plus ywai blocks only should be removed")
	}
}

func TestCleanKeepsConfigJSONWhenYAMLWriteFails(t *testing.T) {
	home := t.TempDir()
	yw := filepath.Join(home, ".ywai")
	jsonPath := filepath.Join(yw, "config.json")
	mustWrite(t, jsonPath, `{"tokenbank_api_key":"secret"}`)
	// A directory where config.yaml should go makes the write fail.
	if err := os.MkdirAll(filepath.Join(yw, "config.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	Run(Options{Home: home, Apply: true})
	if !exists(jsonPath) {
		t.Error("config.json deleted although config.yaml was never written")
	}
}

func TestRunRefusesEmptyOrRelativeHome(t *testing.T) {
	dir := t.TempDir()
	body := retiredTemplate(t, "ask")
	t.Chdir(dir)
	ask := filepath.Join(dir, ".config", "opencode", "agents", "ask.md")
	mustWrite(t, ask, withFrontmatter(body))
	for _, home := range []string{"", "."} {
		if got := Run(Options{Home: home, Apply: true}); len(got) != 0 {
			t.Errorf("Run(Home=%q) acted: %v", home, got)
		}
	}
	if !exists(ask) {
		t.Error("cwd file removed")
	}
}

func TestCleanRemovesWristHook(t *testing.T) {
	home := t.TempDir()
	script := filepath.Join(home, ".ywai", "claude-wrist-hook.py")
	mustWrite(t, script, "print()")
	settings := filepath.Join(home, ".claude", "settings.json")
	mustWrite(t, settings, `{"model":"keep","hooks":{"Stop":[{"hooks":[{"type":"command","command":"python3 `+script+`"}]},{"hooks":[{"type":"command","command":"mine"}]}],"PreToolUse":[{"hooks":[{"type":"command","command":"python3 ~/.ywai/claude-wrist-hook.py pre"}]}]}}`)
	Run(Options{Home: home, Apply: true})
	if exists(script) {
		t.Error("wrist hook script should be removed")
	}
	got := mustRead(t, settings)
	if strings.Contains(got, "claude-wrist-hook") || !strings.Contains(got, "mine") || !strings.Contains(got, "keep") {
		t.Errorf("unexpected settings.json:\n%s", got)
	}
}

// Host links to a retired ywai copy (Claude reads ~/.agents/skills through
// them) go with the copy; a link to a user's own skill stays.
func TestCleanRetiredSkillsRemovesHostLinks(t *testing.T) {
	home := t.TempDir()
	agents := filepath.Join(home, ".agents", "skills")
	mustWrite(t, filepath.Join(agents, "council", "SKILL.md"), "x")
	mustWrite(t, filepath.Join(agents, "council", ".ywai-extra"), "managed-by: ywai")
	mustWrite(t, filepath.Join(home, "mine", "teach", "SKILL.md"), "x")
	claude := filepath.Join(home, ".claude", "skills")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"council": filepath.Join(agents, "council"),
		"teach":   filepath.Join(home, "mine", "teach"),
		"diks":    filepath.Join(agents, "gone"),
	} {
		if err := os.Symlink(target, filepath.Join(claude, name)); err != nil {
			t.Fatal(err)
		}
	}
	Run(Options{Home: home, Apply: true})
	for name, want := range map[string]bool{"council": false, "teach": true, "diks": false} {
		_, err := os.Lstat(filepath.Join(claude, name))
		if got := err == nil; got != want {
			t.Errorf("link %s present = %v, want %v", name, got, want)
		}
	}
}

func TestRetiredProfilesWithoutTypedContracts(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "agents", "core")
	for _, role := range []string{"orchestrator", "planning"} {
		body, _, ok := strings.Cut(retiredTemplate(t, role), "\n## Typed Contracts")
		if !ok {
			t.Fatal("missing contracts")
		}
		path := filepath.Join(dir, role+".md")
		mustWrite(t, path, withFrontmatter(body))
		mustWrite(t, path+".bak", body)
		mustWrite(t, filepath.Join(home, ".config", "opencode", "agents", role+".md"), body+"custom")
	}
	opts := Options{Home: home, Repo: t.TempDir()}
	Run(opts)
	opts.Apply = true
	Run(opts)
	for _, role := range []string{"orchestrator", "planning"} {
		path := filepath.Join(dir, role+".md")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s not removed", role)
		}
		mustRead(t, path+".bak")
		mustRead(t, filepath.Join(home, ".config", "opencode", "agents", role+".md"))
	}
}
