package main

import (
	"reflect"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// Picking an opt-in MCP adds it to the defaults; it does not replace them.
func TestPromptOptInMCPsStartsFromDefaults(t *testing.T) {
	old := config.OptInMCPs
	config.OptInMCPs = []string{"jam"}
	t.Cleanup(func() { config.OptInMCPs = old })
	cfg := &config.UserConfig{}
	promptOptInMCPs(cfg, func(id string) bool { return id == "jam" })
	want := append(append([]string(nil), config.DefaultMCPs...), "jam")
	if !reflect.DeepEqual(cfg.MCP, want) {
		t.Errorf("MCP = %v, want %v", cfg.MCP, want)
	}
}

func TestResolveTokenBankKeyWithoutURLUsesDefault(t *testing.T) {
	t.Setenv("YWAI_TOKENBANK_URL", "")
	t.Setenv("YWAI_TOKENBANK_KEY", "")
	url, key := resolveTokenBank("", "k", &config.UserConfig{})
	if url != DefaultTokenBankURL || key != "k" {
		t.Errorf("got %q %q, want default URL + k", url, key)
	}
	t.Setenv("YWAI_TOKENBANK_KEY", "envk")
	url, key = resolveTokenBank("", "", &config.UserConfig{})
	if url != DefaultTokenBankURL || key != "envk" {
		t.Errorf("env: got %q %q, want default URL + envk", url, key)
	}
}

// engram and trail are wired only while selected.
func TestYwaiWiredMCPsRespectSelection(t *testing.T) {
	t.Cleanup(func() { _ = config.SaveConfig(&config.UserConfig{}) })
	if err := config.SaveConfig(&config.UserConfig{MCP: []string{"context7"}}); err != nil {
		t.Fatal(err)
	}
	if mcpSelected("engram") || mcpSelected("trail") {
		t.Error("deselected engram/trail still wired")
	}
	if err := config.SaveConfig(&config.UserConfig{}); err != nil {
		t.Fatal(err)
	}
	if !mcpSelected("engram") || !mcpSelected("trail") {
		t.Error("default engram/trail not wired")
	}
}
