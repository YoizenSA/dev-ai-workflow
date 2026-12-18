package cleanup

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Retired role-agent templates and the curated AGENTS.md template ywai used to
// write. They live here so the transition sweep can recognize files it owns
// without depending on the (now removed) agent profile sources.
//
//go:embed retired_agents/*.md agents_md_template.md
var retiredAssets embed.FS

// allowedConfigKeys is the complete key set of ~/.ywai/config.yaml after the
// simplification. Everything else is dropped during the transition migration.
var allowedConfigKeys = []string{
	"tokenbank_url",
	"tokenbank_api_key",
	"agents",
	"mcp",
	"vision_model",
	"claude_code_tokenbank",
}

var (
	retiredTemplateOnce sync.Once
	retiredTemplates    map[string]string
)

// retiredAgentTemplates maps a retired agent basename (e.g. "ask") to its
// normalized prompt body. reviewer is intentionally absent: it remains an
// optional agent.
func retiredAgentTemplates() map[string]string {
	retiredTemplateOnce.Do(func() {
		retiredTemplates = map[string]string{}
		entries, err := fs.ReadDir(retiredAssets, "retired_agents")
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			data, err := retiredAssets.ReadFile("retired_agents/" + e.Name())
			if err != nil {
				continue
			}
			retiredTemplates[strings.TrimSuffix(e.Name(), ".md")] = normalizeAgentBody(string(data))
		}
	})
	return retiredTemplates
}

var orchestrationPolicyRe = regexp.MustCompile(`(?s)\n*<!-- ywai:orchestration-policy -->.*?<!-- /ywai:orchestration-policy -->\n*`)

// normalizeAgentBody returns the prompt body with frontmatter and ywai's
// post-install prompt additions removed.
func normalizeAgentBody(md string) string {
	s := strings.ReplaceAll(md, "\r\n", "\n")
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "---") {
		if i := strings.Index(s[3:], "---"); i >= 0 {
			s = strings.TrimSpace(s[i+6:])
		}
	}
	s = orchestrationPolicyRe.ReplaceAllString(s, "\n")
	return strings.TrimSpace(s)
}

// agentDirs lists the per-host agent directories ywai wrote profiles to.
func agentDirs(home string) []string {
	return []string{
		filepath.Join(home, ".config", "opencode", "agents"),
		filepath.Join(home, ".claude", "agents"),
		filepath.Join(home, ".cursor", "agents"),
		filepath.Join(home, ".pi", "agent"),
		filepath.Join(home, ".omp", "agent", "agents"),
	}
}

func commandDirs(home string) []string {
	return []string{
		filepath.Join(home, ".config", "opencode", "commands"),
		filepath.Join(home, ".claude", "commands"),
		filepath.Join(home, ".pi", "agent", "commands"),
		filepath.Join(home, ".omp", "agent", "commands"),
	}
}

// cleanRetiredRoleAgents removes role agents ywai used to ship (Q7).
//
// In every host a file goes when its basename is a retired agent and its
// normalized prompt body matches the retired template. In the hosts that keep
// agents in a generated format (Claude Code, pi, omp) an older ywai install
// no longer matches the current template, so a file also goes when its name
// is one ywai shipped and its frontmatter is the one ywai's installers write
// (isYwaiGeneratedAgent). OpenCode agent files use the same markdown a user
// writes, so there only the template match applies. reviewer always stays.
func (c *collector) cleanRetiredRoleAgents(home string) {
	templates := retiredAgentTemplates()
	opencodeAgents := filepath.Join(home, ".config", "opencode", "agents")
	for _, dir := range agentDirs(home) {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		generatedProof := filepath.Clean(dir) != filepath.Clean(opencodeAgents)
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			base := strings.TrimSuffix(d.Name(), ".md")
			tpl, ok := templates[base]
			if ok && normalizeAgentBody(string(data)) == tpl {
				c.removePath(path, "retired ywai agent")
				return nil
			}
			if generatedProof && isYwaiGeneratedAgent(string(data), base) {
				c.removePath(path, "ywai-generated agent")
			}
			return nil
		})
	}

	// Legacy sidecars for agent groups and delegations are ywai-owned and have
	// no meaning once the profiles are gone.
	for _, dir := range []string{
		filepath.Join(home, ".config", "opencode", "agents"),
		filepath.Join(home, ".claude", "agents"),
		filepath.Join(home, ".pi", "agent"),
		filepath.Join(home, ".pi", "agent", "agents"),
		filepath.Join(home, ".omp", "agent"),
		filepath.Join(home, ".omp", "agent", "agents"),
	} {
		c.removePath(filepath.Join(dir, ".ywai-groups.json"), "legacy agent group sidecar")
		c.removePath(filepath.Join(dir, "delegations.json"), "legacy delegation sidecar")
	}
}

// --- generated agent files (Claude Code, pi, omp) -----------------------------

// legacyYwaiAgentNames are role agents ywai shipped in earlier releases that
// are not in the retired template set. Taken from the repository history:
// every directory that ever held an AGENT.md.
var legacyYwaiAgentNames = map[string]bool{
	"architect":                   true,
	"designer":                    true,
	"memory":                      true,
	"infra-docs":                  true,
	"infra-docsv2":                true,
	"migration-orchestrator":      true,
	"migration-planner":           true,
	"migration-scope":             true,
	"migration-validator":         true,
	"migration-validator-focused": true,
	"qa-analyst":                  true,
	"qa-ask":                      true,
	"qa-dev":                      true,
	"qa-finder":                   true,
	"qa-orchestrator":             true,
	"qa-reviewer":                 true,
}

// ywaiWorkflowSeeds are the workflows ywai ever bundled. Each exported a
// `<seed>-orchestrator` agent, one `<seed>-<node>` agent per sub-agent node
// and a `/<seed>` command, into every host.
var ywaiWorkflowSeeds = []string{
	"feature-delivery", "goal", "ship", "patrol", "planning",
	"qa-automation", "qa-exploratory", "scenario-verification", "social-refactor",
}

// isYwaiAgentName reports whether an agent file name is one ywai shipped:
// a current retired template, a legacy role, or a workflow export.
func isYwaiAgentName(base string) bool {
	if base == "" || base == "reviewer" {
		// reviewer is the one profile ywai still ships.
		return false
	}
	if _, ok := retiredAgentTemplates()[base]; ok {
		return true
	}
	if legacyYwaiAgentNames[base] {
		return true
	}
	for _, seed := range ywaiWorkflowSeeds {
		if strings.HasPrefix(base, seed+"-") {
			return true
		}
	}
	return false
}

var ywaiToolTokenRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*\*?$`)

// ywaiToolList reports whether a `tools:` scalar holds only the tool ids
// ywai's installers and exporter write: host tool names (Read, web_search)
// and opencode-style ids with an optional `_*` wildcard (trail_*,
// context7_*). Claude-native plugin tools (mcp__plugin_...) carry a double
// underscore ywai never wrote, and a YAML list leaves the scalar empty; both
// are rejected.
func ywaiToolList(value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	for _, tok := range strings.Split(value, ",") {
		tok = strings.TrimSpace(tok)
		if strings.Contains(tok, "__") || !ywaiToolTokenRe.MatchString(tok) {
			return false
		}
	}
	return true
}

// ywaiModelValue reports whether a `model:` value is one ywai wrote.
//
// `provider/model` is the line ywai's model-profile apply added. `inherit` is
// what the workflow exporter writes on an orchestrator node; it is also a
// valid Claude Code value, so it only counts for a workflow export whose
// tools are opencode-style ids. Claude Code's tiers and claude-* ids belong to
// files authored by Claude-native tooling.
func ywaiModelValue(value, base, tools string) bool {
	v := strings.TrimSpace(value)
	if v == "inherit" {
		return isYwaiWorkflowExportName(base) && isOpenCodeToolIDs(tools)
	}
	switch v {
	case "", "sonnet", "opus", "haiku":
		return false
	}
	return strings.Contains(v, "/") && !strings.HasPrefix(strings.ToLower(v), "claude")
}

// isYwaiWorkflowExportName reports whether an agent file name is a
// `<seed>-...` id ywai's workflow exporter produced.
func isYwaiWorkflowExportName(base string) bool {
	for _, seed := range ywaiWorkflowSeeds {
		if strings.HasPrefix(base, seed+"-") {
			return true
		}
	}
	return false
}

var openCodeToolIDRe = regexp.MustCompile(`^[a-z0-9]+(?:_\*)?$`)

// isOpenCodeToolIDs reports whether every tool token is a lowercase
// opencode-style id and at least one carries an underscore or wildcard
// (trail_*, web_search, context7_*). Claude Code names its tools Read, Edit,
// Bash, so a Claude-native file never looks like this.
func isOpenCodeToolIDs(value string) bool {
	tokens := strings.Split(value, ",")
	if len(tokens) == 0 || strings.TrimSpace(value) == "" {
		return false
	}
	marked := false
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if !openCodeToolIDRe.MatchString(tok) {
			return false
		}
		if strings.ContainsAny(tok, "_*") {
			marked = true
		}
	}
	return marked
}

// isYwaiGeneratedAgent reports whether a markdown agent file was written by
// ywai: the name is one ywai shipped, and the frontmatter is exactly the
// shape ywai's installers and workflow exporter produce — name, description,
// optional mode, a plain `tools:` list of ywai tool ids, and an optional
// ywai `model:`. Anything else (an extra key, a Claude-native tool, a Claude
// tier model, a YAML list, no frontmatter) means the file is not provably
// ywai's, so it stays.
func isYwaiGeneratedAgent(content, base string) bool {
	if !isYwaiAgentName(base) {
		return false
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return false
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return false
	}

	// Frontmatter keys may come in any order (tools before model or after),
	// so collect first and validate the model line with the tools known.
	var toolsVal, modelVal string
	sawModel := false
	for _, line := range lines[1:end] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			// Continuation of a block scalar (description: >).
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			return false
		}
		switch strings.TrimSpace(key) {
		case "name":
			v := strings.TrimSpace(val)
			if v != base && !strings.HasSuffix(v, "/"+base) {
				return false
			}
		case "description", "mode":
		case "tools":
			toolsVal = val
		case "model":
			modelVal = val
			sawModel = true
		default:
			return false
		}
	}
	if toolsVal == "" || !ywaiToolList(toolsVal) {
		return false
	}
	if sawModel && !ywaiModelValue(modelVal, base, toolsVal) {
		return false
	}
	// A description is always present in a ywai-generated file.
	for _, line := range lines[1:end] {
		if strings.HasPrefix(strings.TrimSpace(line), "description:") {
			return true
		}
	}
	return false
}

// isYwaiWorkflowCommand reports whether a slash command file is one of ywai's
// workflow exports: the file is named after a seed workflow and its
// frontmatter targets that workflow's orchestrator agent.
func isYwaiWorkflowCommand(content, base string) bool {
	if !slices.Contains(ywaiWorkflowSeeds, base) {
		return false
	}
	want := "agent: " + base + "-orchestrator"
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "---" {
			continue
		}
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// --- workflow exports --------------------------------------------------------

type workflowDoc struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Nodes []workflowNode `json:"nodes"`
}

type workflowNode struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	Data struct {
		Name             string `json:"name"`
		AgentDescription string `json:"description"`
	} `json:"data"`
}

// cleanWorkflows removes the workflow JSONs under ~/.ywai/workflows and the
// slash commands + agents each one exported (Q7). patrol.json is ywai-owned and
// removed with the rest.
//
// The JSONs are the index for what a workflow exported. Once they are gone
// (an earlier sweep already ran, or the user deleted them) the exports other
// hosts still hold are recognized by content instead: a ywai export command
// targets its `<seed>-orchestrator` agent, and a ywai export agent carries
// ywai's generated frontmatter.
func (c *collector) cleanWorkflows(home string) {
	defer c.cleanOrphanedWorkflowCommands(home)

	dir := filepath.Join(home, ".ywai", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	homeDirs := append(agentDirs(home), filepath.Join(home, ".pi", "agent", "agents"))
	cmdDirs := commandDirs(home)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			continue
		}
		var wf workflowDoc
		if jerr := json.Unmarshal(data, &wf); jerr != nil {
			fmt.Printf("  WARNING: %s is not valid workflow JSON, leaving it alone: %v\n", path, jerr)
			continue
		}
		name := strings.TrimSpace(wf.Name)
		if name == "" {
			name = strings.TrimSpace(wf.ID)
		}
		if name != "" {
			ids := []string{name + "-orchestrator"}
			for _, n := range wf.Nodes {
				if n.Type == "subAgent" {
					ids = append(ids, name+"-"+nodeSlug(n))
				}
			}
			for _, id := range ids {
				for _, ad := range homeDirs {
					c.removePath(filepath.Join(ad, id+".md"), "workflow-exported agent")
				}
			}
			for _, cd := range cmdDirs {
				c.removePath(filepath.Join(cd, name+".md"), "workflow command")
			}
		}
		c.removePath(path, "retired workflow source")
	}
}

// cleanOrphanedWorkflowCommands removes `/<seed>` command files ywai's
// workflow exporter wrote into any host, recognized by content so it still
// works after the workflow JSONs are gone.
func (c *collector) cleanOrphanedWorkflowCommands(home string) {
	for _, dir := range commandDirs(home) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			if isYwaiWorkflowCommand(string(data), strings.TrimSuffix(e.Name(), ".md")) {
				c.removePath(path, "workflow command")
			}
		}
	}
}

// nodeSlug mirrors internal/workflows.subAgentSlug: the suffix comes from the
// node name, then data.name, then its description.
func nodeSlug(n workflowNode) string {
	base := strings.ToLower(strings.TrimSpace(n.Name))
	if base == "" {
		base = strings.ToLower(strings.TrimSpace(n.Data.Name))
	}
	if base == "" {
		base = strings.ToLower(strings.TrimSpace(n.Data.AgentDescription))
	}
	base = sanitizeSlug(base)
	if base == "" {
		return "agent"
	}
	return base
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	prevDash := false
	emitDash := func() {
		if !prevDash && b.Len() > 0 {
			b.WriteRune('-')
			prevDash = true
		}
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
			prevDash = false
		case r == '-' || r == '_' || r == ' ':
			emitDash()
		default:
			emitDash()
		}
	}
	return strings.Trim(b.String(), "-")
}

// --- retired plugins ---------------------------------------------------------

var retiredPluginNames = map[string]bool{
	"advisor":                  true,
	"background-agents":        true,
	"background-agents-notify": true,
	"jev-gate":                 true,
	"jev-compaction":           true,
	"ywai-logo":                true,
	"tui-logo":                 true,
}

func isRetiredPluginEntry(text string) bool {
	s := strings.TrimSpace(text)
	if s == "" {
		return false
	}
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, "\\", "/")
	for _, seg := range strings.Split(strings.TrimRight(s, "/"), "/") {
		if seg == "" {
			continue
		}
		base := seg
		for _, ext := range []string{".tsx", ".ts", ".mjs", ".cjs", ".js"} {
			if strings.HasSuffix(base, ext) {
				base = strings.TrimSuffix(base, ext)
				break
			}
		}
		if retiredPluginNames[base] {
			return true
		}
	}
	return false
}

// cleanRetiredPlugins removes the plugin bundles, config entries, command,
// skill and key file of retired ywai plugins (Q7). Active plugins such as
// trail-build stay untouched.
func (c *collector) cleanRetiredPlugins(home, ocDir string) {
	pluginsDir := filepath.Join(ocDir, "plugins")
	for _, rel := range []string{
		"advisor.js",
		"background-agents.js",
		"background-agents-notify",
		"jev-gate.js",
		"jev-compaction.js",
		"ywai-logo",
	} {
		c.removePath(filepath.Join(pluginsDir, rel), "retired ywai plugin")
	}

	// Seeded copies under ~/.ywai/plugins are ywai data too.
	seeded := filepath.Join(home, ".ywai", "plugins")
	for _, rel := range []string{
		"advisor.js",
		"background-agents.js",
		"background-agents-notify.tsx",
		"jev-gate.js",
		"jev-compaction.js",
		"jev-gate-skill",
		filepath.Join("tui", "ywai-logo.tsx"),
	} {
		c.removePath(filepath.Join(seeded, rel), "seeded retired plugin")
	}

	c.removePath(filepath.Join(ocDir, "commands", "advisor.md"), "retired plugin command")
	for _, root := range skillRoots(home) {
		c.removePath(filepath.Join(root, "jev-gate"), "retired plugin skill")
	}
	c.removePath(filepath.Join(home, ".ywai", "jev-gate.json"), "retired plugin API key")

	for _, name := range []string{"opencode.json", "cli.json", "tui.json"} {
		c.filterOpenCodePlugins(filepath.Join(ocDir, name), func(entry any) bool {
			return !isRetiredPluginEntry(entryText(entry))
		})
	}
}

// --- default_agent -----------------------------------------------------------

var cleanupManagedDefaultAgents = map[string]bool{
	"":                    true,
	"build":               true,
	"plan":                true,
	"orchestrator":        true,
	"gentle-orchestrator": true,
	"qa":                  true,
	"qa-orchestrator":     true,
}

// isYwaiManagedDefault reports whether default_agent=name is ywai's to remove:
// a value ywai used to write, or a retired ywai role agent that no longer has
// a file under agents/. A retired name backed by a file the user still has is
// left alone — that default points at a real agent.
func (c *collector) isYwaiManagedDefault(ocDir, name string) bool {
	if cleanupManagedDefaultAgents[name] {
		return true
	}
	if _, retired := retiredAgentTemplates()[name]; !retired {
		return false
	}
	_, err := os.Stat(filepath.Join(ocDir, "agents", name+".md"))
	return errors.Is(err, fs.ErrNotExist)
}

// cleanDefaultAgent drops opencode.json's default_agent when it holds a value
// ywai itself could have written, or when it names a ywai role agent that the
// sweep just removed and that no longer exists as a file. In both cases the
// default is ywai's to undo; any other value is a deliberate user choice.
func (c *collector) cleanDefaultAgent(ocDir string) {
	configPath := filepath.Join(ocDir, "opencode.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return // filterOpenCodePlugins already warned about this file
	}
	raw, ok := root["default_agent"]
	if !ok {
		return
	}
	name, isStr := raw.(string)
	if !isStr || !c.isYwaiManagedDefault(ocDir, strings.TrimSpace(name)) {
		return
	}
	delete(root, "default_agent")
	c.logf("%s default_agent=%q from %s", c.verb(), name, configPath)
	if !c.opts.Apply {
		return
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		fmt.Printf("  WARNING: could not re-encode %s: %v\n", configPath, err)
		return
	}
	if err := os.WriteFile(configPath, append(out, '\n'), 0o644); err != nil {
		fmt.Printf("  WARNING: could not write %s: %v\n", configPath, err)
	}
}

// --- AGENTS.md ---------------------------------------------------------------

// ywaiMarkerBlockRe matches every ywai marker block, capturing the id. The
// strip helper skips trail-learnings: that section is still written by the
// current installer on every setup/update, so stripping it here would only
// make install re-add it. Uninstall removes it explicitly.
//
// RE2 has no backreferences, so the END marker matches any id; in practice a
// file only carries paired blocks, and the captured id drives the skip.
var ywaiMarkerBlockRe = regexp.MustCompile(`(?s)\n*<!-- BEGIN ywai:([A-Za-z0-9_-]+) -->.*?<!-- END ywai:[A-Za-z0-9_-]+ -->\n*`)

// stripYwaiMarkerBlocks removes ywai marker blocks from content. The
// trail-learnings block is kept: the installer still owns it.
func stripYwaiMarkerBlocks(content string) string {
	return ywaiMarkerBlockRe.ReplaceAllStringFunc(content, func(m string) string {
		id := ywaiMarkerBlockRe.FindStringSubmatch(m)[1]
		if id == "trail-learnings" {
			return m
		}
		return "\n"
	})
}

func (c *collector) cleanAgentsMd(home string) {
	template := ""
	if data, err := retiredAssets.ReadFile("agents_md_template.md"); err == nil {
		template = strings.TrimSpace(string(data))
	}

	path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	if data, err := os.ReadFile(path); err == nil {
		content := string(data)
		if template != "" && strings.TrimSpace(content) == template {
			c.removePath(path, "curated ywai AGENTS.md template")
		} else {
			cleaned := stripYwaiMarkerBlocks(content)
			if cleaned != content {
				trimmed := strings.TrimSpace(cleaned)
				if trimmed == "" || (template != "" && trimmed == template) {
					c.removePath(path, "curated ywai AGENTS.md template")
				} else if c.opts.Apply {
					if err := os.WriteFile(path, []byte(strings.TrimRight(cleaned, "\n")+"\n"), 0o644); err != nil {
						fmt.Printf("  WARNING: could not write %s: %v\n", path, err)
					} else {
						c.logf("removed ywai marker block(s) from %s", path)
					}
				} else {
					c.logf("%s ywai marker block(s) from %s", c.verb(), path)
				}
			}
		}
	}

	// Claude's CLAUDE.md also carries the trail-learnings marker block. Strip
	// ywai-owned blocks only; never delete the user's file.
	claudePath := filepath.Join(home, ".claude", "CLAUDE.md")
	if data, err := os.ReadFile(claudePath); err == nil {
		content := string(data)
		cleaned := stripYwaiMarkerBlocks(content)
		if cleaned != content {
			if c.opts.Apply {
				if err := os.WriteFile(claudePath, []byte(strings.TrimRight(cleaned, "\n")+"\n"), 0o644); err != nil {
					fmt.Printf("  WARNING: could not write %s: %v\n", claudePath, err)
				} else {
					c.logf("removed ywai marker block(s) from %s", claudePath)
				}
			} else {
				c.logf("%s ywai marker block(s) from %s", c.verb(), claudePath)
			}
		}
	}
}

// --- config.json -> config.yaml migration ------------------------------------

// cleanConfigMigration merges the legacy ~/.ywai/config.json into config.yaml,
// keeps only the allowed ywai keys, enforces 0600 permissions and deletes the
// JSON file (Q7/Q10).
func (c *collector) cleanConfigMigration(home string) {
	yw := filepath.Join(home, ".ywai")
	jsonPath := filepath.Join(yw, "config.json")
	yamlPath := filepath.Join(yw, "config.yaml")

	jsonData, jsonErr := os.ReadFile(jsonPath)
	jsonExists := jsonErr == nil
	var legacy map[string]any
	jsonOK := false
	if jsonExists {
		if err := json.Unmarshal(jsonData, &legacy); err != nil {
			fmt.Printf("  WARNING: %s is not valid JSON, leaving it alone: %v\n", jsonPath, err)
		} else {
			jsonOK = true
		}
	}

	yamlData, yamlErr := os.ReadFile(yamlPath)
	yamlExists := yamlErr == nil
	original := map[string]any{}
	if yamlExists {
		if err := yaml.Unmarshal(yamlData, &original); err != nil {
			fmt.Printf("  WARNING: %s is not valid YAML, leaving it alone: %v\n", yamlPath, err)
			return
		}
		if original == nil {
			original = map[string]any{}
		}
	}

	merged := map[string]any{}
	for _, k := range allowedConfigKeys {
		if v, ok := original[k]; ok {
			merged[k] = v
		}
	}
	if jsonOK {
		for _, k := range allowedConfigKeys {
			if _, exists := merged[k]; exists {
				continue
			}
			if v, ok := legacy[k]; ok {
				merged[k] = v
			}
		}
	}

	yamlChanged := !reflect.DeepEqual(original, merged) || (!yamlExists && len(merged) > 0)
	if yamlChanged && (yamlExists || len(merged) > 0) {
		if c.opts.Apply {
			if err := os.MkdirAll(yw, 0o755); err != nil {
				fmt.Printf("  WARNING: could not create %s: %v\n", yw, err)
			} else {
				out, err := yaml.Marshal(merged)
				if err != nil {
					fmt.Printf("  WARNING: could not marshal %s: %v\n", yamlPath, err)
				} else if err := os.WriteFile(yamlPath, out, 0o600); err != nil {
					fmt.Printf("  WARNING: could not write %s: %v\n", yamlPath, err)
				} else {
					_ = os.Chmod(yamlPath, 0o600)
					c.logf("updated %s (config migration)", yamlPath)
				}
			}
		} else {
			c.logf("%s update %s (config migration)", c.verb(), yamlPath)
		}
	}

	if jsonExists && jsonOK {
		c.removePath(jsonPath, "legacy config.json")
	}
}
