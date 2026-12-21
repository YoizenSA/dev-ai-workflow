package skills

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
)

// skillsShAgents maps ywai agent ids to skills.sh agent ids. Agents without
// an entry are skipped.
var skillsShAgents = map[string]string{
	"opencode":       "opencode",
	"claude-code":    "claude-code",
	"cursor":         "cursor",
	"gemini-cli":     "gemini-cli",
	"vscode-copilot": "github-copilot",
	"codex":          "codex",
	"kimi":           "kimi-code-cli",
	"qwen-code":      "qwen-code",
	"antigravity":    "antigravity",
	"kiro-ide":       "kiro-cli",
	"openclaw":       "openclaw",
	"trae-ide":       "trae",
	"windsurf":       "windsurf",
	"pi":             "pi",
}

// validSource matches a skills.sh package name, "owner/repo".
var validSource = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// SkillsShArgs builds the npx arguments that install ids from source for the
// given ywai agent ids, or nil when no agent is supported by skills.sh.
func SkillsShArgs(source string, ids, agentIDs []string) []string {
	seen := map[string]bool{}
	var targets []string
	for _, id := range agentIDs {
		if t, ok := skillsShAgents[id]; ok && !seen[t] {
			seen[t] = true
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 || len(ids) == 0 {
		return nil
	}
	sort.Strings(targets)
	args := []string{"-y", "skills", "add", source, "-g", "-y", "--no-telemetry", "-a"}
	args = append(args, targets...)
	args = append(args, "-s")
	return append(args, ids...)
}

// InstallSkillsSh installs the TokenBank skills linked to skills.sh, one npx
// run per source package.
func InstallSkillsSh(linked []CatalogSkill, agentIDs []string) error {
	bySource := map[string][]string{}
	var issues []error
	for _, s := range linked {
		if !validSource.MatchString(s.Source) || !skillID.MatchString(s.ID) {
			issues = append(issues, fmt.Errorf("invalid skills.sh link %q for %s", s.Source, s.ID))
			continue
		}
		bySource[s.Source] = append(bySource[s.Source], s.ID)
	}
	if len(bySource) == 0 {
		return errors.Join(issues...)
	}
	if _, err := exec.LookPath("npx"); err != nil {
		return errors.Join(append(issues, errors.New("npx not found; install Node.js to get skills.sh skills"))...)
	}
	sources := make([]string, 0, len(bySource))
	for src := range bySource {
		sources = append(sources, src)
	}
	sort.Strings(sources)
	for _, src := range sources {
		ids := bySource[src]
		sort.Strings(ids)
		args := SkillsShArgs(src, ids, agentIDs)
		if args == nil {
			continue
		}
		cmd := exec.Command("npx", args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			issues = append(issues, fmt.Errorf("npx skills add %s: %w", src, err))
		}
	}
	return errors.Join(issues...)
}
