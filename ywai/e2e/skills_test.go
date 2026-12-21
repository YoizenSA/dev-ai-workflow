package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillsList(t *testing.T) {
	bin := buildBinary(t)
	if out, err := ywaiCommand(t, bin, "skills").CombinedOutput(); err == nil || strings.Contains(string(out), "angular") {
		t.Fatalf("unexpected public catalog: %s", out)
	}
	tb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/setup/skills" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected request")
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"skills":[{"id":"private-team","version":1,"install":"required"}]}`))
	}))
	defer tb.Close()
	dir := filepath.Join(sandboxHome(t), ".ywai")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("tokenbank_url: "+tb.URL+"\ntokenbank_api_key: test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out := runYwai(t, bin, "skills")
	if !strings.Contains(out, "private-team") || !strings.Contains(out, "Total: 1") || strings.Contains(out, "angular") {
		t.Fatalf("unexpected catalog: %s", out)
	}
}
