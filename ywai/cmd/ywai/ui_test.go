package main

import (
	"testing"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
)

// mcpCatalogRows is the UI's MCP table: every id exactly once, no matter how
// many groups it belongs to, with the most specific tier label.
func TestMCPCatalogRowsAreUniqueAndTipped(t *testing.T) {
	rows := mcpCatalogRows(config.DefaultConfig())
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.ID] {
			t.Errorf("duplicated id %q in the catalog rows", r.ID)
		}
		seen[r.ID] = true
	}
	if len(rows) != 14 {
		t.Errorf("rows = %d, want 14 (the catalog is the single source)", len(rows))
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
	if tier["playwright"] != "opt-in" {
		t.Errorf("tier[playwright] = %q, want opt-in", tier["playwright"])
	}
}
