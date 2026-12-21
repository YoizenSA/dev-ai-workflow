package skills

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTokenBankDistribution(t *testing.T) {
	root := t.TempDir()
	item := `"id":"demo","version":1,"install":"required","description":"test","collection":"team"`
	list := `{"ok":true,"skills":[{` + item + `},{"id":"other","version":1,"install":"optional"}]}`
	files := `"files":{"SKILL.md":"original"},"binary_files":{"bin/run":"AAE="},"executables":["bin/run"]`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Error("auth")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/setup/skills":
			fmt.Fprint(w, list)
		case "/api/setup/skills/demo":
			fmt.Fprintf(w, `{"ok":true,"skill":{%s,%s}}`, item, files)
		default:
			t.Errorf("unexpected download: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	sync := func() error { _, err := SyncTokenBank(s.URL, "key", nil, []string{root}, ""); return err }
	path := filepath.Join(root, "demo", "SKILL.md")
	for _, unsafe := range []string{"../escape", "/abs", "a\\b", "a/../b", ".ywai-tokenbank.json"} {
		old := files
		files = fmt.Sprintf(`"files":{"SKILL.md":"test",%q:"unsafe"}`, unsafe)
		if sync() == nil {
			t.Errorf("accepted %s", unsafe)
		}
		files = old
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	read := func(p, want string) {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil || string(b) != want {
			t.Fatalf("%s: %q %v", p, b, e)
		}
	}
	read(path, "original")
	read(filepath.Join(root, "demo", "bin", "run"), "\x00\x01")
	valid := list
	for _, bad := range []string{`{}`, `{"ok":true,"skills":null}`, `{"ok":true,"skills":[]}bad`, `{"ok":true,"skills":[{"id":"../escape","install":"required","version":1}]}`} {
		list = bad
		if sync() == nil {
			t.Fatal("accepted malformed feed")
		}
		read(path, "original")
	}
	list = `{"ok":true,"skills":[]}`
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("not revoked")
	}
	list = valid
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	list = `{"ok":true,"skills":[]}`
	_ = sync()
	read(path, "mine")
	s.Close()
	if sync() == nil {
		t.Error("offline")
	}
	read(path, "mine")
}

func TestTokenBankBundleRejectsNonPortableFiles(t *testing.T) {
	for _, name := range []string{".git/config", "bin/run.", "foo .txt", "skill.md", "bin/CON.txt", "a/.env"} {
		b := bundle{Files: map[string]string{"SKILL.md": "ok", name: "unsafe"}}
		if b.unpack(t.TempDir()) == nil {
			t.Errorf("allowed %q", name)
		}
	}
}

func TestTokenBankRejectsLinksAndPreservesEdits(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "demo")); err != nil {
		t.Skip(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/setup/skills" {
			t.Error("download despite link")
		}
		_, _ = w.Write([]byte(`{"ok":true,"skills":[{"id":"demo","version":1,"install":"required"}]}`))
	}))
	defer s.Close()
	for _, p := range []string{root, filepath.Join(root, "demo", "sub")} {
		if _, err := SyncTokenBank(s.URL, "key", nil, []string{p}, ""); err == nil {
			t.Error("accepted link")
		}
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("link target changed: %v", err)
	}
}

func TestLegacySkillRequiresProof(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".agents", "skills", "demo")
	seed := filepath.Join(home, ".ywai", "skills", "demo")
	for _, p := range []string{dir, seed} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"SKILL.md", extraSkillMarkerFile} {
			if err := os.WriteFile(filepath.Join(p, n), []byte(n), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, ok := managed(dir); !ok {
		t.Fatal("exact legacy copy not recognized")
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("older release"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := managed(dir); !ok {
		t.Fatal("legacy copy from an older release not recognized")
	}
	if err := os.WriteFile(filepath.Join(dir, extraSkillMarkerFile), []byte("mine"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := managed(dir); ok {
		t.Fatal("edited legacy copy claimed")
	}
}
