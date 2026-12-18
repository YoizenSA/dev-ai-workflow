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
var catalog = []CatalogEntry{
	{
		ID: "context7", Name: "Context7",
		Description: "Up-to-date library documentation and code context",
		Category:    "docs", Icon: "📚", Popular: true,
		Type: "remote", URL: "https://mcp.context7.com/mcp",
		Tools: []string{"get-library-docs", "resolve-library-id", "search"},
		Docs:  "https://context7.com",
	},
	{
		ID: "microsoft-learn", Name: "Microsoft Learn",
		Description: "Microsoft official documentation, API refs, and code samples",
		Category:    "docs", Icon: "📘", Popular: true,
		Type: "remote", URL: "https://learn.microsoft.com/api/mcp",
		Tools: []string{"microsoft_docs_search", "microsoft_docs_fetch", "microsoft_code_sample_search"},
		Docs:  "https://learn.microsoft.com",
	},
	{
		ID: "meta-devtools", Name: "Meta Developer Tools",
		Description: "Manage Meta apps, webhooks, compliance, app status, and search developer docs",
		Category:    "devtools", Icon: "🟦",
		Type: "remote", URL: "https://mcp.facebook.com/devtools",
		ClientAuth: true,
		Tools:      []string{"devtools_discovery", "devtools_app_list", "devtools_app", "devtools_webhook_manage", "devtools_webhook_test", "devtools_api_changelog"},
		Docs:       "https://developers.facebook.com/documentation/mcp/devtools-mcp",
	},
	{
		ID: "chrome-devtools", Name: "Chrome DevTools",
		Description: "Drive a real Chrome browser: navigate, click, screenshot, evaluate",
		Category:    "testing", Icon: "🧪", Popular: true,
		// Google's server, published unscoped. The scoped @anthropic-ai/ name
		// this used to point at does not exist on npm, so every install of it
		// produced a server that failed to spawn.
		Type: "local", Command: []string{"npx", "-y", "chrome-devtools-mcp@latest"},
		InstallCmd: "npx -y chrome-devtools-mcp@latest",
		Tools:      []string{"navigate_page", "click", "fill_form", "wait_for", "take_snapshot", "take_screenshot", "evaluate_script", "list_console_messages", "list_network_requests"},
		Docs:       "https://github.com/ChromeDevTools/chrome-devtools-mcp",
	},
	{
		ID: "grafana", Name: "Grafana",
		Description: "Query Loki logs, Prometheus metrics and dashboards from your Grafana",
		Category:    "observability", Icon: "📈", Popular: true,
		// No URL: a Grafana MCP lives on your own network, so there is no
		// default worth shipping and a real hostname has no business in a
		// public repo. URLRequired makes the install UI ask for it.
		Type: "remote", URLRequired: true,
		Tools: []string{"query_loki_logs", "query_prometheus", "list_datasources", "search_dashboards", "get_panel_image"},
		Docs:  "https://github.com/grafana/mcp-grafana",
	},
	{
		// Opt-in (Q5). It left the catalog on 2026-09-12 as a niche SaaS
		// integration; it is back because setup offers it explicitly.
		ID: "jam", Name: "Jam",
		Description: "Capture browser bugs, console errors, and network requests",
		Category:    "testing", Icon: "🐛",
		Type: "remote", URL: "https://mcp.jam.dev/mcp",
		Tools: []string{"get_bug", "list_bugs", "create_bug", "search_bugs"},
		Docs:  "https://jam.dev",
	},
	{
		ID: "playwright", Name: "Playwright",
		Description: "Cross-browser end-to-end testing via Playwright",
		Category:    "testing", Icon: "🎭", Popular: true,
		Type: "local", Command: []string{"npx", "-y", "@playwright/mcp@latest"},
		InstallCmd: "npx -y @playwright/mcp@latest",
		Tools:      []string{"browser_navigate", "browser_snapshot", "browser_click", "browser_screenshot"},
		Docs:       "https://github.com/microsoft/playwright-mcp",
	},
	{
		ID: "github", Name: "GitHub",
		Description: "Read and write GitHub repos, issues, and PRs",
		Category:    "vcs", Icon: "🐙", Popular: true,
		// GitHub's official remote server. The archived npm package
		// @modelcontextprotocol/server-github this replaced is unmaintained;
		// the remote is the supported path. Authentication is the standard
		// MCP OAuth sign-in driven by the agent client, so Install skips the
		// probe (the endpoint answers 401 until the user signs in).
		Type: "remote", URL: "https://api.githubcopilot.com/mcp/",
		ClientAuth: true,
		Tools:      []string{"get_me", "list_issues", "create_issue", "create_pull_request", "search_repositories", "get_file_contents"},
		Docs:       "https://github.com/github/github-mcp-server",
	},
	{
		ID: "postgres", Name: "PostgreSQL",
		Description: "Query and inspect PostgreSQL databases",
		Category:    "database", Icon: "🐘",
		Type: "local", Command: []string{"npx", "-y", "@modelcontextprotocol/server-postgres"},
		InstallCmd: "npx -y @modelcontextprotocol/server-postgres",
		RequiredEnv: []EnvSpec{{
			Name:        "DATABASE_URL",
			Description: "PostgreSQL connection string, e.g. postgres://user:pass@host:5432/db",
			Required:    true,
			Secret:      true,
		}},
		Tools: []string{"query", "list_tables", "describe_table", "list_schemas"},
		Docs:  "https://github.com/modelcontextprotocol/servers",
	},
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
	{
		ID: "brave-search", Name: "Brave Search",
		Description: "Web search via Brave Search API",
		Category:    "search", Icon: "🔍", Popular: true,
		Type: "local", Command: []string{"npx", "-y", "@modelcontextprotocol/server-brave-search"},
		InstallCmd: "npx -y @modelcontextprotocol/server-brave-search",
		RequiredEnv: []EnvSpec{{
			Name:        "BRAVE_API_KEY",
			Description: "API key from https://brave.com/search/api/",
			Required:    true,
			Secret:      true,
		}},
		Tools: []string{"brave_web_search", "brave_local_search"},
		Docs:  "https://github.com/modelcontextprotocol/servers/tree/main/src/brave-search",
	},
	{
		ID: "mysql", Name: "MySQL",
		Description: "Query MySQL databases (read-oriented MCP server)",
		Category:    "database", Icon: "🐬", Popular: true,
		Type: "local", Command: []string{"npx", "-y", "mcp-server-mysql@latest"},
		InstallCmd: "npx -y mcp-server-mysql@latest",
		RequiredEnv: []EnvSpec{
			{
				Name:        "MYSQL_HOST",
				Description: "MySQL host (e.g. 127.0.0.1)",
				Required:    true,
				Secret:      false,
			},
			{
				Name:        "MYSQL_PORT",
				Description: "MySQL port (default 3306)",
				Required:    false,
				Secret:      false,
			},
			{
				Name:        "MYSQL_USER",
				Description: "MySQL username",
				Required:    true,
				Secret:      false,
			},
			{
				Name:        "MYSQL_PASS",
				Description: "MySQL password",
				Required:    true,
				Secret:      true,
			},
			{
				Name:        "MYSQL_DB",
				Description: "Database name",
				Required:    true,
				Secret:      false,
			},
		},
		Tools: []string{"mysql_query", "list_tables", "describe_table"},
		Docs:  "https://www.npmjs.com/package/mcp-server-mysql",
	},
	{
		ID: "codemod", Name: "Codemod",
		Description: "Large-scale code migrations and AST-based codemods via the Codemod CLI",
		Category:    "devtools", Icon: "♻️",
		DefaultDisabled: true,
		Type:            "local", Command: []string{"npx", "-y", "codemod", "mcp"},
		InstallCmd: "npm i -g codemod",
		Tools:      []string{"codemod_run", "codemod_search", "codemod_status"},
		Docs:       "https://docs.codemod.com",
	},
}

// Catalog returns the canonical list of MCP servers ywai can install.
// Order matches the catalog var.
func Catalog() []CatalogEntry { return catalog }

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
