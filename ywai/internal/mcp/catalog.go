package mcp

import (
	"fmt"
	"net/http"
	"time"
)

// catalog.go — the canonical list of MCP servers ywai knows how to install.
//
// Each CatalogEntry pins what the install UI needs to render a row and
// what the runtime needs to launch the server. Edit this slice to add
// or remove servers; catalog_test.go pins IDs and length.

// CatalogEntry describes a single MCP server ywai can install.
//
//   - ID, Name, Description, Category, Icon, Popular drive the install UI row.
//   - Type is "local" (stdio subprocess) or "remote" (HTTP endpoint).
//   - For local entries: Command is the argv the runtime spawns, and
//     InstallCmd is the human-readable install line. URL is empty.
//   - For remote entries: URL is the HTTP(S) endpoint, Command is empty,
//     and InstallCmd is empty (there is nothing to install).
//   - RequiredEnv lists credentials / connection strings the install UI
//     must collect. Secret=true entries are counted as secrets by
//     MergeEnv.
//   - Tools is a scout-estimated list of tool names. The runtime re-probes
//     via DiscoverStdio / DiscoverHTTP and replaces this with the real one;
//     Tools is the fallback for offline / pre-install display.
//   - Docs points at the upstream project page.
type CatalogEntry struct {
	ID          string
	Name        string
	Description string
	Category    string
	Icon        string
	Popular     bool
	Type        string
	Command     []string
	URL         string
	InstallCmd  string
	RequiredEnv []EnvSpec
	Tools       []string
	Docs        string

	// URLRequired marks a remote entry whose endpoint is per-deployment: the
	// catalog ships no URL and the install UI must collect one. Installing
	// without it would write an entry that can never connect.
	URLRequired bool

	// Source is "tokenbank" for entries served by TokenBank at runtime
	// (internal servers kept out of this public repo); empty for catalog.
	Source string

	// DefaultDisabled: OpenCode v2 treats a missing enabled flag as on.
	// Set this so install writes enabled:false instead of omitting it.
	DefaultDisabled bool

	// OAuth fields for remote servers that need authentication.
	// AuthType is "oauth" when OAuth is required; empty otherwise.
	AuthType         string
	ClientID         string
	ClientSecret     string
	Scopes           []string
	AuthorizationURL string
	TokenURL         string

	// ClientAuth marks a remote entry whose authentication is run by the
	// agent client itself (standard MCP OAuth sign-in flow in the client),
	// not by ywai. ywai cannot obtain a token for these servers (no
	// client_id / no local PKCE flow), so Install skips both its OAuth
	// step and the probe (the endpoint answers 401 until the client signs
	// in). The tools list is the static fallback; the client discovers the
	// real tool set at runtime.
	ClientAuth bool
}

// catalog is the package-private backing slice. Callers must not mutate it.
// It holds only the servers ywai wires itself (engram, trail, browse); every
// other server is served by TokenBank, which decides who gets it.
var catalog = []CatalogEntry{
	{
		ID: "engram", Name: "Engram",
		Description: "Persistent memory for AI sessions: save, search, and recall past decisions",
		Category:    "memory", Icon: "🧠", Popular: true,
		Type: "local", Command: []string{"engram", "mcp"},
		InstallCmd: "go install github.com/Gentleman-Programming/engram/cmd/engram@latest",
		Tools:      []string{"mem_search", "mem_save", "mem_get", "mem_context"},
		Docs:       "https://github.com/Gentleman-Programming/engram",
	},
	{
		ID: "trail", Name: "Trail",
		Description: "Repo context graph: symbol lookup, call tracing, and file API over the indexed codebase",
		Category:    "memory", Icon: "🕸️",
		Type: "local", Command: []string{"trail", "mcp"},
		InstallCmd: "npm i -g @trailhq/trail-code",
		Tools:      []string{"trail_find_code", "trail_trace_calls", "trail_find_all", "trail_file_api", "trail_repo_map", "trail_check_freshness"},
		Docs:       "https://github.com/trailhq/Trail-Code",
	},
	{
		// Wired by `browse install` (ywai setup), not the catalog writer.
		ID: "browse", Name: "Browse",
		Description: "Drive your real browser (logins, tabs, extensions) from the agent",
		Category:    "testing", Icon: "🌐", Popular: true,
		Type: "local", Command: []string{"browse", "mcp"},
		InstallCmd: "npm install -g @opencode/browse",
		Tools:      []string{"execute", "status", "tabs"},
		Docs:       "https://opencode.ai/product/browse",
	},
}

// Catalog returns the canonical list of MCP servers ywai can install.
// Order matches the catalog var.
func Catalog() []CatalogEntry { return catalog }

// IsBuiltin reports whether id is in the static catalog shipped with ywai
// (as opposed to a server TokenBank serves).
func IsBuiltin(id string) bool {
	for _, e := range catalog {
		if e.ID == id {
			return true
		}
	}
	return false
}

// CatalogByID looks up a single catalog entry by its ID. The second
// return is true when the ID is known, false otherwise (in which case
// the returned entry is the zero-value CatalogEntry).
func CatalogByID(id string) (CatalogEntry, bool) {
	for _, e := range catalog {
		if e.ID == id {
			return e, true
		}
	}
	for _, e := range remoteEntries {
		if e.ID == id {
			return e, true
		}
	}
	return CatalogEntry{}, false
}

// remoteEntries are servers fetched from TokenBank; CatalogByID resolves
// them but Catalog() stays the static, public list.
var remoteEntries []CatalogEntry

// SetRemoteEntries replaces the TokenBank-served entries.
func SetRemoteEntries(es []CatalogEntry) { remoteEntries = es }

// RemoteEntries returns the TokenBank-served entries.
func RemoteEntries() []CatalogEntry { return remoteEntries }

// ProbeRemote checks a remote server answers at all (any HTTP status counts)
// so an off-VPN install fails with a plain message instead of a dead entry.
func ProbeRemote(e CatalogEntry) error {
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Get(e.URL)
	if err != nil {
		return fmt.Errorf("Couldn't reach %s. Are you on the VPN?", e.Name)
	}
	_ = resp.Body.Close()
	return nil
}
