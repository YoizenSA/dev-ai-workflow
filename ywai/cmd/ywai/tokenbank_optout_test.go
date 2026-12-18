package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
)

func fakeTokenBank(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{
			{"id": "kimi-pro", "tool_call": true}, {"id": "glm-flash", "tool_call": true},
		}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// claudeOptedIn writes a pre-ywai Claude env, then opts it into TokenBank.
func claudeOptedIn(t *testing.T, url string) string {
	t.Helper()
	settings := config.ClaudeSettingsPath()
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://old.example"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tokenbank.ConfigureClaudeCode(url, "k"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(settings) })
	return settings
}

func claudeBaseURL(t *testing.T, settings string) any {
	t.Helper()
	root, err := config.ReadJSONC(settings)
	if err != nil {
		t.Fatal(err)
	}
	env, _ := root["env"].(map[string]any)
	return env["ANTHROPIC_BASE_URL"]
}

// Opting out with credentials still stored must restore Claude's env.
func TestConfigureTokenBankProvidersOptOutRestoresClaude(t *testing.T) {
	srv := fakeTokenBank(t)
	settings := claudeOptedIn(t, srv.URL)
	_ = configureTokenBankProviders(&config.UserConfig{TokenBankURL: srv.URL, TokenBankAPIKey: "k"})
	if got := claudeBaseURL(t, settings); got != "https://old.example" {
		t.Errorf("ANTHROPIC_BASE_URL = %v, want restored https://old.example", got)
	}
}

// Uninstall restores whenever ywai's backup exists, whatever the flag says.
func TestUninstallRestoresClaudeFromBackup(t *testing.T) {
	srv := fakeTokenBank(t)
	settings := claudeOptedIn(t, srv.URL)
	restoreClaudeTokenBank(false)
	if got := claudeBaseURL(t, settings); got != "https://old.example" {
		t.Errorf("ANTHROPIC_BASE_URL = %v, want restored https://old.example", got)
	}
}
