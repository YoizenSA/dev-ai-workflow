package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
)

// A TokenBank entry can only start a local server through a package runner,
// with plain arguments: a compromised panel must not run arbitrary commands.
func TestTokenBankEntryRefusesUnsafeLocalCommands(t *testing.T) {
	for _, cmd := range [][]string{nil, {"bash", "-c", "x"}, {"npx", "a;rm"}, {"/usr/bin/npx", "x"}, {"npx", "$(id)"}} {
		if _, err := tokenBankEntry(tokenbank.InternalMCP{ID: "x", Type: "local", Command: cmd}); err == nil {
			t.Errorf("command %q accepted", cmd)
		}
	}
	e, err := tokenBankEntry(tokenbank.InternalMCP{ID: "pg", Type: "local", Command: []string{"npx", "-y", "@modelcontextprotocol/server-postgres"},
		Env: []tokenbank.MCPEnv{{Name: "DATABASE_URL", Required: true, Secret: true}}})
	if err != nil || e.Type != "local" || len(e.RequiredEnv) != 1 || !e.RequiredEnv[0].Secret {
		t.Fatalf("valid local entry = %+v, %v", e, err)
	}
	if _, err := tokenBankEntry(tokenbank.InternalMCP{ID: "r", Type: "remote"}); err == nil || !strings.Contains(err.Error(), "url") {
		t.Errorf("remote without url accepted: %v", err)
	}
}

// A server that used to be a built-in selection and is now optional in
// TokenBank becomes a TokenBank opt-in, so the user keeps it.
func TestMigrateLegacyMCPSelectionKeepsUserChoices(t *testing.T) {
	cfg := &config.UserConfig{MCP: []string{"engram", "jam", "context7"}}
	served := []tokenbank.InternalMCP{{ID: "jam", Install: "optional"}, {ID: "context7", Install: "required"}}
	optIn := map[string]bool{}
	migrateLegacyMCPSelection(cfg, served, optIn)
	if !slices.Equal(cfg.MCP, []string{"engram"}) {
		t.Errorf("MCP = %v, want [engram]", cfg.MCP)
	}
	if !slices.Equal(cfg.TokenBankMCPsOptIn, []string{"jam"}) || !optIn["jam"] {
		t.Errorf("opt-in = %v, want [jam]", cfg.TokenBankMCPsOptIn)
	}
}

func TestBuiltinPolicyOnlyTakesShippedServers(t *testing.T) {
	got := builtinPolicy([]tokenbank.InternalMCP{
		{ID: "engram", Type: "builtin", Install: "off"},
		{ID: "trail", Type: "builtin", Install: "optional"},
		{ID: "jam", Type: "builtin", Install: "required"},
		{ID: "browse", Type: "local", Install: "off"},
		{ID: "browse", Type: "builtin", Install: "weird"},
	})
	want := map[string]string{"engram": "off", "trail": "optional"}
	if !maps.Equal(got, want) {
		t.Fatalf("policy = %v, want %v", got, want)
	}
}

func TestInstalledMCPAppliesBuiltinPolicy(t *testing.T) {
	cases := []struct {
		name   string
		mcp    []string
		policy map[string]string
		want   []string
	}{
		{"no policy keeps defaults", nil, nil, []string{"engram", "trail", "browse"}},
		{"off drops", nil, map[string]string{"browse": "off"}, []string{"engram", "trail"}},
		{"optional skips defaults", nil, map[string]string{"trail": "optional"}, []string{"engram", "browse"}},
		{"optional keeps explicit choice", []string{"trail"}, map[string]string{"trail": "optional"}, []string{"trail"}},
		{"required adds", []string{}, map[string]string{"engram": "required"}, []string{"engram"}},
	}
	for _, c := range cases {
		cfg := &config.UserConfig{MCP: c.mcp, BuiltinMCPPolicy: c.policy}
		if got := cfg.InstalledMCP(); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUIRowsFollowBuiltinPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := &config.UserConfig{BuiltinMCPPolicy: map[string]string{"engram": "required", "trail": "off", "browse": "optional"}}
	rows := map[string]mcpRow{}
	for _, r := range mcpCatalogRows(cfg) {
		rows[r.ID] = r
	}
	if _, ok := rows["trail"]; ok {
		t.Error("trail is off but listed")
	}
	if r := rows["engram"]; r.Source != "tokenbank" || r.Optional || !r.Selected {
		t.Errorf("engram = %+v, want locked on", r)
	}
	if r := rows["browse"]; r.Source != "tokenbank" || !r.Optional || r.Selected {
		t.Errorf("browse = %+v, want optional and not chosen", r)
	}
}
