package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
