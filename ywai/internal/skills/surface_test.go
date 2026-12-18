package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSurfaceSkill(t *testing.T, root, name, body string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestScanRootsFlagsDuplicatesAndShadows(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeSurfaceSkill(t, a, "dup", "same")
	writeSurfaceSkill(t, b, "dup", "same")
	writeSurfaceSkill(t, a, "shadow", "one")
	writeSurfaceSkill(t, b, "shadow", "two")
	writeSurfaceSkill(t, a, "solo", "x")

	s := ScanRoots(map[string]string{"global-a": a, "global-b": b}, nil)
	got := map[string]string{}
	for _, sk := range s.Skills {
		got[sk.Name] = sk.Status
	}
	want := map[string]string{"dup": "duplicate", "shadow": "shadowed", "solo": "unique"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s status = %q, want %q", k, got[k], v)
		}
	}
}

func TestRemoveCopyOnlyScannedPathsAndNeverLastCopy(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	keep := writeSurfaceSkill(t, a, "dup", "same")
	drop := writeSurfaceSkill(t, b, "dup", "same")
	solo := writeSurfaceSkill(t, a, "solo", "x")
	outside := writeSurfaceSkill(t, t.TempDir(), "dup", "same")
	roots := map[string]string{"global-a": a, "global-b": b}

	if err := RemoveCopy(ScanRoots(roots, nil), outside); err == nil {
		t.Error("removing a path the scan did not return must fail")
	}
	if err := RemoveCopy(ScanRoots(roots, nil), solo); err == nil {
		t.Error("removing the only copy of a skill must fail")
	}
	if err := RemoveCopy(ScanRoots(roots, nil), drop); err != nil {
		t.Fatalf("removing a duplicate: %v", err)
	}
	if _, err := os.Stat(drop); !os.IsNotExist(err) {
		t.Error("duplicate copy still on disk")
	}
	if err := RemoveCopy(ScanRoots(roots, nil), keep); err == nil {
		t.Error("removing what is now the last copy must fail")
	}
	for _, p := range []string{keep, solo, outside} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
}

func TestProjectChainsStopAtRepoRoot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "a")
	_ = os.Mkdir(sub, 0o755)
	chains := ProjectChains(sub)
	if n := len(chains["project-claude"]); n != 2 {
		t.Errorf("project-claude chain = %v, want sub + repo root", chains["project-claude"])
	}
}

func TestGlobalRootsHonorClaudeConfigDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cc := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cc)
	if got := GlobalRoots()["global-claude"]; got != filepath.Join(cc, "skills") {
		t.Errorf("global-claude = %q, want under CLAUDE_CONFIG_DIR", got)
	}
}

func TestPlanStandardizeKeepsRankedCopy(t *testing.T) {
	agents, claude, opencode := t.TempDir(), t.TempDir(), t.TempDir()
	keepDup := writeSurfaceSkill(t, agents, "dup", "same")
	writeSurfaceSkill(t, claude, "dup", "same")
	writeSurfaceSkill(t, opencode, "dup", "same")
	keepShadow := writeSurfaceSkill(t, opencode, "shadow", "one")
	writeSurfaceSkill(t, claude, "shadow", "two")
	writeSurfaceSkill(t, claude, "solo", "x")
	s := ScanRoots(map[string]string{"global-agents": agents, "global-claude": claude, "global-opencode": opencode}, nil)

	plan := PlanStandardize(s)
	kept := map[string]string{}
	removed := 0
	for _, a := range plan {
		kept[a.Name] = a.Keep
		removed += len(a.Remove)
		if a.Name == "solo" {
			t.Error("unique skill must not be planned")
		}
	}
	if kept["dup"] != keepDup || kept["shadow"] != keepShadow {
		t.Errorf("kept = %v", kept)
	}
	if removed != 3 {
		t.Errorf("removed = %d, want 3", removed)
	}
}

func TestApplyStandardizeNeverRemovesLastCopy(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	keep := writeSurfaceSkill(t, a, "dup", "same")
	drop := writeSurfaceSkill(t, b, "dup", "same")
	roots := map[string]string{"global-agents": a, "global-claude": b}

	if err := ApplyStandardize(ScanRoots(roots, nil), []StandardizeAction{{Name: "dup", Keep: drop, Remove: []string{keep}}}); err != nil {
		t.Fatal(err)
	}
	// Stale plan replayed against a fresh scan: kept copy must survive.
	if err := ApplyStandardize(ScanRoots(roots, nil), []StandardizeAction{{Name: "dup", Keep: keep, Remove: []string{drop}}}); err == nil {
		t.Error("removing the last copy must fail")
	}
	if _, err := os.Stat(drop); err != nil {
		t.Errorf("last copy removed: %v", err)
	}
}

// A host link pointing at the canonical copy is how Claude Code reads
// ~/.agents/skills: it is not a duplicate and must never be removed.
func TestLinkToSameCopyIsNotDuplicate(t *testing.T) {
	agents, claude := t.TempDir(), t.TempDir()
	dir := writeSurfaceSkill(t, agents, "ado", "same")
	if err := os.Symlink(dir, filepath.Join(claude, "ado")); err != nil {
		t.Fatal(err)
	}
	s := ScanRoots(map[string]string{"global-agents": agents, "global-claude": claude}, nil)
	if got := s.Skills[0].Status; got != "unique" {
		t.Errorf("status = %q, want unique", got)
	}
	if plan := PlanStandardize(s); len(plan) != 0 {
		t.Errorf("plan = %+v, want none", plan)
	}
}
