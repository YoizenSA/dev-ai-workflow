package mcp

import "testing"

func TestAntigravityRemoteShape(t *testing.T) {
	got := BuildEntryShape("antigravity", CatalogEntry{Type: "remote", URL: "https://x"}, nil)
	if got["serverUrl"] != "https://x" || len(got) != 1 {
		t.Fatalf("shape = %v", got)
	}
	if !SupportsTarget("antigravity") || SupportsTarget("cursor") {
		t.Fatal("SupportsTarget wrong")
	}
}
