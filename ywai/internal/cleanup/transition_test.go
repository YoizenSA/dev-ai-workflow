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
	mustWrite(t, filepath.Join(oc, "commands", "patrol.md"), "run patrol")
	mustWrite(t, filepath.Join(claude, "agents", "patrol-orchestrator.md"), "x")
	mustWrite(t, filepath.Join(claude, "commands", "patrol.md"), "run patrol")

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
		filepath.Join(claude, "agents", "patrol-orchestrator.md"),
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
	} {
		if !exists(p) {
			t.Errorf("%s must be kept", p)
		}
	}
}

// TestCleanRetiredPluginsKeepsActive pins Q7: retired plugin bundles, entries,
// command, skill and key file are removed; trail-build and other active plugins
// stay.
func TestCleanRetiredPluginsKeepsActive(t *testing.T) {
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
	} {
		if exists(p) {
			t.Errorf("%s should have been removed", p)
		}
	}
	for _, p := range []string{
		filepath.Join(plugins, "trail-build.js"),
		filepath.Join(plugins, "vision-bridge.js"),
		filepath.Join(plugins, "orca-status", "index.tsx"),
		filepath.Join(plugins, "user-plugin.js"),
	} {
		if !exists(p) {
			t.Errorf("%s must be kept", p)
		}
	}

	root := readJSON(t, filepath.Join(oc, "opencode.json"))
	got := toStrings(root["plugins"])
	want := []string{
		"/home/u/.config/opencode/plugins/trail-build.js",
		"/home/u/.config/opencode/plugins/vision-bridge.js",
		"/home/u/.config/opencode/plugins/orca-status",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("opencode.json plugins = %v, want %v", got, want)
	}
	if root["model"] != "keep-me" {
		t.Error("unrelated opencode.json key lost")
	}

	cli := readJSON(t, filepath.Join(oc, "cli.json"))
	if got := toStrings(cli["plugins"]); len(got) != 1 || got[0] != "/x/plugins/orca-status" {
		t.Errorf("cli.json plugins = %v, want orca-status only", got)
	}
	tui := readJSON(t, filepath.Join(oc, "tui.json"))
	if got := toStrings(tui["plugin"]); len(got) != 1 || got[0] != "/x/plugins/orca-status" {
		t.Errorf("tui.json plugin = %v, want orca-status only", got)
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
		{"", true, ""},
		// dev was a ywai role agent (Q1 removed it): a dangling default goes,
		// a default backed by a file the user still has stays.
		{"dev", true, ""},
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
	if got["vision_model"] != "keep-me" {
		t.Errorf("vision_model = %v", got["vision_model"])
	}
	for _, retired := range []string{"role_defaults", "active_orchestrator_profile", "provider", "default_mcp"} {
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

// TestCleanRemovesGeneratedAgentsInEveryHost pins the "de todo" rule: in the
// hosts that keep agent files in a generated format (Claude Code, pi, omp),
// an agent is ywai's when its name is one ywai shipped AND its frontmatter is
// the one ywai's installers/exporters write. Files that only share a name
// with a ywai agent, or that were authored by something else (Claude-native
// tools, a claude tier model, extra keys, no frontmatter), are never touched.
func TestCleanRemovesGeneratedAgentsInEveryHost(t *testing.T) {
	home := t.TempDir()
	claude := filepath.Join(home, ".claude", "agents")
	pi := filepath.Join(home, ".pi", "agent", "agents")
	omp := filepath.Join(home, ".omp", "agent", "agents")

	gone := map[string]string{
		// Role profiles as InstallClaude wrote them (older prompt + model
		// line added by the model-profile apply): not a template match.
		filepath.Join(claude, "core", "dev.md"):          "---\nname: core/dev\ndescription: >\n  Implementation-focused developer agent.\ntools: Read, Edit, Write, Bash, Glob, Grep, LSP, ASTGrep, WebSearch, CodeSearch\nmodel: opencode-admin/deepseek-v4.1-flash\n---\n\n# Dev Agent\n\nold prompt\n",
		filepath.Join(claude, "core", "orchestrator.md"): "---\nname: core/orchestrator\ndescription: >\n  Technical lead.\ntools: Read,Edit,Write,Glob,Grep,WebSearch,CodeSearch\nmodel: opencode-admin/deepseek-v4.1-flash\n---\n\n# Orchestrator\n\nold prompt\n",
		// Roles ywai shipped before the retired set.
		filepath.Join(claude, "core", "architect.md"): "---\nname: core/architect\ndescription: >\n  Architecture and design agent.\ntools: Read, Glob, Grep, LSP, ASTGrep, WebSearch, CodeSearch\nmodel: opencode-admin/deepseek-v4.1-flash\n---\n\n# Architect\n",
		filepath.Join(claude, "core", "memory.md"):    "---\nname: core/memory\ndescription: >\n  Memory consolidation specialist.\ntools: Read, Glob, Grep, CodeSearch\nmodel: opencode-admin/x\n---\n\n# Memory\n",
		// An older group layout.
		filepath.Join(claude, "qa-automation", "qa-dev.md"): "---\nname: qa-automation/qa-dev\ndescription: >\n  QA developer agent.\ntools: Read, Edit, Write, Bash, Glob, Grep, LSP, ASTGrep, WebSearch, CodeSearch\nmodel: opencode-admin/x\n---\n\n# QA Developer Agent\n",
		// Workflow exports (opencode-style tool ids in a Claude/pi file).
		filepath.Join(claude, "goal-backend.md"):           "---\nname: goal-backend\ndescription: Backend development of the approved plan.\ntools: bash,trail_*,context7_*,edit,glob,grep,read,skill,write\n---\n\n# Dev Agent\n",
		filepath.Join(claude, "goal-reviewer.md"):          "---\nname: goal-reviewer\ndescription: Reviews the plan.\ntools: read,glob,grep\n---\n\n# Reviewer\n",
		filepath.Join(claude, "qa-exploratory-dev-fix.md"): "---\nname: qa-exploratory-dev-fix\ndescription: Fix.\ntools: bash,read,edit\n---\n\nfix\n",
		// The exporter writes `model: inherit` on an orchestrator node. That
		// value is also valid in Claude Code, so it only counts when the name
		// is a workflow export and the tools are opencode-style ids.
		filepath.Join(claude, "goal-orchestrator.md"): "---\nname: goal-orchestrator\ndescription: Technical lead orchestrating the feature delivery cycle.\ntools: context7_*,glob,graft_*,grep,question,read,skill,task\nmodel: inherit\n---\n\n# Orchestrator\n",
		// pi / omp installers.
		filepath.Join(pi, "core", "architect.md"): "---\nname: core/architect\ndescription: >\n  Architecture and design agent.\ntools: read, glob, grep, webfetch, websearch\nmodel: opencode-admin/deepseek-v4.1-flash\n---\n\n# Architect Agent\n",
		filepath.Join(omp, "qa-dev.md"):           "---\nname: qa-dev\ndescription: >\n  QA developer agent.\ntools: read, edit, write, bash, glob, grep, web_search, task, ask\nmodel: opencode-admin/x\n---\n\n# QA Developer Agent\n",
		filepath.Join(omp, "architect.md"):        "---\nname: architect\ndescription: >\n  Architecture and design agent.\ntools: read, glob, grep, web_search, task, ask\nmodel: opencode-admin/x\n---\n\n# Architect\n",
		filepath.Join(omp, "goal-backend.md"):     "---\nname: goal-backend\ndescription: Backend development of the approved plan.\ntools: bash,codegraph_*,context7_*,edit,glob,grep,read,skill,write\n---\n\n# Dev Agent\n",
	}
	keep := map[string]string{
		// reviewer stays (Q1).
		filepath.Join(claude, "core", "reviewer.md"): "---\nname: core/reviewer\ndescription: >\n  Code review agent.\ntools: Read, Glob, Grep, LSP, ASTGrep, CodeSearch\nmodel: opencode-admin/x\n---\n\n# Reviewer Agent\n",
		filepath.Join(omp, "reviewer.md"):            "---\nname: reviewer\ndescription: >\n  Code review agent.\ntools: read, bash, glob, grep, task, ask\n---\n\n# Reviewer Agent\n",
		// Same name, but not ywai's generated frontmatter.
		filepath.Join(claude, "dev.md"): "---\nname: dev\ndescription: My own dev agent.\ntools: Read, Edit, mcp__plugin_engram_engram__mem_search\nmodel: sonnet\n---\n\nmine\n",
		filepath.Join(omp, "dev.md"):    "---\nname: dev\ndescription: Mine.\ntools: read, edit\ncolor: blue\n---\n\nmine\n",
		filepath.Join(pi, "dev.md"):     "# dev\n\nno frontmatter at all\n",
		// Authored by Claude-native tooling or gentle-ai: names ywai never shipped.
		filepath.Join(claude, "jd-judge-a.md"):  "---\nname: jd-judge-a\ndescription: >\n  Adversarial code reviewer.\nmodel: sonnet\ntools: Read, Glob, Grep, mcp__plugin_engram_engram__mem_search\n---\n\njudge\n",
		filepath.Join(claude, "sdd-apply.md"):   "---\nname: sdd-apply\ndescription: >\n  Implement code changes.\nmodel: sonnet\ntools: Read, Edit, Write, Glob, Grep, Bash\n---\n\nsdd\n",
		filepath.Join(claude, "review-risk.md"): "---\nname: review-risk\ndescription: R1 Risk reviewer.\nmodel: sonnet\ntools: Read, Grep, Glob\n---\n\n# R1\n",
		// `model: inherit` with Claude-style tools is a Claude Code agent that
		// merely shares its name with a ywai role.
		filepath.Join(claude, "planning.md"):     "---\nname: planning\ndescription: >\n  My own planning agent.\nmodel: inherit\ntools: Read, Edit, Bash\n---\n\nmine\n",
		filepath.Join(pi, "gentle-ai-worker.md"): "---\nname: gentle-ai-worker\ndescription: Scoped writer.\ntools: read, grep, find, edit, write\n---\n\nworker\n",
		filepath.Join(pi, "scenario-critic.md"):  "---\nname: scenario-critic\ndescription: >\n  Adversarial reviewer.\ntools: read,glob,grep\n---\n\ncritic\n",
	}
	for p, body := range gone {
		mustWrite(t, p, body)
	}
	for p, body := range keep {
		mustWrite(t, p, body)
	}

	actions := Run(Options{Home: home, Repo: t.TempDir(), Apply: true})

	for p := range gone {
		if exists(p) {
			t.Errorf("ywai-generated agent should have been removed: %s", p)
		}
	}
	for p, body := range keep {
		if !exists(p) {
			t.Errorf("file that is not ywai's was removed: %s", p)
			continue
		}
		if mustRead(t, p) != body {
			t.Errorf("file that is not ywai's was modified: %s", p)
		}
	}
	_ = actions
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
