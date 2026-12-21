package cleanup

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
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

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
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
	"claude_code_tokenbank",
	"default_model",
	"tokenbank_mcps",
	"tokenbank_mcps_optin",
	"tokenbank_builtin_mcps",
	"tokenbank_skills_optin",
	"auto_update",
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
		filepath.Join(home, ".pi", "agent", "agents"),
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

// sidecarDirs are the directories a ywai group sidecar (.ywai-groups.json) or
// delegation sidecar may live in.
func sidecarDirs(home string) []string {
	return append(agentDirs(home),
		filepath.Join(home, ".pi", "agent"),
		filepath.Join(home, ".omp", "agent"),
	)
}

// loadSidecars reads every .ywai-groups.json before anything is deleted: an
// agent name listed there is one ywai installed into that directory.
func (c *collector) loadSidecars(home string) {
	if c.owned != nil {
		return
	}
	c.owned = map[string]map[string]bool{}
	for _, dir := range sidecarDirs(home) {
		data, err := os.ReadFile(filepath.Join(dir, ".ywai-groups.json"))
		if err != nil {
			continue
		}
		var groups map[string]any
		if json.Unmarshal(data, &groups) != nil {
			continue
		}
		set := map[string]bool{}
		for name := range groups {
			set[name] = true
		}
		c.owned[filepath.Clean(dir)] = set
	}
}

// Whole normalized bodies only: a prefix match would delete user edits.
// dev and architect include the skills and shared sections rendered by
// c1dbfae (fast-tools) and facb7b3 (Graft). planning and orchestrator
// were also installed without the final Typed Contracts section.
var legacyAgentDigests = map[string][]string{
	"dev": {
		"b7eac1d5ab68c93723e1a98e1231e52163c0b7efe93e878468603a7807583c42",
		"9b835e424a74f65a588a6e17ad72ff636654f91d4117379ef27ff0d7f5416a1d",
	},
	"architect": {
		"b114c87a6abe273126205eb820be407ee6a17f8e5f6ad284d9e1d8461c693d83",
		"c8dca68d8d61fee00bf23a442d8cebe24ee4fe189e87669ac1c144f6ab9fe89b",
	},
	"planning":     {"1b54994ef1b8d19b2dd6b6a29a1a4c809b39a4c9cd2937094ea4605bf7207dba"},
	"orchestrator": {"c5785fb44176817e018d81605135d1b33fdd1c5f010070a9251eb630c1778824"},
}

// ownsAgent reports whether an agent file is provably ywai's. reviewer is the
// one profile ywai still ships, so it never is. A name with a retired template
// is ywai's only while its body still matches that template, so user edits
// survive. Any other name is ywai's when the group sidecar of its directory
// lists it. A name and a ywai-looking frontmatter alone prove nothing.
func (c *collector) ownsAgent(dir, base, content string) bool {
	if base == "" || base == "reviewer" {
		return false
	}
	body := normalizeAgentBody(content)
	if digests := legacyAgentDigests[base]; len(digests) > 0 && slices.Contains(digests, fmt.Sprintf("%x", sha256.Sum256([]byte(body)))) {
		return true
	}
	if tpl, ok := retiredAgentTemplates()[base]; ok {
		return body == tpl
	}
	return c.owned[filepath.Clean(dir)][base]
}

// maxAgentDepth bounds the walk: agents sit at <dir>/x.md or, in the grouped
// layouts, <dir>/<group>/x.md.
const maxAgentDepth = 2

// cleanRetiredRoleAgents removes role agents ywai used to ship (Q7) from
// every host, keeping anything ownsAgent cannot prove is ywai's.
func (c *collector) cleanRetiredRoleAgents(home string) {
	c.loadSidecars(home)
	for _, dir := range agentDirs(home) {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			rel, _ := filepath.Rel(dir, path)
			depth := len(strings.Split(rel, string(filepath.Separator)))
			if d.IsDir() {
				if path != dir && (depth >= maxAgentDepth || d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil
			}
			if c.ownsAgent(dir, strings.TrimSuffix(d.Name(), ".md"), string(data)) {
				c.removePath(path, "retired ywai agent")
			}
			return nil
		})
	}

	// Legacy sidecars for agent groups and delegations are ywai-owned and have
	// no meaning once the profiles are gone.
	for _, dir := range sidecarDirs(home) {
		c.removePath(filepath.Join(dir, ".ywai-groups.json"), "legacy agent group sidecar")
		c.removePath(filepath.Join(dir, "delegations.json"), "legacy delegation sidecar")
	}
}

// ywaiWorkflowSeeds are the workflows ywai ever bundled. Each exported a
// `<seed>-orchestrator` agent, one `<seed>-<node>` agent per sub-agent node
// and a `/<seed>` command, into every host.
var ywaiWorkflowSeeds = []string{
	"feature-delivery", "goal", "ship", "patrol", "planning",
	"qa-automation", "qa-exploratory", "scenario-verification", "social-refactor",
}

// isWorkflowCommandFor reports whether a slash command's frontmatter targets
// the `<name>-orchestrator` agent, which is what ywai's exporter wrote.
func isWorkflowCommandFor(content, name string) bool {
	want := "agent: " + name + "-orchestrator"
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

// isYwaiWorkflowCommand reports whether a slash command file is one of ywai's
// bundled workflow exports.
func isYwaiWorkflowCommand(content, base string) bool {
	return slices.Contains(ywaiWorkflowSeeds, base) && isWorkflowCommandFor(content, base)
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
	c.loadSidecars(home)
	homeDirs := agentDirs(home)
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
					p := filepath.Join(ad, id+".md")
					if data, err := os.ReadFile(p); err == nil && c.ownsAgent(ad, id, string(data)) {
						c.removePath(p, "workflow-exported agent")
					}
				}
			}
			for _, cd := range cmdDirs {
				p := filepath.Join(cd, name+".md")
				if data, err := os.ReadFile(p); err == nil && isWorkflowCommandFor(string(data), name) {
					c.removePath(p, "workflow command")
				}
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
	// ywai installs no OpenCode plugins anymore (vision, trail and Orca
	// status bundles included).
	"vision-bridge": true,
	"trail-build":   true,
	"graft-build":   true,
	"orca-status":   true,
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
// skill and key file of retired ywai plugins (Q7). ywai ships no plugins
// anymore, so every bundle it ever vendored is retired; user plugins stay.
func (c *collector) cleanRetiredPlugins(home, ocDir string) {
	pluginsDir := filepath.Join(ocDir, "plugins")
	for _, rel := range []string{
		"advisor.js",
		"background-agents.js",
		"background-agents-notify",
		"jev-gate.js",
		"jev-compaction.js",
		"ywai-logo",
		"vision-bridge.js",
		"trail-build.js",
		"graft-build.js",
		"orca-status",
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
		"vision-bridge.js",
		"trail-build.js",
		filepath.Join("tui", "orca-status.tsx"),
	} {
		c.removePath(filepath.Join(seeded, rel), "seeded retired plugin")
	}

	c.removePath(filepath.Join(ocDir, "commands", "advisor.md"), "retired plugin command")
	for _, root := range skillRoots(home) {
		c.removePath(filepath.Join(root, "jev-gate"), "retired plugin skill")
	}
	c.removePath(filepath.Join(home, ".ywai", "jev-gate.json"), "retired plugin API key")
	c.cleanRetiredSkills(home)

	for _, name := range []string{"opencode.json", "cli.json", "tui.json"} {
		c.filterOpenCodePlugins(filepath.Join(ocDir, name), func(entry any) bool {
			return !isRetiredPluginEntry(entryText(entry))
		})
	}
}

// retiredSkills are skills ywai once shipped and has since dropped or merged
// into another skill.
var retiredSkills = []string{
	"council", "cross-critique", "bulk-read", "delegate-opencode2",
	"i-have-adhd", "teach", "skill-doctor", "resolving-merge-conflicts", "diks",
	"grill-with-docs", "condition-based-waiting", "judgment-day",
	// owned by gentle-ai, which installs them itself
	"chained-pr", "cognitive-doc-design", "work-unit-commits",
}

// cleanRetiredSkills removes ywai's copies of retired skills. Only a real
// directory carrying ywai's .ywai-extra marker goes; a user's own skill with
// the same name stays.
func (c *collector) cleanRetiredSkills(home string) {
	for _, root := range skillRoots(home) {
		for _, name := range retiredSkills {
			dir := filepath.Join(root, name)
			info, err := os.Lstat(dir)
			if err != nil {
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				// A host link (how Claude reads ~/.agents/skills) goes when it
				// points at ywai's copy or at nothing; a link to a user's own
				// skill stays.
				_, statErr := os.Stat(dir)
				_, markErr := os.Stat(filepath.Join(dir, ".ywai-extra"))
				if statErr != nil || markErr == nil {
					c.removePath(dir, "link to retired ywai skill")
				}
				continue
			}
			if !info.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, ".ywai-extra")); err != nil {
				continue
			}
			c.removePath(dir, "retired ywai skill")
		}
	}
}

// --- default_agent -----------------------------------------------------------

var cleanupManagedDefaultAgents = map[string]bool{
	"build":               true,
	"plan":                true,
	"orchestrator":        true,
	"gentle-orchestrator": true,
	"qa":                  true,
	"qa-orchestrator":     true,
}

// cleanDefaultAgent drops opencode.json(c)'s default_agent when it holds a
// value ywai itself wrote. Any other value is a deliberate user choice.
func (c *collector) cleanDefaultAgent(ocDir string) {
	configPath := config.FindJSONCPath(ocDir, "opencode")
	root, err := config.ReadJSONC(configPath)
	if err != nil {
		return
	}
	raw, ok := root["default_agent"]
	if !ok {
		return
	}
	name, isStr := raw.(string)
	if !isStr || !cleanupManagedDefaultAgents[strings.TrimSpace(name)] {
		return
	}
	delete(root, "default_agent")
	c.logf("%s default_agent=%q from %s", c.verb(), name, configPath)
	if !c.opts.Apply {
		return
	}
	if err := config.WriteJSONC(configPath, root); err != nil {
		fmt.Printf("  WARNING: %v\n", err)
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
		bare := strings.TrimSpace(ywaiMarkerBlockRe.ReplaceAllString(content, "\n"))
		if template != "" && bare == template {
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

	yamlOK := true
	yamlChanged := !reflect.DeepEqual(original, merged) || (!yamlExists && len(merged) > 0)
	if yamlChanged && (yamlExists || len(merged) > 0) {
		if c.opts.Apply {
			yamlOK = false
			if err := os.MkdirAll(yw, 0o755); err != nil {
				fmt.Printf("  WARNING: could not create %s: %v\n", yw, err)
			} else {
				out, err := yaml.Marshal(merged)
				if err != nil {
					fmt.Printf("  WARNING: could not marshal %s: %v\n", yamlPath, err)
				} else if err := os.WriteFile(yamlPath, out, 0o600); err != nil {
					fmt.Printf("  WARNING: could not write %s: %v\n", yamlPath, err)
				} else {
					yamlOK = true
					_ = os.Chmod(yamlPath, 0o600)
					c.logf("updated %s (config migration)", yamlPath)
				}
			}
		} else {
			c.logf("%s update %s (config migration)", c.verb(), yamlPath)
		}
	}

	// Only drop the JSON once its keys are safely in config.yaml.
	if jsonExists && jsonOK && yamlOK {
		c.removePath(jsonPath, "legacy config.json")
	}
}
