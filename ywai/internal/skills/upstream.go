package skills

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Upstream sync statuses.
const (
	UpstreamCurrent    = "up-to-date"
	UpstreamUpdate     = "update-available"
	UpstreamLocalEdits = "local-edits"
	UpstreamError      = "error"
)

// UpstreamResult is the sync outcome for one third-party skill.
type UpstreamResult struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Ref    string `json:"ref"`
	NewRef string `json:"new_ref,omitempty"`
	Status string `json:"status"`
	Diff   string `json:"diff,omitempty"`
	Error  string `json:"error,omitempty"`
}

// localOnlyFiles are ywai bookkeeping files never present upstream.
var localOnlyFiles = map[string]bool{extraSkillMarkerFile: true, "metadata.json": true}

// UpstreamSourceDir is where ywai reads its shipped skills (repo checkout or
// data dir).
func UpstreamSourceDir() string { return skillsSourceDir() }

// SyncUpstream compares every skill under srcDir whose .ywai-extra marker
// records a source (or only names, when given) against its upstream repo.
// A skill byte-identical to upstream at source_ref is clean: apply replaces it
// with upstream HEAD and bumps source_ref. Local edits are never overwritten;
// the result carries the diffs for review instead.
func SyncUpstream(srcDir string, names []string, apply bool) []UpstreamResult {
	if len(names) == 0 {
		entries, _ := os.ReadDir(srcDir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	clones := map[string]string{} // ponytail: one clone per repo per run
	defer func() {
		for _, d := range clones {
			os.RemoveAll(filepath.Dir(d))
		}
	}()
	var out []UpstreamResult
	for _, n := range names {
		dir := filepath.Join(srcDir, n)
		src, path, ref := markerField(dir, "source"), markerField(dir, "source_path"), markerField(dir, "source_ref")
		if src == "" {
			continue
		}
		r := UpstreamResult{Name: n, Source: src, Ref: ref}
		if err := syncOne(&r, dir, path, clones, apply); err != nil {
			r.Status, r.Error = UpstreamError, err.Error()
		}
		out = append(out, r)
	}
	return out
}

func syncOne(r *UpstreamResult, dir, path string, clones map[string]string, apply bool) error {
	if path == "" || r.Ref == "" {
		return fmt.Errorf("marker needs source_path and source_ref")
	}
	clone, ok := clones[r.Source]
	if !ok {
		tmp, err := os.MkdirTemp("", "ywai-upstream-")
		if err != nil {
			return err
		}
		clone = filepath.Join(tmp, "repo")
		if out, err := exec.Command("git", "clone", "-q", "--no-checkout", r.Source, clone).CombinedOutput(); err != nil {
			os.RemoveAll(tmp)
			return fmt.Errorf("clone %s: %v: %s", r.Source, err, strings.TrimSpace(string(out)))
		}
		clones[r.Source] = clone
	}
	head, err := git(clone, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	r.NewRef = strings.TrimSpace(string(head))
	old, err := treeFiles(clone, r.Ref, path)
	if err != nil {
		return fmt.Errorf("source_ref %s: %w", r.Ref, err)
	}
	cur, err := treeFiles(clone, r.NewRef, path)
	if err != nil {
		return err
	}
	if len(cur) == 0 {
		return fmt.Errorf("%s no longer exists upstream", path)
	}
	local, err := dirFiles(dir)
	if err != nil {
		return err
	}
	if !sameFiles(local, old) {
		r.Status = UpstreamLocalEdits
		r.Diff = "## local vs upstream@" + short(r.Ref) + "\n" + diffFiles(old, local) +
			"## upstream " + short(r.Ref) + " -> " + short(r.NewRef) + "\n" + diffFiles(old, cur)
		return nil
	}
	if sameFiles(old, cur) {
		r.Status, r.NewRef = UpstreamCurrent, ""
		return nil
	}
	r.Status = UpstreamUpdate
	r.Diff = diffFiles(old, cur)
	if !apply {
		return nil
	}
	for rel := range local {
		if err := os.Remove(filepath.Join(dir, rel)); err != nil {
			return err
		}
	}
	if err := writeFiles(dir, cur); err != nil {
		return err
	}
	return setMarkerField(dir, "source_ref", r.NewRef)
}

func git(dir string, args ...string) ([]byte, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// treeFiles returns path's files at ref, keyed by path relative to path.
func treeFiles(clone, ref, path string) (map[string][]byte, error) {
	ls, err := git(clone, "ls-tree", "-r", "--name-only", ref, "--", path+"/")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, f := range strings.Fields(string(ls)) {
		b, err := git(clone, "show", ref+":"+f)
		if err != nil {
			return nil, err
		}
		files[strings.TrimPrefix(f, path+"/")] = b
	}
	return files, nil
}

func dirFiles(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if localOnlyFiles[rel] {
			return nil
		}
		b, err := os.ReadFile(p)
		files[filepath.ToSlash(rel)] = b
		return err
	})
	return files, err
}

func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

func writeFiles(dir string, files map[string][]byte) error {
	for rel, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// diffFiles renders a unified diff from a to b via git diff --no-index.
func diffFiles(a, b map[string][]byte) string {
	tmp, err := os.MkdirTemp("", "ywai-diff-")
	if err != nil {
		return err.Error()
	}
	defer os.RemoveAll(tmp)
	ad, bd := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	os.MkdirAll(ad, 0o755)
	os.MkdirAll(bd, 0o755)
	if err := writeFiles(ad, a); err != nil {
		return err.Error()
	}
	if err := writeFiles(bd, b); err != nil {
		return err.Error()
	}
	// Exit status 1 just means "differences found".
	cmd := exec.Command("git", "diff", "--no-index", "--no-color", "a", "b")
	cmd.Dir = tmp
	out, _ := cmd.Output()
	return string(out)
}

func short(ref string) string {
	if len(ref) > 7 {
		return ref[:7]
	}
	return ref
}

// markerField reads "key: value" from dir's .ywai-extra marker.
func markerField(dir, key string) string {
	data, _ := os.ReadFile(filepath.Join(dir, extraSkillMarkerFile))
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func setMarkerField(dir, key, val string) error {
	p := filepath.Join(dir, extraSkillMarkerFile)
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), key+":") {
			lines[i] = key + ": " + val
		}
	}
	return os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
}
