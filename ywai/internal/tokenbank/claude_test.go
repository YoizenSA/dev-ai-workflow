package tokenbank

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func claudeTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	body := map[string]any{
		"object": "list",
		"data": []map[string]any{
			{"id": "gemini-embedding-2", "tool_call": false},
			{"id": "glm-5.3-flash", "name": "GLM-5.3-Flash", "tool_call": true, "attachment": true},
			{"id": "gpt-6-luna", "name": "GPT-6 Luna", "tool_call": true, "attachment": true},
			{"id": "kimi-k3.1-pro", "name": "Kimi K3.1 Pro", "tool_call": true, "attachment": true},
			{"id": "minimax-m3.1-flash-free", "name": "MiniMax M3.1 Flash Free", "tool_call": true},
			{"id": "qwen3-embedding-8b", "tool_call": false},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tb-test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readClaudeSettings(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPickClaudeModels(t *testing.T) {
	models := []ModelInfo{
		{ID: "text-embedding-3-small"},
		{ID: "glm-5.3-flash", ToolCalling: true},
		{ID: "grok-4.7", ToolCalling: true},
		{ID: "kimi-k3.1-pro", ToolCalling: true},
		{ID: "minimax-m3.1-flash-free", ToolCalling: true},
	}
	main, fast := PickClaudeModels(models)
	if main != "kimi-k3.1-pro" {
		t.Fatalf("main model = %q, want kimi-k3.1-pro", main)
	}
	if fast != "glm-5.3-flash" {
		t.Fatalf("fast model = %q, want glm-5.3-flash", fast)
	}
}

func TestPickClaudeModels_FallbackWhenNoProOrFlash(t *testing.T) {
	main, fast := PickClaudeModels([]ModelInfo{
		{ID: "alpha-mini", ToolCalling: true},
		{ID: "beta", ToolCalling: true},
	})
	if main != "beta" {
		t.Fatalf("main = %q, want beta (first non-mini/free/flash)", main)
	}
	if fast != "alpha-mini" {
		t.Fatalf("fast = %q, want alpha-mini", fast)
	}
}

func TestClaudeOriginStripsV1(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://tokenbank.example", "https://tokenbank.example"},
		{"https://tokenbank.example/", "https://tokenbank.example"},
		{"https://tokenbank.example/v1", "https://tokenbank.example"},
		{"https://tokenbank.example/v1/", "https://tokenbank.example"},
	} {
		if got := ClaudeOrigin(tc.in); got != tc.want {
			t.Errorf("ClaudeOrigin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestConfigureClaudeCodeWritesEnv(t *testing.T) {
	home := isolateOpenCodeConfig(t)
	settingsDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(`{
  "model": "opus",
  "permissions": {"defaultMode": "bypassPermissions"},
  "env": {"KEEP_ME": "1"}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := claudeTestServer(t)

	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatalf("ConfigureClaudeCode: %v", err)
	}
	root := readClaudeSettings(t, home)
	if root["model"] != "opus" {
		t.Errorf("model = %v, want preserved opus", root["model"])
	}
	env, _ := root["env"].(map[string]any)
	want := map[string]string{
		"KEEP_ME":                        "1",
		"ANTHROPIC_BASE_URL":             srv.URL,
		"ANTHROPIC_AUTH_TOKEN":           "tb-test-key",
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   "kimi-k3.1-pro",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "kimi-k3.1-pro",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  "glm-5.3-flash",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("env[%s] = %v, want %q", k, env[k], v)
		}
	}
}

func TestRemoveClaudeCodeRestoresPreviousEnv(t *testing.T) {
	home := isolateOpenCodeConfig(t)
	settingsDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(settingsDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{
  "model": "opus",
  "env": {
    "KEEP_ME": "1",
    "ANTHROPIC_BASE_URL": "https://old.example",
    "ANTHROPIC_AUTH_TOKEN": "old-token"
  }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := claudeTestServer(t)
	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatalf("ConfigureClaudeCode: %v", err)
	}
	// Re-running must keep the original backup, not snapshot ywai's own values.
	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatalf("ConfigureClaudeCode (second run): %v", err)
	}
	if err := RemoveClaudeCode(); err != nil {
		t.Fatalf("RemoveClaudeCode: %v", err)
	}
	root := readClaudeSettings(t, home)
	env, _ := root["env"].(map[string]any)
	if env["KEEP_ME"] != "1" {
		t.Errorf("KEEP_ME = %v, want 1", env["KEEP_ME"])
	}
	if env["ANTHROPIC_BASE_URL"] != "https://old.example" {
		t.Errorf("ANTHROPIC_BASE_URL = %v, want restored old value", env["ANTHROPIC_BASE_URL"])
	}
	if env["ANTHROPIC_AUTH_TOKEN"] != "old-token" {
		t.Errorf("ANTHROPIC_AUTH_TOKEN = %v, want restored old value", env["ANTHROPIC_AUTH_TOKEN"])
	}
	for _, k := range []string{"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL"} {
		if _, ok := env[k]; ok {
			t.Errorf("%s should be removed after restore, env=%v", k, env)
		}
	}
	if _, err := os.Stat(claudeBackupPathForTest(t)); !os.IsNotExist(err) {
		t.Errorf("backup file should be removed after restore")
	}
}

func TestRemoveClaudeCodeRemovesCreatedEnv(t *testing.T) {
	home := isolateOpenCodeConfig(t)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"opus"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := claudeTestServer(t)
	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveClaudeCode(); err != nil {
		t.Fatal(err)
	}
	root := readClaudeSettings(t, home)
	if _, ok := root["env"]; ok {
		t.Errorf("env should be removed when it did not exist before configure: %v", root)
	}
}

func claudeBackupPathForTest(t *testing.T) string {
	t.Helper()
	p, err := ClaudeBackupPath()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfigureClaudeCodeHonorsClaudeConfigDirAndMode(t *testing.T) {
	isolateOpenCodeConfig(t)
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	srv := claudeTestServer(t)
	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("settings.json not written under CLAUDE_CONFIG_DIR: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("settings.json mode = %o, want 600 (it holds the API key)", info.Mode().Perm())
	}
}

// A restored previous value must survive even when it equals the credentials
// ywai has stored: only keys ywai created (backup nil) are cleaned.
func TestRemoveClaudeCodeKeepsRestoredValuesMatchingCreds(t *testing.T) {
	home := isolateOpenCodeConfig(t)
	srv := claudeTestServer(t)
	if err := os.MkdirAll(filepath.Join(home, ".ywai"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ywai", "config.yaml"),
		[]byte("tokenbank_url: "+srv.URL+"\ntokenbank_api_key: tb-test-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"),
		[]byte(`{"env":{"ANTHROPIC_BASE_URL":"`+srv.URL+`","ANTHROPIC_AUTH_TOKEN":"tb-test-key"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureClaudeCode(srv.URL, "tb-test-key"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveClaudeCode(); err != nil {
		t.Fatal(err)
	}
	env, _ := readClaudeSettings(t, home)["env"].(map[string]any)
	if env["ANTHROPIC_BASE_URL"] != srv.URL || env["ANTHROPIC_AUTH_TOKEN"] != "tb-test-key" {
		t.Errorf("restored values were cleaned: %v", env)
	}
	if _, ok := env["ANTHROPIC_DEFAULT_OPUS_MODEL"]; ok {
		t.Errorf("created key survived: %v", env)
	}
}
