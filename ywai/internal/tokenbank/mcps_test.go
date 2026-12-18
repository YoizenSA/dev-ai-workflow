package tokenbank

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchMCPsReturnsEntries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/setup/mcps" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"mcps":[{"id":"x","name":"X","description":"d","type":"remote","url":"https://x.test/mcp","tools":["a"]}]}`))
	}))
	defer srv.Close()
	got := FetchMCPs(srv.URL, "k")
	if len(got) != 1 || got[0].ID != "x" || got[0].URL != "https://x.test/mcp" || got[0].Tools[0] != "a" {
		t.Fatalf("got %+v", got)
	}
}

func TestFetchMCPsOldTokenBankOrOfflineIsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	if got := FetchMCPs(url, "k"); len(got) != 0 {
		t.Fatalf("404: got %+v", got)
	}
	srv.Close()
	if got := FetchMCPs(url, "k"); len(got) != 0 {
		t.Fatalf("offline: got %+v", got)
	}
}
