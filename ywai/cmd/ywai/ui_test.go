package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
)

// mcpCatalogRows is the UI's MCP table: every id exactly once, no matter how
// many groups it belongs to, with the most specific tier label.
func TestMCPCatalogRowsAreUniqueAndTipped(t *testing.T) {
	mcppkg.SetRemoteEntries(mcppkg.TokenBankFixture())
	rows := mcpCatalogRows(config.DefaultConfig())
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.ID] {
			t.Errorf("duplicated id %q in the catalog rows", r.ID)
		}
		seen[r.ID] = true
	}
	// Built-in servers plus the ones TokenBank serves, each once.
	if want := len(mcppkg.Catalog()) + len(mcppkg.TokenBankFixture()); len(rows) != want {
		t.Errorf("rows = %d, want %d", len(rows), want)
	}
	tier := map[string]string{}
	for _, r := range rows {
		tier[r.ID] = r.Tier
	}
	for _, id := range config.DefaultMCPs {
		if tier[id] != "default" {
			t.Errorf("tier[%s] = %q, want default", id, tier[id])
		}
	}
	for _, id := range config.OptInMCPs {
		if tier[id] != "setup option" {
			t.Errorf("tier[%s] = %q, want setup option", id, tier[id])
		}
	}
	// Served by TokenBank now (the fixture stands in for it).
	if tier["playwright"] != "tokenbank" {
		t.Errorf("tier[playwright] = %q, want tokenbank", tier["playwright"])
	}
}

// The UI changes credentials and agent configs: a page on another origin, or
// a DNS-rebound host name, must not be able to drive it.
func TestUIHandlerRejectsCrossSiteRequests(t *testing.T) {
	h := uiHandler(5768)
	cases := []struct {
		name, method, host, origin, ctype string
		want                              int
	}{
		{"foreign host", "GET", "evil.example:5768", "", "", http.StatusForbidden},
		{"wrong port", "GET", "localhost:9999", "", "", http.StatusForbidden},
		{"foreign origin", "PUT", "localhost:5768", "http://evil.example", "application/json", http.StatusForbidden},
		{"form post", "POST", "127.0.0.1:5768", "", "text/plain", http.StatusUnsupportedMediaType},
		{"same origin read", "GET", "localhost:5768", "http://localhost:5768", "", http.StatusOK},
		{"loopback read", "GET", "127.0.0.1:5768", "", "", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/", strings.NewReader("{}"))
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.ctype != "" {
				req.Header.Set("Content-Type", tc.ctype)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func isolateUIHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Chdir(home)
	return home
}

func uiDo(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "localhost:5768"
	if method != "GET" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	uiHandler(5768).ServeHTTP(rec, req)
	return rec
}

func TestUISkillSurfaceRemovesOnlyScannedDuplicates(t *testing.T) {
	home := isolateUIHome(t)
	var dirs []string
	for _, root := range []string{".agents/skills", ".claude/skills"} {
		d := filepath.Join(home, root, "dup")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("x"), 0o644)
		dirs = append(dirs, d)
	}
	rec := uiDo(t, "GET", "/api/skills/surface", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"duplicate"`) {
		t.Fatalf("surface = %d %s", rec.Code, rec.Body)
	}
	outside := t.TempDir()
	body, _ := json.Marshal(map[string]string{"path": outside})
	if rec := uiDo(t, "POST", "/api/skills/surface/remove", string(body)); rec.Code != 400 {
		t.Errorf("arbitrary path: %d", rec.Code)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("arbitrary path deleted")
	}
	body, _ = json.Marshal(map[string]string{"path": dirs[1]})
	if rec := uiDo(t, "POST", "/api/skills/surface/remove", string(body)); rec.Code != 200 {
		t.Fatalf("remove duplicate: %d %s", rec.Code, rec.Body)
	}
	body, _ = json.Marshal(map[string]string{"path": dirs[0]})
	if rec := uiDo(t, "POST", "/api/skills/surface/remove", string(body)); rec.Code != 400 {
		t.Errorf("last copy: %d", rec.Code)
	}
}

func TestUIDefaultModelPersistsAndWritesOpenCode(t *testing.T) {
	home := isolateUIHome(t)
	if rec := uiDo(t, "PUT", "/api/default-model", `{"model":"glm-5"}`); rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	cfg, _ := config.LoadConfig()
	if cfg.DefaultModel != "glm-5" {
		t.Errorf("config default_model = %q", cfg.DefaultModel)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	if !strings.Contains(string(data), `"opencode-admin/glm-5"`) {
		t.Errorf("opencode.json = %s", data)
	}
	if rec := uiDo(t, "PUT", "/api/default-model", `{"model":""}`); rec.Code != 400 {
		t.Errorf("empty model: %d", rec.Code)
	}
}

func TestUISkillStandardizeDryRunThenApply(t *testing.T) {
	home := isolateUIHome(t)
	var dirs []string
	for _, root := range []string{".agents/skills", ".claude/skills"} {
		d := filepath.Join(home, root, "dup")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("x"), 0o644)
		dirs = append(dirs, d)
	}
	rec := uiDo(t, "POST", "/api/skills/surface/standardize", `{"dry_run":true}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), dirs[1]) {
		t.Fatalf("dry run = %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(dirs[1]); err != nil {
		t.Fatal("dry run removed a copy")
	}
	if rec := uiDo(t, "POST", "/api/skills/surface/standardize", `{}`); rec.Code != 200 {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(dirs[1]); !os.IsNotExist(err) {
		t.Error("duplicate not removed")
	}
	if _, err := os.Stat(dirs[0]); err != nil {
		t.Error("kept copy removed")
	}
}

func TestUISkillSyncRejectsUntrustedContentType(t *testing.T) {
	isolateUIHome(t)
	req := httptest.NewRequest("PUT", "/api/skills", strings.NewReader("{}"))
	req.Host = "localhost:5768"
	rec := httptest.NewRecorder()
	uiHandler(5768).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("no content type = %d", rec.Code)
	}
}

func fakeUIAgents(t *testing.T) {
	t.Helper()
	old := detectAgentsForUI
	detectAgentsForUI = func() []agent.Agent { return []agent.Agent{{Name: "opencode"}} }
	t.Cleanup(func() { detectAgentsForUI = old })
}

// Enabling an MCP that needs a URL or credentials must collect them; secrets
// are stored in the agent config but only reported back as "set".
func TestUIMCPsCollectURLAndEnv(t *testing.T) {
	isolateUIHome(t)
	fakeUIAgents(t)
	// No public catalog entry needs a URL any more; a test-only one keeps the
	// URLRequired validation covered.
	old := loadTokenBankMCPs
	loadTokenBankMCPs = func(*config.UserConfig) {
		mcppkg.SetRemoteEntries(append(mcppkg.TokenBankFixture(), mcppkg.CatalogEntry{ID: "byo", Name: "BYO", Type: "remote", URLRequired: true}))
	}
	t.Cleanup(func() { loadTokenBankMCPs = old; mcppkg.SetRemoteEntries(mcppkg.TokenBankFixture()) })
	rec := uiDo(t, "PUT", "/api/mcps", `{"mcp":["byo"]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "URL") {
		t.Fatalf("byo without url = %d %s", rec.Code, rec.Body)
	}
	rec = uiDo(t, "PUT", "/api/mcps", `{"mcp":["postgres"]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "DATABASE_URL") {
		t.Fatalf("postgres without env = %d %s", rec.Code, rec.Body)
	}
	rec = uiDo(t, "PUT", "/api/mcps", `{"mcp":["byo","postgres"],"config":{"byo":{"url":"https://g.example/mcp"},"postgres":{"env":{"DATABASE_URL":"s3cret-dsn"}}}}`)
	if rec.Code != 200 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	// Empty secret = keep the stored one.
	rec = uiDo(t, "PUT", "/api/mcps", `{"mcp":["byo","postgres"],"config":{"postgres":{"env":{"DATABASE_URL":""}}}}`)
	if rec.Code != 200 {
		t.Fatalf("keep secret = %d %s", rec.Code, rec.Body)
	}
	rec = uiDo(t, "GET", "/api/mcps", "")
	body := rec.Body.String()
	if strings.Contains(body, "s3cret-dsn") {
		t.Fatal("GET leaked a secret value")
	}
	var rows []struct {
		ID          string `json:"id"`
		URLRequired bool   `json:"url_required"`
		URL         string `json:"url"`
		Env         []struct {
			Name   string `json:"name"`
			Secret bool   `json:"secret"`
			Set    bool   `json:"set"`
		} `json:"env"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		switch r.ID {
		case "postgres":
			if len(r.Env) != 1 || !r.Env[0].Secret || !r.Env[0].Set {
				t.Errorf("postgres row = %+v", r)
			}
		}
	}
}

func TestUIBrowseStatus(t *testing.T) {
	isolateUIHome(t)
	t.Setenv("PATH", t.TempDir())
	rec := uiDo(t, "GET", "/api/browse", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"installed":false`) {
		t.Fatalf("browse = %d %s", rec.Code, rec.Body)
	}
}

// Internal MCPs come from TokenBank at runtime (the public repo ships no
// internal URL): they show up tagged and always on; a save never probes them
// (setup/update install them) so being off VPN cannot fail it.
func TestUIMCPsIncludeTokenBankServers(t *testing.T) {
	isolateUIHome(t)
	fakeUIAgents(t)
	tb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"mcps":[{"id":"internal-x","name":"Internal X","description":"d","type":"remote","url":"http://127.0.0.1:1/mcp","tools":["a"]}]}`))
	}))
	defer tb.Close()
	cfg, _ := config.LoadConfig()
	cfg.TokenBankURL, cfg.TokenBankAPIKey = tb.URL, "k"
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	rec := uiDo(t, "GET", "/api/mcps", "")
	var rows []struct {
		ID       string `json:"id"`
		Source   string `json:"source"`
		Selected bool   `json:"selected"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rows)
	found := false
	for _, r := range rows {
		if r.ID == "internal-x" && r.Source == "tokenbank" && r.Selected {
			found = true
		}
	}
	if !found {
		t.Fatalf("no always-on tokenbank row in %s", rec.Body)
	}

	rec = uiDo(t, "PUT", "/api/mcps", `{"mcp":["internal-x"]}`)
	if rec.Code != 200 {
		t.Fatalf("off-VPN put = %d %s", rec.Code, rec.Body)
	}
	if cfg, _ := config.LoadConfig(); len(cfg.MCP) != 0 {
		t.Errorf("tokenbank id leaked into the UI selection: %v", cfg.MCP)
	}
}

// Grafana now comes from TokenBank under the same id the public catalog used
// to ship. A user's old blank/disabled entry must be overwritten cleanly.
func TestSyncTokenBankGrafanaOverwritesOldEntry(t *testing.T) {
	isolateUIHome(t)
	if _, err := mcppkg.WriteAgentConfig("opencode", "grafana", map[string]any{"type": "remote", "url": "", "enabled": false}); err != nil {
		t.Fatal(err)
	}
	stubTokenBankFetch(t, []tokenbank.InternalMCP{{ID: "grafana", Name: "Grafana", URL: "http://g/mcp"}})
	syncTokenBankMCPs(tbConfig(t), tbAgents, false)
	entry, _ := openCodeServers(t)["grafana"].(map[string]any)
	if entry["url"] != "http://g/mcp" || entry["enabled"] == false {
		t.Errorf("grafana entry = %v", entry)
	}
}

// Optional TokenBank MCPs are a normal choice: unselected until opted in, and
// a save stores the opt-in and installs/removes right away.
func TestUIMCPsOptionalTokenBankOptIn(t *testing.T) {
	isolateUIHome(t)
	fakeUIAgents(t)
	stubTokenBankFetch(t, []tokenbank.InternalMCP{
		{ID: "req", Name: "Req", URL: "http://req/mcp"},
		{ID: "opt", Name: "Opt", URL: "http://opt/mcp", Install: "optional"},
	})
	tbConfig(t)
	type row struct {
		ID       string `json:"id"`
		Selected bool   `json:"selected"`
		Optional bool   `json:"optional"`
	}
	get := func() map[string]row {
		var rows []row
		_ = json.Unmarshal(uiDo(t, "GET", "/api/mcps", "").Body.Bytes(), &rows)
		m := map[string]row{}
		for _, r := range rows {
			m[r.ID] = r
		}
		return m
	}
	m := get()
	if !m["req"].Selected || m["req"].Optional || m["opt"].Selected || !m["opt"].Optional {
		t.Fatalf("rows = %+v", m)
	}
	if rec := uiDo(t, "PUT", "/api/mcps", `{"mcp":["opt"]}`); rec.Code != 200 {
		t.Fatalf("opt in = %d %s", rec.Code, rec.Body)
	}
	if cfg, _ := config.LoadConfig(); !slices.Equal(cfg.TokenBankMCPsOptIn, []string{"opt"}) || len(cfg.MCP) != 0 {
		t.Errorf("optin = %v mcp = %v", cfg.TokenBankMCPsOptIn, cfg.MCP)
	}
	if !get()["opt"].Selected {
		t.Error("opted-in row not selected")
	}
	if _, ok := openCodeServers(t)["opt"]; !ok {
		t.Error("opt-in did not install")
	}
	if rec := uiDo(t, "PUT", "/api/mcps", `{"mcp":[]}`); rec.Code != 200 {
		t.Fatalf("opt out = %d %s", rec.Code, rec.Body)
	}
	if _, ok := openCodeServers(t)["opt"]; ok {
		t.Error("opt-out did not remove")
	}
}

func TestUITokenBankSkills(t *testing.T) {
	isolateUIHome(t)
	fakeUIAgents(t)
	const entry = `"id":"demo","collection":"team","install":"optional","version":1`
	tb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `{"ok":true,"skills":[{` + entry + `}]}`
		if r.URL.Path == "/api/setup/skills/demo" {
			body = `{"ok":true,"skill":{` + entry + `,"files":{"SKILL.md":"demo"}}}`
		}
		_, _ = w.Write([]byte(body))
	}))
	defer tb.Close()
	if err := config.SaveConfig(&config.UserConfig{TokenBankURL: tb.URL, TokenBankAPIKey: "test"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		code int
	}{{`{"optional":["unknown"]}`, 400}, {`{"optional":["demo"]}`, 200}} {
		if rec := uiDo(t, "PUT", "/api/skills", tc.body); rec.Code != tc.code {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	path := filepath.Join(config.AgentsSkillsDir(), "demo", "SKILL.md")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if rec := uiDo(t, "GET", "/api/skills", ""); !strings.Contains(rec.Body.String(), `"optional":["demo"]`) {
		t.Fatal(rec.Body)
	}
	if rec := uiDo(t, "PUT", "/api/skills", `{"optional":[]}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("still installed")
	}
}
