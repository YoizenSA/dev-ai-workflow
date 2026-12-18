package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrontmatterDescription(t *testing.T) {
	tests := []struct {
		name   string
		prompt string
		want   string
	}{
		{
			name:   "inline value",
			prompt: "---\nname: dev\ndescription: A developer agent\nrole: developer\n---\n\n# Dev",
			want:   "A developer agent",
		},
		{
			name:   "folded block scalar",
			prompt: "---\nname: ask\ndescription: >\n  Research and Q&A agent.\n  Trigger: questions.\nrole: ask\n---\n\n# Ask",
			want:   "Research and Q&A agent. Trigger: questions.",
		},
		{
			name:   "literal block scalar",
			prompt: "---\nname: qa\ndescription: |\n  Line one.\n  Line two.\ntools: [Read]\n---\n\nbody",
			want:   "Line one. Line two.",
		},
		{
			name:   "no frontmatter",
			prompt: "# Just a heading\n\nbody",
			want:   "",
		},
		{
			name:   "no description key",
			prompt: "---\nname: x\nrole: y\n---\n\nbody",
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := frontmatterDescription(tt.prompt); got != tt.want {
				t.Errorf("frontmatterDescription() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractDescriptionPrefersFrontmatter(t *testing.T) {
	prompt := "---\nname: ask\ndescription: >\n  The real description.\nrole: ask\n---\n\n# Ask Agent\n\nYou are a specialist body line."
	if got := extractDescription(prompt); got != "The real description." {
		t.Errorf("extractDescription() = %q, want frontmatter description", got)
	}
}

func TestExtractDescriptionFallsBackToBody(t *testing.T) {
	prompt := "---\nname: x\nrole: y\n---\n\n# Heading\n\nThe first body line."
	if got := extractDescription(prompt); got != "The first body line." {
		t.Errorf("extractDescription() = %q, want first body line", got)
	}
}

func TestParsePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "permissions.json")
	content := `{"read": "allow", "glob": "allow", "grep": "allow", "ast_grep": "allow", "edit": "deny", "write": "deny", "bash": "deny"}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	perms, err := parsePermissions(path)
	if err != nil {
		t.Fatalf("parsePermissions() error = %v", err)
	}

	wantAllow := []string{"read", "glob", "grep", "ast_grep"}
	for _, k := range wantAllow {
		if perms[k] != "allow" {
			t.Errorf("expected permission %q = allow, got %q", k, perms[k])
		}
	}
	wantDeny := []string{"edit", "write", "bash"}
	for _, k := range wantDeny {
		if perms[k] != "deny" {
			t.Errorf("expected permission %q = deny, got %q", k, perms[k])
		}
	}
}

func TestClaudeToolsString(t *testing.T) {
	perms := map[string]string{"read": "allow", "edit": "allow", "write": "allow", "bash": "allow", "glob": "allow", "grep": "allow"}
	got := claudeToolsString(perms)
	want := "Read, Edit, Write, Bash, Glob, Grep"
	if got != want {
		t.Errorf("claudeToolsString() = %q, want %q", got, want)
	}

	// Read-only set stays ordered and excludes denied tools.
	ro := map[string]string{"read": "allow", "glob": "allow", "grep": "allow", "edit": "deny"}
	if got := claudeToolsString(ro); got != "Read, Glob, Grep" {
		t.Errorf("claudeToolsString(read-only) = %q, want %q", got, "Read, Glob, Grep")
	}

	// Empty falls back to a safe default.
	if got := claudeToolsString(map[string]string{}); got != "Read, Glob, Grep" {
		t.Errorf("claudeToolsString(empty) = %q, want default", got)
	}
}

func TestExtractSections(t *testing.T) {
	tests := []struct {
		name   string
		prompt string
		want   []string
	}{
		{"handoff only", "---\nsections: [handoff]\n---\n\nbody", []string{"handoff"}},
		{"multiple", "---\nsections: [handoff, context-gathering]\n---\n\nbody", []string{"handoff", "context-gathering"}},
		{"no sections", "---\nname: dev\n---\n\nbody", nil},
		{"no frontmatter", "# Agent\n\nbody", nil},
		{"empty array", "---\nsections: []\n---\n\nbody", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractSections(tt.prompt)
			if len(got) != len(tt.want) {
				t.Errorf("extractSections() = %v, want %v", got, tt.want)
				return
			}
			for i, v := range got {
				if v != tt.want[i] {
					t.Errorf("extractSections()[%d] = %q, want %q", i, v, tt.want[i])
				}
			}
		})
	}
}

func TestAppendSections(t *testing.T) {
	// Create a temp dir with sections.
	dir := t.TempDir()
	sectionsDir := filepath.Join(dir, "sections")
	if err := os.MkdirAll(sectionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sectionsDir, "handoff.md"), []byte("## Handoff\n\nReport back."), 0o644); err != nil {
		t.Fatal(err)
	}

	base := "# Agent\n\nbody"

	// No sections -> no-op.
	if got, err := AppendSections(base, nil, dir); err != nil || got != base {
		t.Errorf("AppendSections(nil) should be a no-op, got %q, %v", got, err)
	}

	// Existing section -> appended.
	got, err := AppendSections(base, []string{"handoff"}, dir)
	if err != nil {
		t.Fatalf("AppendSections(handoff) error = %v", err)
	}
	if !strings.Contains(got, "## Handoff") {
		t.Error("expected handoff section appended")
	}
	if !strings.Contains(got, "Report back.") {
		t.Error("expected handoff content")
	}

	// Already present -> not appended twice. A workflow node linked to an agent
	// gets the agent's sections in its prompt and lists them again.
	again, err := AppendSections(got, []string{"handoff"}, dir)
	if err != nil {
		t.Fatalf("AppendSections(again) error = %v", err)
	}
	if n := strings.Count(again, "## Handoff"); n != 1 {
		t.Errorf("handoff heading appears %d times, want 1:\n%s", n, again)
	}

	// Missing section -> error naming it, so a typo cannot ship a prompt
	// without its contract.
	if _, err := AppendSections(base, []string{"nonexistent"}, dir); err == nil || !strings.Contains(err.Error(), "nonexistent") {
		t.Errorf("AppendSections(missing) error = %v, want one naming the section", err)
	}
}

func TestLoadProfiles(t *testing.T) {
	src := t.TempDir()
	devDir := filepath.Join(src, "dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}

	agentMD := "---\nname: dev\ndescription: >\n  Developer agent.\n  Trigger: code.\nrole: developer\n---\n\n# Dev Agent\n\nBody."
	if err := os.WriteFile(filepath.Join(devDir, "AGENT.md"), []byte(agentMD), 0o644); err != nil {
		t.Fatal(err)
	}
	permsJSON := `{"read": "allow", "edit": "allow", "write": "allow", "bash": "allow"}`
	if err := os.WriteFile(filepath.Join(devDir, "permissions.json"), []byte(permsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "skills.txt"), []byte("typescript\n# comment\nreact-19\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles, err := LoadProfiles(src)
	if err != nil {
		t.Fatalf("LoadProfiles() error = %v", err)
	}

	dev, ok := profiles["dev"]
	if !ok {
		t.Fatal("expected dev profile")
	}
	if dev.Description != "Developer agent. Trigger: code." {
		t.Errorf("description = %q", dev.Description)
	}
	if dev.Permission["read"] != "allow" || dev.Permission["edit"] != "allow" {
		t.Error("expected read/edit permissions allowed")
	}
	if len(dev.Skills) != 2 || dev.Skills[0] != "typescript" || dev.Skills[1] != "react-19" {
		t.Errorf("skills = %v, want [typescript react-19] (comment skipped)", dev.Skills)
	}
	// skills.txt feeds the skill permissions; the per-agent triggers table in
	// AGENT.md is the only prompt-side skill list.
	if strings.Contains(dev.Prompt, "Preferred ywai Skills") {
		t.Error("skills.txt must not render a generated skills list into the prompt")
	}
}

func TestStripFrontmatter(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "basic frontmatter",
			content: "---\nname: dev\n---\n\n# Hello",
			want:    "# Hello",
		},
		{
			name:    "no frontmatter",
			content: "# Hello\n\nbody",
			want:    "# Hello\n\nbody",
		},
		{
			name:    "frontmatter with separator in body",
			content: "---\nname: dev\n---\n\n# Hello\n\n---\n\nMore body",
			want:    "# Hello\n\n---\n\nMore body",
		},
		{
			name:    "unclosed frontmatter",
			content: "---\nname: dev\n# Hello",
			want:    "---\nname: dev\n# Hello",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripFrontmatter(tt.content)
			if got != tt.want {
				t.Errorf("stripFrontmatter() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadProfilesStripsFrontmatter(t *testing.T) {
	src := t.TempDir()
	devDir := filepath.Join(src, "dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}

	agentMD := "---\nname: dev\ndescription: >\n  Developer agent.\n  Trigger: code.\nrole: developer\nmode: all\ntools: [Read, Edit]\n---\n\n# Dev Agent\n\nBody."
	if err := os.WriteFile(filepath.Join(devDir, "AGENT.md"), []byte(agentMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "permissions.json"), []byte(`{"read": "allow", "edit": "allow"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles, err := LoadProfiles(src)
	if err != nil {
		t.Fatalf("LoadProfiles() error = %v", err)
	}

	dev, ok := profiles["dev"]
	if !ok {
		t.Fatal("expected dev profile")
	}
	if strings.Contains(dev.Prompt, "---") {
		t.Errorf("Prompt should not contain frontmatter delimiters, got:\n%s", dev.Prompt)
	}
	if strings.HasPrefix(dev.Prompt, "name:") {
		t.Errorf("Prompt should not start with frontmatter keys, got:\n%s", dev.Prompt)
	}
	if !strings.HasPrefix(dev.Prompt, "# Dev Agent") {
		t.Errorf("Prompt should start with body heading, got:\n%s", dev.Prompt)
	}
}

func TestBuildOpenCodeMarkdown(t *testing.T) {
	profile := AgentProfile{
		Name:        "dev",
		Description: "Developer agent",
		Prompt:      "# Dev Agent\n\nYou are a developer.",
		Permission:  map[string]string{"read": "allow", "edit": "allow", "write": "allow", "bash": "allow"},
		Mode:        "subagent",
	}

	markdown := BuildOpenCodeMarkdown("dev", profile)

	if !strings.Contains(markdown, "---") {
		t.Error("markdown should start with frontmatter delimiter")
	}
	if !strings.Contains(markdown, "description: Developer agent") {
		t.Error("markdown should contain description")
	}
	if !strings.Contains(markdown, "mode: subagent") {
		t.Error("markdown should contain mode")
	}
	if strings.Contains(markdown, "temperature:") {
		t.Error("markdown should not set temperature; leave model default")
	}
	if !strings.Contains(markdown, "\npermissions:\n") {
		t.Error("markdown should contain a permissions rule list")
	}
	if !strings.Contains(markdown, "- action: read") || !strings.Contains(markdown, "effect: allow") {
		t.Error("markdown should contain read permission rules")
	}
	if !strings.Contains(markdown, "# Dev Agent") {
		t.Error("markdown should contain prompt body")
	}
}

// opencode gates skills with the `skill` action. Per-skill resources are not
// emitted because the skills.txt allowlist drives which skills get installed;
// this asserts the global gate survives.
func TestBuildOpenCodeMarkdown_SkillGateIsGlobal(t *testing.T) {
	profile := AgentProfile{
		Name:        "planning",
		Description: "Planner",
		Prompt:      "# Planner",
		Mode:        "primary",
		Permission:  map[string]string{"read": "allow", "skill": "allow"},
		Skills:      []string{"grilling", "tdd"},
	}

	md := BuildOpenCodeMarkdown("planning", profile)

	if !strings.Contains(md, "- action: skill") || !strings.Contains(md, "effect: allow") {
		t.Fatalf("skill gate lost, got:\n%s", md)
	}
	if strings.Contains(md, "grilling") {
		t.Fatalf("there is no per-skill resource; it must not be emitted, got:\n%s", md)
	}
}

func TestBuildOpenCodeMarkdown_LeavesUnlistedMCPsEnabled(t *testing.T) {
	profile := AgentProfile{
		Description: "Restricted agent",
		Prompt:      "# Restricted",
		Mode:        "subagent",
		Permission: map[string]string{
			"read": "allow",
			"edit": "deny",
		},
	}

	md := BuildOpenCodeMarkdown("restricted", profile)

	if strings.Contains(md, `"*": deny`) {
		t.Fatalf("unlisted MCP tools must remain enabled by default, got:\n%s", md)
	}
	if !strings.Contains(md, "- action: edit") {
		t.Fatalf("explicit native-tool restrictions must be preserved, got:\n%s", md)
	}
	if !strings.Contains(md, "- action: glob") {
		t.Fatalf("unlisted native tools must stay denied, got:\n%s", md)
	}
}

// TestBuildOpenCodeMarkdown_EmptyDescriptionFallsBackToName guards the
// regression where a bare "description:" (empty value) parses as YAML null and
// opencode rejects the whole config with "Expected string | undefined, got null
// description". When the profile has no description, the agent name is used so
// the field is always a non-empty string.
func TestBuildOpenCodeMarkdown_EmptyDescriptionFallsBackToName(t *testing.T) {
	for _, desc := range []string{"", "   ", "\n\t"} {
		profile := AgentProfile{
			Name:        "reviewer",
			Description: desc,
			Prompt:      "body",
			Permission:  map[string]string{"read": "allow"},
			Mode:        "all",
		}
		markdown := BuildOpenCodeMarkdown("reviewer", profile)
		// Must never emit a bare "description:" with nothing after the colon.
		if strings.Contains(markdown, "description:\n") || strings.Contains(markdown, "description: \n") {
			t.Errorf("description rendered as null for input %q:\n%s", desc, markdown)
		}
		if !strings.Contains(markdown, "description: reviewer") {
			t.Errorf("expected fallback to agent name, got:\n%s", markdown)
		}
	}
}

func TestBuildOpenCodeMarkdown_ExpandsBucketsToWildcards(t *testing.T) {
	profile := AgentProfile{
		Description: "Orchestrator",
		Prompt:      "# Orchestrator\n\nCoordinate.",
		Mode:        "all",
		Permission: map[string]string{
			"edit":     "deny",
			"intercom": "deny",
			"memory":   "allow",
			"mcp":      "allow",
		},
	}

	md := BuildOpenCodeMarkdown("orchestrator", profile)

	if strings.Contains(md, `"*": deny`) {
		t.Error(`must not emit "*: deny" because it hides externally configured MCPs`)
	}
	// Explicit native-tool restrictions remain effective without the catch-all.
	if !strings.Contains(md, "- action: edit\n    resource: \"*\"\n    effect: deny") {
		t.Error("explicit native deny should be rendered")
	}
	// Bare ywai buckets must NOT leak into opencode output (they are no-ops there).
	for _, bare := range []string{"- action: memory", "- action: mcp"} {
		if strings.Contains(md, bare) {
			t.Errorf("bare bucket %q should have been expanded, not emitted verbatim", strings.TrimSpace(bare))
		}
	}
	// Allow bucket expansions should be present.
	allowExpansions := map[string]string{
		`"engram_*"`:   "memory",
		`"trail_*"`:    "mcp",
		`"context7_*"`: "mcp",
	}
	for pattern, bucket := range allowExpansions {
		if !strings.Contains(md, "- action: "+pattern) {
			t.Errorf("bucket %q should expand to %q, missing in:\n%s", bucket, pattern, md)
		}
	}
	// Deny bucket expansions must remain explicit when there is no catch-all.
	if !strings.Contains(md, `- action: "intercom_*"`) {
		t.Error("denied bucket should expand explicitly")
	}
}

// ADO is driven by the `ado` CLI (see skills/ado), not an MCP server, so there
// are no ado_* tools left to grant. Keeping the bucket would write permissions
// for tools that do not exist while the CLI actually needs bash.
func TestAdoIsNotAPermissionBucket(t *testing.T) {
	out := ExpandPermissionBuckets(map[string]string{"ado": "allow"})
	if _, ok := out["ado_*"]; ok {
		t.Error("ado must no longer expand to ado_* — it is a CLI, not an MCP server")
	}
}

// MCP tools must be reachable by every kind of agent, and the grant has to
// follow the servers actually configured on the machine — otherwise adding an
// MCP server means editing Go before any agent can use it.
func TestMCPBucketCoversConfiguredServers(t *testing.T) {
	patterns := mcpBucketPatterns()
	for _, want := range []string{"trail_*", "context7_*"} {
		found := false
		for _, p := range patterns {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Errorf("mcp bucket lost the shipped pattern %q (got %v)", want, patterns)
		}
	}
	// Retired servers must never be re-granted through the bucket, even when
	// they still sit in the config during an upgrade.
	for _, p := range patterns {
		if p == "codegraph_*" {
			t.Errorf("blanket mcp bucket must not claim %q — codegraph is retired", p)
		}
	}
	// Servers with a dedicated bucket must not be swept in by the blanket one:
	// an agent denied "memory" would otherwise regain engram through "mcp".
	for _, p := range patterns {
		if p == "engram_*" || p == "intercom_*" {
			t.Errorf("blanket mcp bucket must not claim %q — it has its own bucket", p)
		}
	}
}

// A narrow per-tool rule must survive the broader bucket that overlaps it.
func TestExpandPermissionBuckets_ExplicitToolBeatsBucket(t *testing.T) {
	out := ExpandPermissionBuckets(map[string]string{
		"memory":          "allow",
		"engram_mem_save": "deny",
	})
	if out["engram_*"] != "allow" {
		t.Errorf("bucket should still expand, got %q", out["engram_*"])
	}
	if out["engram_mem_save"] != "deny" {
		t.Errorf("explicit deny must survive the bucket, got %q", out["engram_mem_save"])
	}
}

// TestExpandPermissionBuckets_Delegate verifies the "delegate" bucket expands to
// the background-agents supervision glob ("subagent_*"). Without it, an agent
// whitelisted for "delegate" could launch a background subagent but never
// read, steer, or stop it.
func TestExpandPermissionBuckets_Delegate(t *testing.T) {
	out := ExpandPermissionBuckets(map[string]string{"delegate": "allow"})

	if out["delegate"] != "allow" {
		t.Errorf("delegate = %v, want allow", out["delegate"])
	}
	if out["subagent_*"] != "allow" {
		t.Errorf("subagent_* = %v, want allow", out["subagent_*"])
	}
}

// TestBuildOpenCodeMarkdown_DelegateBucket checks the rendered frontmatter: an
// agent allowed "delegate" gets both keys; an agent denied "delegate" gets an
// explicit deny while unrelated MCP tools remain enabled by OpenCode's default.
func TestBuildOpenCodeMarkdown_DelegateBucket(t *testing.T) {
	allow := BuildOpenCodeMarkdown("orchestrator", AgentProfile{
		Description: "Orchestrator",
		Prompt:      "# Orchestrator",
		Mode:        "all",
		Permission:  map[string]string{"read": "allow", "write": "deny", "delegate": "allow"},
	})
	if strings.Contains(allow, `"*": deny`) {
		t.Fatalf("must not use a catch-all deny, got:\n%s", allow)
	}
	if !strings.Contains(allow, "- action: delegate") {
		t.Errorf("allowed delegate should emit a delegate rule, got:\n%s", allow)
	}
	if !strings.Contains(allow, `- action: "subagent_*"`) {
		t.Errorf("allowed delegate should expand to a subagent_* rule, got:\n%s", allow)
	}

	deny := BuildOpenCodeMarkdown("reviewer", AgentProfile{
		Description: "Reviewer",
		Prompt:      "# Reviewer",
		Mode:        "subagent",
		Permission:  map[string]string{"read": "allow", "delegate": "deny"},
	})
	if !strings.Contains(deny, "- action: delegate\n    resource: \"*\"\n    effect: deny") {
		t.Errorf("denied delegate should be rendered explicitly, got:\n%s", deny)
	}
}

func TestInstallOpenCodeMarkdown(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, "agents")

	profiles := map[string]AgentProfile{
		"dev": {
			Name:        "dev",
			Description: "Developer agent",
			Prompt:      "# Dev\n\nBody.",
			Permission:  map[string]string{"read": "allow", "edit": "allow"},
			Mode:        "subagent",
		},
	}

	if err := InstallOpenCodeMarkdown(agentsDir, profiles, false); err != nil {
		t.Fatalf("InstallOpenCodeMarkdown() error = %v", err)
	}

	// Check file was created
	devPath := filepath.Join(agentsDir, "dev.md")
	data, err := os.ReadFile(devPath)
	if err != nil {
		t.Fatalf("failed to read dev.md: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "description: Developer agent") {
		t.Error("markdown should contain description")
	}
	if !strings.Contains(content, "# Dev") {
		t.Error("markdown should contain prompt")
	}
}

func TestInstallOpenCodeMarkdownSkipsExisting(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, "agents")

	// Pre-existing file
	existingPath := filepath.Join(agentsDir, "dev.md")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existingPath, []byte("# Existing\n\nKeep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles := map[string]AgentProfile{
		"dev": {
			Name:        "dev",
			Description: "New description",
			Prompt:      "# New\n\nShould not overwrite",
			Permission:  map[string]string{"read": "allow"},
			Mode:        "subagent",
		},
	}

	if err := InstallOpenCodeMarkdown(agentsDir, profiles, false); err != nil {
		t.Fatalf("InstallOpenCodeMarkdown() error = %v", err)
	}

	// Check file was NOT overwritten
	data, err := os.ReadFile(existingPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "Keep me") {
		t.Error("existing file should not be overwritten")
	}
	if strings.Contains(content, "New description") {
		t.Error("existing file should not contain new content")
	}
}

func TestInstallOpenCodeMarkdownOverwriteExisting(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, "agents")

	// Create an existing dev.md
	existingPath := filepath.Join(agentsDir, "dev.md")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existingPath, []byte("---\ndescription: Keep me\n---\n\n# Keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles := map[string]AgentProfile{
		"dev": {
			Name:        "dev",
			Description: "New description",
			Prompt:      "# New\n\nShould overwrite",
			Permission:  map[string]string{"read": "allow"},
			Mode:        "subagent",
		},
	}

	if err := InstallOpenCodeMarkdown(agentsDir, profiles, true); err != nil {
		t.Fatalf("InstallOpenCodeMarkdown() error = %v", err)
	}

	data, err := os.ReadFile(existingPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if strings.Contains(content, "Keep me") {
		t.Error("existing file should be overwritten")
	}
	if !strings.Contains(content, "New description") {
		t.Error("overwritten file should contain new content")
	}
	if !strings.Contains(content, "Should overwrite") {
		t.Error("overwritten file should contain new prompt")
	}
}

func TestInstallOpenCodeMarkdownFlattensGroupedNames(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, "agents")

	// A grouped profile name must be written FLAT at the root using its base
	// name, because opencode derives the agent id from the file path.
	profiles := map[string]AgentProfile{
		"core/orchestrator": {Name: "core/orchestrator", Description: "Orch", Prompt: "# Orch", Mode: "primary"},
	}
	if err := InstallOpenCodeMarkdown(agentsDir, profiles, true); err != nil {
		t.Fatalf("InstallOpenCodeMarkdown() error = %v", err)
	}

	flat := filepath.Join(agentsDir, "orchestrator.md")
	if _, err := os.Stat(flat); err != nil {
		t.Errorf("grouped profile should be installed flat at %s: %v", flat, err)
	}
	nested := filepath.Join(agentsDir, "core", "orchestrator.md")
	if _, err := os.Stat(nested); !os.IsNotExist(err) {
		t.Errorf("grouped profile must NOT be nested at %s", nested)
	}
	// Group membership must stay out of the frontmatter: an unknown key there
	// makes opencode v2 decode the file as legacy v1 and drop the v2
	// permission rules.
	data, _ := os.ReadFile(flat)
	if strings.Contains(string(data), "group:") {
		t.Error("frontmatter must not carry group; opencode v2 rejects unknown agent keys")
	}
}

func TestInstallOpenCodeMarkdownMigratesGroupedToFlat(t *testing.T) {
	dir := t.TempDir()
	agentsDir := filepath.Join(dir, "agents")

	// Simulate a previous grouped install: nested file under core/.
	if err := os.MkdirAll(filepath.Join(agentsDir, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "core", "architect.md"), []byte("stale grouped"), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles := map[string]AgentProfile{
		"core/architect": {Name: "core/architect", Description: "Architect", Prompt: "# Architect", Mode: "subagent"},
	}
	if err := InstallOpenCodeMarkdown(agentsDir, profiles, true); err != nil {
		t.Fatalf("InstallOpenCodeMarkdown() error = %v", err)
	}

	// Flat file created, stale nested file and empty group dir removed.
	if _, err := os.Stat(filepath.Join(agentsDir, "architect.md")); err != nil {
		t.Error("flat architect.md should be installed")
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "core", "architect.md")); !os.IsNotExist(err) {
		t.Error("stale grouped core/architect.md should be migrated away")
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "core")); !os.IsNotExist(err) {
		t.Error("empty core/ group dir should be removed")
	}
}

// InstallClaude used to skip every existing file, so the one profile ywai
// ships stayed at whatever old prompt was on disk while pi/omp were refreshed.
// It now takes the same overwrite flag as the other installers: a first
// install leaves existing files alone, setup/update refresh them.
func TestInstallClaudeHonorsOverwrite(t *testing.T) {
	agentsDir := t.TempDir()
	profiles := map[string]AgentProfile{
		"core/reviewer": {Name: "core/reviewer", Description: "Code review agent.", Prompt: "# Reviewer\n\nnew prompt", Mode: "all", Permission: map[string]string{"read": "allow"}},
	}
	existing := filepath.Join(agentsDir, "core", "reviewer.md")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("---\nname: core/reviewer\n---\n\nold prompt\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := InstallClaude(agentsDir, profiles, false); err != nil {
		t.Fatalf("InstallClaude (first install): %v", err)
	}
	if got := mustReadAgent(existing); !strings.Contains(got, "old prompt") {
		t.Fatalf("first install must leave an existing file alone, got:\n%s", got)
	}

	if err := InstallClaude(agentsDir, profiles, true); err != nil {
		t.Fatalf("InstallClaude (refresh): %v", err)
	}
	got := mustReadAgent(existing)
	if !strings.Contains(got, "new prompt") || strings.Contains(got, "old prompt") {
		t.Fatalf("refresh must replace the file with the current profile, got:\n%s", got)
	}
}

func mustReadAgent(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(data)
}
