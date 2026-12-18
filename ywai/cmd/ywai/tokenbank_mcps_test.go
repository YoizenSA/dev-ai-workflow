package main

import (
	"slices"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
)

func stubTokenBankFetch(t *testing.T, list []tokenbank.InternalMCP) {
	t.Helper()
	old := fetchTokenBankMCPs
	fetchTokenBankMCPs = func(string, string) []tokenbank.InternalMCP { return list }
	t.Cleanup(func() { fetchTokenBankMCPs = old; mcppkg.SetRemoteEntries(nil) })
}

func tbConfig(t *testing.T, managed ...string) *config.UserConfig {
	t.Helper()
	cfg, _ := config.LoadConfig()
	cfg.TokenBankURL, cfg.TokenBankAPIKey, cfg.TokenBankMCPs = "http://tb", "k", managed
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func openCodeServers(t *testing.T) map[string]any {
	t.Helper()
	section, err := mcppkg.ReadAgentConfig("opencode")
	if err != nil {
		t.Fatal(err)
	}
	return mcppkg.CollectOpenCodeServers(section)
}

var tbAgents = []agent.Agent{{Name: "opencode"}}

func TestSyncTokenBankMCPsInstallsEveryServedEntry(t *testing.T) {
	isolateUIHome(t)
	stubTokenBankFetch(t, []tokenbank.InternalMCP{
		{ID: "a", Name: "A", URL: "http://a/mcp"},
		{ID: "b", Name: "B", URL: "http://b/mcp"},
	})
	syncTokenBankMCPs(tbConfig(t), tbAgents, false)
	s := openCodeServers(t)
	for _, id := range []string{"a", "b"} {
		e, _ := s[id].(map[string]any)
		if e["url"] != "http://"+id+"/mcp" {
			t.Errorf("%s entry = %v", id, e)
		}
	}
	cfg, _ := config.LoadConfig()
	if len(cfg.TokenBankMCPs) != 2 {
		t.Errorf("managed = %v", cfg.TokenBankMCPs)
	}
}

func TestSyncTokenBankMCPsRemovesDroppedManagedEntry(t *testing.T) {
	isolateUIHome(t)
	if _, err := mcppkg.WriteAgentConfig("opencode", "old", map[string]any{"type": "remote", "url": "http://old"}); err != nil {
		t.Fatal(err)
	}
	stubTokenBankFetch(t, []tokenbank.InternalMCP{{ID: "a", Name: "A", URL: "http://a/mcp"}})
	syncTokenBankMCPs(tbConfig(t, "old"), tbAgents, false)
	if _, ok := openCodeServers(t)["old"]; ok {
		t.Error("dropped managed entry still present")
	}
	cfg, _ := config.LoadConfig()
	if len(cfg.TokenBankMCPs) != 1 || cfg.TokenBankMCPs[0] != "a" {
		t.Errorf("managed = %v", cfg.TokenBankMCPs)
	}
}

func TestSyncTokenBankMCPsKeepsUnmanagedUserEntry(t *testing.T) {
	isolateUIHome(t)
	if _, err := mcppkg.WriteAgentConfig("opencode", "mine", map[string]any{"type": "remote", "url": "http://mine"}); err != nil {
		t.Fatal(err)
	}
	stubTokenBankFetch(t, []tokenbank.InternalMCP{{ID: "a", Name: "A", URL: "http://a/mcp"}})
	syncTokenBankMCPs(tbConfig(t), tbAgents, false)
	if _, ok := openCodeServers(t)["mine"]; !ok {
		t.Error("user entry removed")
	}
}

func TestSyncTokenBankMCPsFetchFailureIsNoop(t *testing.T) {
	isolateUIHome(t)
	if _, err := mcppkg.WriteAgentConfig("opencode", "old", map[string]any{"type": "remote", "url": "http://old"}); err != nil {
		t.Fatal(err)
	}
	stubTokenBankFetch(t, nil)
	syncTokenBankMCPs(tbConfig(t, "old"), tbAgents, false)
	if _, ok := openCodeServers(t)["old"]; !ok {
		t.Error("fetch failure removed a managed entry")
	}
	cfg, _ := config.LoadConfig()
	if len(cfg.TokenBankMCPs) != 1 {
		t.Errorf("managed = %v", cfg.TokenBankMCPs)
	}
}

func TestSyncTokenBankMCPsOptionalNeedsOptIn(t *testing.T) {
	isolateUIHome(t)
	stubTokenBankFetch(t, []tokenbank.InternalMCP{
		{ID: "req", URL: "http://req/mcp", Install: "required"},
		{ID: "legacy", URL: "http://legacy/mcp"}, // missing field = required
		{ID: "opt", URL: "http://opt/mcp", Install: "optional"},
	})
	cfg := tbConfig(t)
	syncTokenBankMCPs(cfg, tbAgents, false)
	s := openCodeServers(t)
	for _, id := range []string{"req", "legacy"} {
		if _, ok := s[id]; !ok {
			t.Errorf("required %s not installed", id)
		}
	}
	if _, ok := s["opt"]; ok {
		t.Error("optional installed without opt-in")
	}
	cfg.TokenBankMCPsOptIn = []string{"opt"}
	syncTokenBankMCPs(cfg, tbAgents, false)
	if _, ok := openCodeServers(t)["opt"]; !ok {
		t.Error("opted-in optional not installed")
	}
	cfg.TokenBankMCPsOptIn = nil
	syncTokenBankMCPs(cfg, tbAgents, false)
	if _, ok := openCodeServers(t)["opt"]; ok {
		t.Error("opt-out did not remove managed optional")
	}
}

func TestSyncTokenBankMCPsRequiredToOptionalRemoves(t *testing.T) {
	isolateUIHome(t)
	stubTokenBankFetch(t, []tokenbank.InternalMCP{{ID: "x", URL: "http://x/mcp"}})
	cfg := tbConfig(t)
	syncTokenBankMCPs(cfg, tbAgents, false)
	stubTokenBankFetch(t, []tokenbank.InternalMCP{{ID: "x", URL: "http://x/mcp", Install: "optional"}})
	syncTokenBankMCPs(cfg, tbAgents, false)
	if _, ok := openCodeServers(t)["x"]; ok {
		t.Error("required->optional entry kept without opt-in")
	}
	if len(cfg.TokenBankMCPs) != 0 {
		t.Errorf("managed = %v", cfg.TokenBankMCPs)
	}
}

func TestTokenBankMCPKeysIncludeInstallMode(t *testing.T) {
	a := tokenBankMCPKeys([]tokenbank.InternalMCP{{ID: "x", URL: "u"}})
	b := tokenBankMCPKeys([]tokenbank.InternalMCP{{ID: "x", URL: "u", Install: "optional"}})
	if slices.Equal(a, b) {
		t.Errorf("install mode change not detected: %v", a)
	}
}
