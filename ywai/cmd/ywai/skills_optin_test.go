package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

func TestSetSkillOptInAddsOnlyOptionalSkills(t *testing.T) {
	isolateUIHome(t)
	old := detectAgentsForUI
	detectAgentsForUI = func() []agent.Agent { return nil }
	t.Cleanup(func() { detectAgentsForUI = old })
	tb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"skills":[{"id":"conv","version":1,"install":"optional"},{"id":"ado","version":1,"install":"required"}]}`))
	}))
	defer tb.Close()
	cfg, _ := config.LoadConfig()
	cfg.TokenBankURL, cfg.TokenBankAPIKey = tb.URL, "k"
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := setSkillOptIn([]string{"conv", "ado"}, true); err != nil {
		t.Fatal(err)
	}
	cfg, _ = config.LoadConfig()
	if !slices.Equal(cfg.TokenBankSkillsOptIn, []string{"conv"}) {
		t.Fatalf("opt-in = %v, want [conv]", cfg.TokenBankSkillsOptIn)
	}
	if err := setSkillOptIn([]string{"nope"}, true); err == nil || !strings.Contains(err.Error(), "optional: conv") {
		t.Fatalf("unknown skill error = %v", err)
	}
	if err := setSkillOptIn([]string{"conv"}, false); err != nil {
		t.Fatal(err)
	}
	cfg, _ = config.LoadConfig()
	if len(cfg.TokenBankSkillsOptIn) != 0 {
		t.Fatalf("after remove = %v", cfg.TokenBankSkillsOptIn)
	}
}
