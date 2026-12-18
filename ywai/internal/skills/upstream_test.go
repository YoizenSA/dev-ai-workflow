package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// upstreamFixture builds a git repo with skills/x at two commits and returns
// (repo, oldRef, newRef).
func upstreamFixture(t *testing.T) (string, string, string) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	writeFile(t, filepath.Join(repo, "skills/x/SKILL.md"), "v1\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-qm", "one")
	old := gitRun(t, repo, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(repo, "skills/x/SKILL.md"), "v2\n")
	writeFile(t, filepath.Join(repo, "skills/x/extra.md"), "new\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-qm", "two")
	return repo, old, gitRun(t, repo, "rev-parse", "HEAD")
}

func localSkill(t *testing.T, repo, ref, body string) string {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "x/SKILL.md"), body)
	writeFile(t, filepath.Join(src, "x", extraSkillMarkerFile),
		"managed-by: ywai\nsource: "+repo+"\nsource_path: skills/x\nsource_ref: "+ref+"\n")
	return src
}

func TestSyncUpstreamCleanSkillUpdates(t *testing.T) {
	repo, old, head := upstreamFixture(t)
	src := localSkill(t, repo, old, "v1\n")

	res := SyncUpstream(src, nil, false)
	if len(res) != 1 || res[0].Status != UpstreamUpdate {
		t.Fatalf("dry-run = %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "x/SKILL.md")); string(b) != "v1\n" {
		t.Fatal("dry-run wrote files")
	}

	res = SyncUpstream(src, nil, true)
	if res[0].Status != UpstreamUpdate || res[0].NewRef != head {
		t.Fatalf("apply = %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "x/SKILL.md")); string(b) != "v2\n" {
		t.Fatalf("SKILL.md = %q", b)
	}
	if _, err := os.Stat(filepath.Join(src, "x/extra.md")); err != nil {
		t.Fatal("new upstream file not copied")
	}
	m, _ := os.ReadFile(filepath.Join(src, "x", extraSkillMarkerFile))
	if !strings.Contains(string(m), "source_ref: "+head) || !strings.Contains(string(m), "managed-by: ywai") {
		t.Fatalf("marker = %q", m)
	}
	if res = SyncUpstream(src, nil, false); res[0].Status != UpstreamCurrent {
		t.Fatalf("after apply = %+v", res)
	}
}

func TestSyncUpstreamLocalEditsNeverOverwritten(t *testing.T) {
	repo, old, _ := upstreamFixture(t)
	src := localSkill(t, repo, old, "v1 edited\n")

	res := SyncUpstream(src, []string{"x"}, true)
	if res[0].Status != UpstreamLocalEdits {
		t.Fatalf("status = %+v", res)
	}
	if !strings.Contains(res[0].Diff, "edited") || !strings.Contains(res[0].Diff, "+v2") {
		t.Fatalf("diff missing local or upstream change:\n%s", res[0].Diff)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "x/SKILL.md")); string(b) != "v1 edited\n" {
		t.Fatal("local edits overwritten")
	}
}

func TestSyncUpstreamSkipsSkillsWithoutSource(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "y/SKILL.md"), "y\n")
	writeFile(t, filepath.Join(src, "y", extraSkillMarkerFile), "managed-by: ywai\n")
	if res := SyncUpstream(src, nil, false); len(res) != 0 {
		t.Fatalf("got %+v", res)
	}
}
