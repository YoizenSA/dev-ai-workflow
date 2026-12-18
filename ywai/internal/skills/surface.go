package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Skill surface: every SKILL.md OpenCode can load, per its documented
// locations (project .opencode/.claude/.agents walking up to the repo root,
// plus the three global dirs). Names must be unique across all of them;
// anything else is a duplicate/shadowing report.

// SurfaceLocation is one scanned root.
type SurfaceLocation struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Found bool   `json:"found"`
}

// SurfaceEntry is one copy of a skill.
type SurfaceEntry struct {
	Location string `json:"location"`
	Path     string `json:"path"` // skill dir
	Hash     string `json:"hash"` // sha256 of SKILL.md, 12 hex chars; "" when unreadable
	Symlink  string `json:"symlink,omitempty"`
	Broken   bool   `json:"broken,omitempty"`
}

// SurfaceSkill groups every copy of one skill name. Status is unique (one
// readable copy), duplicate (identical copies), shadowed (copies differ) or
// unreadable (no SKILL.md).
type SurfaceSkill struct {
	Name    string         `json:"name"`
	Status  string         `json:"status"`
	Entries []SurfaceEntry `json:"entries"`
}

// Surface is the full scan result.
type Surface struct {
	ProjectDir string            `json:"projectDir"`
	Locations  []SurfaceLocation `json:"locations"`
	Skills     []SurfaceSkill    `json:"skills"`
}

// Scan scans the global roots plus the project chain for projectDir.
func Scan(projectDir string) Surface {
	s := ScanRoots(GlobalRoots(), ProjectChains(projectDir))
	s.ProjectDir = projectDir
	return s
}

// GlobalRoots returns the three global skill dirs, honoring XDG_CONFIG_HOME
// and CLAUDE_CONFIG_DIR.
func GlobalRoots() map[string]string {
	home, _ := os.UserHomeDir()
	return map[string]string{
		"global-opencode": filepath.Join(config.OpenCodeUserConfigDir(), "skills"),
		"global-claude":   filepath.Join(config.ClaudeConfigDir(), "skills"),
		"global-agents":   filepath.Join(home, ".agents", "skills"),
	}
}

// ProjectChains walks from dir up to the repo root (first dir with .git)
// collecting the per-project skill roots, innermost first. It never enters
// the home dir: those are the global roots.
func ProjectChains(dir string) map[string][]string {
	out := map[string][]string{"project-opencode": {}, "project-claude": {}, "project-agents": {}}
	cur, err := filepath.Abs(dir)
	if err != nil {
		return out
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		home, _ = filepath.Abs(home)
	}
	for i := 0; i < 25; i++ {
		if home != "" && strings.EqualFold(filepath.Clean(cur), filepath.Clean(home)) {
			break
		}
		out["project-opencode"] = append(out["project-opencode"], filepath.Join(cur, ".opencode", "skills"))
		out["project-claude"] = append(out["project-claude"], filepath.Join(cur, ".claude", "skills"))
		out["project-agents"] = append(out["project-agents"], filepath.Join(cur, ".agents", "skills"))
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			break // repo root: OpenCode does not look above it
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return out
}

// ScanRoots is pure over explicit roots: globalRoots maps location key to
// dir; projectChains lists, per key, candidate dirs innermost first.
func ScanRoots(globalRoots map[string]string, projectChains map[string][]string) Surface {
	var locs []SurfaceLocation
	byName := map[string][]SurfaceEntry{}
	seen := map[string]bool{}

	add := func(key, label, dir string) {
		st, err := os.Stat(dir)
		found := err == nil && st.IsDir()
		locs = append(locs, SurfaceLocation{Key: key, Label: label, Path: dir, Found: found})
		if !found || seen[filepath.Clean(dir)] {
			return
		}
		seen[filepath.Clean(dir)] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() && e.Type()&os.ModeSymlink == 0 {
				continue
			}
			skillDir := filepath.Join(dir, e.Name())
			entry := SurfaceEntry{Location: key, Path: skillDir}
			if body, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); err == nil {
				sum := sha256.Sum256(body)
				entry.Hash = hex.EncodeToString(sum[:])[:12]
			}
			if target, err := os.Readlink(skillDir); err == nil {
				entry.Symlink = target
				if _, err := os.Stat(skillDir); err != nil {
					entry.Broken = true
				}
			}
			byName[e.Name()] = append(byName[e.Name()], entry)
		}
	}

	for _, k := range sortedKeys(globalRoots) {
		add(k, "Global "+strings.TrimPrefix(k, "global-"), globalRoots[k])
	}
	for _, k := range sortedKeys(projectChains) {
		for _, dir := range projectChains[k] {
			add(k, "Project "+strings.TrimPrefix(k, "project-"), dir)
		}
	}

	skills := make([]SurfaceSkill, 0, len(byName))
	for name, entries := range byName {
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Location != entries[j].Location {
				return entries[i].Location < entries[j].Location
			}
			return entries[i].Path < entries[j].Path
		})
		hashes := map[string]bool{}
		for _, e := range entries {
			if readable(e) {
				hashes[e.Hash] = true
			}
		}
		status := "unique"
		switch {
		case len(hashes) == 0:
			status = "unreadable"
		case len(hashes) > 1:
			status = "shadowed"
		case readableCount(entries) > 1:
			status = "duplicate"
		}
		skills = append(skills, SurfaceSkill{Name: name, Status: status, Entries: entries})
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return Surface{Locations: locs, Skills: skills}
}

// RemoveCopy deletes one copy of a skill. The path must be an entry of the
// scan s, and the last readable copy of a skill is never removed.
func RemoveCopy(s Surface, path string) error {
	target := filepath.Clean(path)
	for _, sk := range s.Skills {
		for _, e := range sk.Entries {
			if filepath.Clean(e.Path) != target {
				continue
			}
			if len(sk.Entries) < 2 || (readable(e) && readableCount(sk.Entries) < 2) {
				return fmt.Errorf("%s is the last copy of skill %q", path, sk.Name)
			}
			return removeEntry(target)
		}
	}
	return fmt.Errorf("%s is not a scanned skill copy", path)
}

// removeEntry removes a skill dir: symlinks go as links (never followed);
// directories need SKILL.md unless empty.
func removeEntry(target string) error {
	st, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return os.Remove(target)
	}
	if !st.IsDir() {
		return fmt.Errorf("not a skill directory")
	}
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		entries, readErr := os.ReadDir(target)
		if readErr != nil || len(entries) > 0 {
			return fmt.Errorf("no SKILL.md at path")
		}
		return os.Remove(target)
	}
	return os.RemoveAll(target)
}

func readable(e SurfaceEntry) bool { return !e.Broken && e.Hash != "" }

// readableCount counts distinct readable copies: a link to a copy already
// counted (how Claude Code reads ~/.agents/skills) is the same copy.
func readableCount(entries []SurfaceEntry) int {
	seen := map[string]bool{}
	for _, e := range entries {
		if readable(e) {
			seen[realPath(e.Path)] = true
		}
	}
	return len(seen)
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// StandardizeAction keeps one copy of a skill and removes the rest.
type StandardizeAction struct {
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Keep   string   `json:"keep"`
	Remove []string `json:"remove"`
}

// keepRank orders which copy survives: project intent first, then the
// canonical ~/.agents/skills (every host reads it). Shadowed copies differ,
// so OpenCode's own global copy beats Claude's; identical duplicates drop
// the per-host copies first, Claude compat links before legacy OpenCode.
func keepRank(location, status string) int {
	order := []string{"project-opencode", "project-claude", "project-agents", "global-agents", "global-opencode", "global-claude"}
	if status == "duplicate" {
		order[4], order[5] = "global-claude", "global-opencode"
	}
	for i, l := range order {
		if l == location {
			return i
		}
	}
	return len(order)
}

// PlanStandardize returns, for every duplicate or shadowed skill, the copy
// to keep and the readable copies to remove. Broken links and unreadable
// dirs are left to the per-copy remove button.
func PlanStandardize(s Surface) []StandardizeAction {
	plan := []StandardizeAction{}
	for _, sk := range s.Skills {
		if sk.Status != "duplicate" && sk.Status != "shadowed" {
			continue
		}
		var best *SurfaceEntry
		for i, e := range sk.Entries {
			if readable(e) && (best == nil || keepRank(e.Location, sk.Status) < keepRank(best.Location, sk.Status)) {
				best = &sk.Entries[i]
			}
		}
		a := StandardizeAction{Name: sk.Name, Status: sk.Status, Keep: best.Path, Remove: []string{}}
		for _, e := range sk.Entries {
			if readable(e) && realPath(e.Path) != realPath(best.Path) {
				a.Remove = append(a.Remove, e.Path)
			}
		}
		plan = append(plan, a)
	}
	return plan
}

// ApplyStandardize removes the planned copies through RemoveCopy, so only
// paths of the scan s go and the last readable copy is refused.
func ApplyStandardize(s Surface, plan []StandardizeAction) error {
	var errs []string
	for _, a := range plan {
		for _, p := range a.Remove {
			if err := RemoveCopy(s, p); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}
