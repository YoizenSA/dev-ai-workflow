package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AgentProfile represents a parsed agent from ywai/agents/.
type AgentProfile struct {
	Name        string
	Description string
	Prompt      string
	Permission  map[string]string
	Skills      []string
	Mode        string
}

// LoadProfiles reads all agent directories from the given source dir.
// It walks subdirectories recursively and loads any directory containing
// AGENT.md.
func LoadProfiles(sourceDir string) (map[string]AgentProfile, error) {
	profiles := map[string]AgentProfile{}

	err := filepath.WalkDir(sourceDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		// Skip the root dir itself
		if path == sourceDir {
			return nil
		}
		// Skip if this dir doesn't have AGENT.md (it's a group folder, not an agent)
		if _, err := os.Stat(filepath.Join(path, "AGENT.md")); err != nil {
			return nil
		}

		profile, err := loadProfile(path, sourceDir)
		if err != nil {
			fmt.Printf("  Warning: skip agent %s: %v\n", filepath.Base(path), err)
			return nil
		}

		profiles[profile.Name] = *profile
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk agents dir %s: %w", sourceDir, err)
	}
	return profiles, nil
}

func loadProfile(dir string, sourceDir string) (*AgentProfile, error) {
	// Use the relative path from sourceDir as the agent name.
	rel, err := filepath.Rel(sourceDir, dir)
	if err != nil {
		rel = filepath.Base(dir)
	}
	name := filepath.ToSlash(rel)

	// Read AGENT.md
	agentFile := filepath.Join(dir, "AGENT.md")
	promptBytes, err := os.ReadFile(agentFile)
	if err != nil {
		return nil, fmt.Errorf("read AGENT.md: %w", err)
	}

	prompt := string(promptBytes)
	description := extractDescription(prompt)
	mode := extractMode(prompt)
	if mode == "" {
		mode = "primary"
	}
	sections := extractSections(prompt)
	prompt = stripFrontmatter(prompt)

	// Read permissions.json
	permsFile := filepath.Join(dir, "permissions.json")
	perms, err := parsePermissions(permsFile)
	if err != nil {
		fmt.Printf("  Warning: agent %s permissions.json error: %v, using defaults\n", name, err)
		perms = map[string]string{"read": "allow", "edit": "allow", "write": "allow", "bash": "allow"}
	}

	// Read skills.txt (optional)
	var skills []string
	skillsFile := filepath.Join(dir, "skills.txt")
	if data, err := os.ReadFile(skillsFile); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				skills = append(skills, line)
			}
		}
	}

	prompt, err = AppendSections(prompt, sections, sourceDir)
	if err != nil {
		return nil, err
	}

	return &AgentProfile{
		Name:        name,
		Description: description,
		Prompt:      prompt,
		Permission:  perms,
		Skills:      skills,
		Mode:        mode,
	}, nil
}

// extractSections parses the `sections:` field from YAML frontmatter.
// Returns a slice of section names (e.g. ["context-gathering"]).
func extractSections(prompt string) []string {
	if !strings.HasPrefix(prompt, "---") {
		return nil
	}
	end := strings.Index(prompt[3:], "---")
	if end == -1 {
		return nil
	}
	frontmatter := prompt[3 : end+3]
	for _, line := range strings.Split(frontmatter, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "sections:") {
			value := strings.TrimSpace(strings.TrimPrefix(trimmed, "sections:"))
			// Parse YAML array: [handoff, context-gathering]
			value = strings.Trim(value, "[]")
			if value == "" {
				return nil
			}
			parts := strings.Split(value, ",")
			var result []string
			for _, p := range parts {
				s := strings.TrimSpace(p)
				if s != "" {
					result = append(result, s)
				}
			}
			return result
		}
	}
	return nil
}

// AppendSections resolves and appends shared section files from the
// agents/sections/ directory. Each section is a .md file named after
// the section (e.g. "context-gathering" -> sections/context-gathering.md). A
// section already in the prompt is not appended again. A missing section is
// an error, so a typo cannot ship a prompt without its contract.
func AppendSections(prompt string, sections []string, sourceDir string) (string, error) {
	if len(sections) == 0 {
		return prompt, nil
	}
	sectionsDir := filepath.Join(sourceDir, "sections")
	var b strings.Builder
	b.WriteString(strings.TrimRight(prompt, "\n"))
	for _, s := range sections {
		path := filepath.Join(sectionsDir, s+".md")
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("section %q: %w", s, err)
		}
		body := strings.TrimSpace(string(data))
		if strings.Contains(b.String(), body) {
			continue
		}
		b.WriteString("\n\n")
		b.WriteString(body)
	}
	return b.String(), nil
}

// extractDescription returns the agent description. It prefers the YAML
// frontmatter `description:` field (including folded `>`/literal `|` blocks),
// and falls back to the first body line, then the first heading.
func extractDescription(prompt string) string {
	if desc := frontmatterDescription(prompt); desc != "" {
		return desc
	}

	// Strip YAML frontmatter
	content := prompt
	if strings.HasPrefix(content, "---") {
		end := strings.Index(content[3:], "---")
		if end != -1 {
			content = content[end+6:]
		}
	}

	// Find the first non-empty line
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			if len(line) > 120 {
				return line[:120] + "..."
			}
			return line
		}
	}

	// Fallback: use first heading
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}

	return "agent"
}

// frontmatterDescription parses the `description:` field from YAML frontmatter.
// It supports inline values (`description: text`) and folded/literal block
// scalars (`description: >` followed by indented lines).
func frontmatterDescription(prompt string) string {
	if !strings.HasPrefix(prompt, "---") {
		return ""
	}
	end := strings.Index(prompt[3:], "---")
	if end == -1 {
		return ""
	}
	frontmatter := prompt[3 : end+3]
	lines := strings.Split(frontmatter, "\n")

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "description:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "description:"))

		// Inline value (not a block scalar indicator).
		if value != "" && value != ">" && value != "|" && value != ">-" && value != "|-" {
			return value
		}

		// Block scalar: collect subsequent more-indented lines until the next key.
		var parts []string
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) == "" {
				continue
			}
			// A new top-level key (e.g. `role:`, `tools:`) ends the block.
			if !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
				break
			}
			parts = append(parts, strings.TrimSpace(next))
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// extractMode parses the `mode:` field from YAML frontmatter.
func extractMode(prompt string) string {
	if !strings.HasPrefix(prompt, "---") {
		return ""
	}
	end := strings.Index(prompt[3:], "---")
	if end == -1 {
		return ""
	}
	frontmatter := prompt[3 : end+3]
	for _, line := range strings.Split(frontmatter, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "mode:") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "mode:"))
		}
	}
	return ""
}

// parsePermissions reads permissions.json and returns a permission map.
func parsePermissions(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var perms map[string]string
	if err := json.Unmarshal(data, &perms); err != nil {
		return nil, err
	}
	return perms, nil
}
