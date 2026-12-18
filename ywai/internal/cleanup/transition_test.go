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
