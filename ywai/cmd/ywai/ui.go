package main

import (
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"sort"
	"strings"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/tokenbank"
)

// runUIServer starts the minimal ywai web UI in the foreground and opens the
// browser. Q2 scope: TokenBank key, MCP selection, skills — nothing else.
func runUIServer(port int) error {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	url := fmt.Sprintf("http://localhost:%d", port)
	fmt.Printf("ywai UI running at %s (Ctrl+C to stop)\n", url)
	if isInteractiveTerminal() {
		openBrowser(url)
	}

	return http.Serve(ln, uiHandler(port))
}

// uiHandler routes the UI and rejects anything a foreign page could send:
// a Host other than localhost/127.0.0.1 on our port (DNS rebinding), a
// foreign Origin (CSRF), and writes that are not application/json (a plain
// HTML form cannot send that content type).
func uiHandler(port int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleUIIndex)
	mux.HandleFunc("/api/config", handleUIConfig)
	mux.HandleFunc("/api/mcps", handleUIMCPs)
	mux.HandleFunc("/api/skills", handleUISkills)

	hosts := map[string]bool{
		fmt.Sprintf("localhost:%d", port): true,
		fmt.Sprintf("127.0.0.1:%d", port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !hosts[strings.TrimPrefix(o, "http://")] {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if ct != "application/json" {
				http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// uiHTML is the whole client: three panels, fetch calls, zero build step.
const uiHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ywai</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, sans-serif; }
  body { max-width: 760px; margin: 2rem auto; padding: 0 1rem; line-height: 1.5; }
  h1 { font-size: 1.4rem; } h2 { font-size: 1.1rem; margin-top: 2rem; }
  label { display: block; margin: .6rem 0 .2rem; font-weight: 600; }
  input[type=text], input[type=password] { width: 100%; padding: .45rem .6rem; }
  .row { display: flex; gap: .5rem; align-items: center; margin: .35rem 0; }
  button { padding: .5rem .9rem; cursor: pointer; }
  .ok { color: #1a7f37; } .err { color: #c0392b; }
  ul.skills { columns: 3; margin: .4rem 0; padding-left: 1.2rem; }
  .muted { opacity: .65; font-size: .9em; }
</style>
</head>
<body>
<h1>ywai</h1>

<h2>TokenBank</h2>
<form id="cfg">
  <label for="url">URL</label>
  <input type="text" id="url" placeholder="https://tokenbank.local.ysocial.net">
  <label for="key">API key (leave empty to keep the stored one)</label>
  <input type="password" id="key" autocomplete="off">
  <div class="row"><input type="checkbox" id="claude"> <label for="claude" style="font-weight:400;margin:0">Use TokenBank for Claude Code too (replaces your Claude login)</label></div>
  <button type="submit">Save</button>
  <span id="cfgmsg" class="muted"></span>
</form>

<h2>MCP servers</h2>
<div id="mcps">Loading…</div>

<h2>Skills</h2>
<ul class="skills" id="skills">Loading…</ul>

<script>
async function jget(u) { const r = await fetch(u); return r.json(); }
async function jput(u, body) {
  const r = await fetch(u, { method: 'PUT', headers: {'Content-Type':'application/json'}, body: JSON.stringify(body) });
  return r.json();
}
async function loadConfig() {
  const c = await jget('/api/config');
  document.getElementById('url').value = c.tokenbank_url || '';
  document.getElementById('claude').checked = !!c.claude_code_tokenbank;
}
async function loadMcps() {
  const rows = await jget('/api/mcps');
  const el = document.getElementById('mcps');
  el.innerHTML = '';
  for (const s of rows) {
    const row = document.createElement('div');
    row.className = 'row';
    const cb = document.createElement('input');
    cb.type = 'checkbox'; cb.checked = s.selected; cb.dataset.id = s.id;
    const label = document.createElement('label');
    label.style = 'font-weight:400;margin:0';
    label.textContent = s.id + ' — ' + (s.name || '') + ' (' + s.tier + ')';
    row.append(cb, label);
    el.append(row);
  }
}
async function loadSkills() {
  const d = await jget('/api/skills');
  const el = document.getElementById('skills');
  el.innerHTML = (d.skills || []).map(s => '<li>' + s + '</li>').join('');
}
document.getElementById('cfg').addEventListener('submit', async (e) => {
  e.preventDefault();
  const key = document.getElementById('key').value;
  const body = { claude_code_tokenbank: document.getElementById('claude').checked };
  if (document.getElementById('url').value) body.tokenbank_url = document.getElementById('url').value;
  if (key) body.tokenbank_api_key = key;
  const res = await jput('/api/config', body);
  const msg = document.getElementById('cfgmsg');
  if (res.error) { msg.textContent = res.error; msg.className = 'err'; }
  else if (res.apply_error) { msg.textContent = 'saved (apply warning: ' + res.apply_error + ')'; msg.className = 'err'; }
  else { msg.textContent = 'saved'; msg.className = 'ok'; }
  document.getElementById('key').value = '';
});
document.getElementById('mcps').addEventListener('change', async () => {
  const ids = [...document.querySelectorAll('#mcps input:checked')].map(i => i.dataset.id);
  const res = await jput('/api/mcps', { mcp: ids });
  const msg = document.getElementById('cfgmsg');
  if (res.error) { msg.textContent = res.error; msg.className = 'err'; }
  else { msg.textContent = 'MCP selection saved'; msg.className = 'ok'; }
});
loadConfig(); loadMcps(); loadSkills();
</script>
</body>
</html>
`

// handleUIIndex serves the single-page client.
func handleUIIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(uiHTML))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// handleUIConfig reads and writes the TokenBank credentials and the
// Claude Code opt-in. A save re-applies the TokenBank configuration so the
// change is live without a separate `ywai setup`.
func handleUIConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := config.LoadConfig()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"tokenbank_url":         cfg.TokenBankURL,
			"tokenbank_key_set":     cfg.TokenBankAPIKey != "",
			"claude_code_tokenbank": cfg.ClaudeCodeTokenBank,
			"vision_model":          cfg.VisionModel,
			"mcp":                   cfg.EffectiveMCP(),
		})
	case http.MethodPut, http.MethodPost:
		var body struct {
			TokenBankURL        string  `json:"tokenbank_url"`
			TokenBankAPIKey     string  `json:"tokenbank_api_key"`
			ClaudeCodeTokenBank *bool   `json:"claude_code_tokenbank"`
			VisionModel         *string `json:"vision_model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
			return
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if u := strings.TrimSpace(body.TokenBankURL); u != "" {
			cfg.TokenBankURL = u
		}
		if k := strings.TrimSpace(body.TokenBankAPIKey); k != "" {
			cfg.TokenBankAPIKey = k
		}
		if body.ClaudeCodeTokenBank != nil {
			cfg.ClaudeCodeTokenBank = *body.ClaudeCodeTokenBank
		}
		if body.VisionModel != nil {
			cfg.VisionModel = strings.TrimSpace(*body.VisionModel)
		}
		if err := config.SaveConfig(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		// Re-apply so a new URL/key takes effect immediately; an opt-out
		// restores Claude's env there too.
		if cfg.TokenBankURL != "" && cfg.TokenBankAPIKey != "" {
			if err := configureTokenBankProviders(cfg); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"saved": true, "apply_error": err.Error()})
				return
			}
		} else if !cfg.ClaudeCodeTokenBank {
			// Opting out must restore Claude's previous env.
			if err := tokenbank.RemoveClaudeCode(); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"saved": true, "apply_error": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

// mcpCatalogRows builds the UI's MCP table: every catalog id exactly once,
// with the most specific tier label (default > setup option > opt-in).
func mcpCatalogRows(cfg *config.UserConfig) []struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Tier     string `json:"tier"`
	Selected bool   `json:"selected"`
} {
	selected := map[string]bool{}
	for _, id := range cfg.EffectiveMCP() {
		selected[id] = true
	}
	type row = struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Tier     string `json:"tier"`
		Selected bool   `json:"selected"`
	}
	tier := map[string]string{}
	for _, e := range mcppkg.Catalog() {
		tier[e.ID] = "opt-in"
	}
	for _, id := range config.OptInMCPs {
		tier[id] = "setup option"
	}
	for _, id := range config.DefaultMCPs {
		tier[id] = "default"
	}
	var rows []row
	for _, e := range mcppkg.Catalog() {
		rows = append(rows, row{ID: e.ID, Name: e.Name, Tier: tier[e.ID], Selected: selected[e.ID]})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

// handleUIMCPs lists the catalog with each server's selection state; a PUT
// with {"mcp": [ids]} replaces the selection.
func handleUIMCPs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, err := config.LoadConfig()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, mcpCatalogRows(cfg))
	case http.MethodPut, http.MethodPost:
		var body struct {
			MCP []string `json:"mcp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
			return
		}
		want := map[string]bool{}
		for _, id := range body.MCP {
			id = strings.TrimSpace(id)
			if _, known := mcppkg.CatalogByID(id); !known && !wiredByYwai[id] {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("unknown MCP id %q", id)})
				return
			}
			want[id] = true
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		current := map[string]bool{}
		for _, id := range cfg.EffectiveMCP() {
			current[id] = true
		}
		// Remove deselected servers from the agent configs; install newly
		// selected ones.
		for id := range current {
			if !want[id] {
				_ = removeMCPFromAgents(id)
			}
		}
		cfg.MCP = body.MCP
		if err := config.SaveConfig(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		for id := range want {
			if current[id] || wiredByYwai[id] {
				continue
			}
			if entry, known := mcppkg.CatalogByID(id); known {
				for _, a := range detectAgentsForUI() {
					if err := installCatalogEntry(a, entry, "", nil); err != nil {
						fmt.Printf("  [%s] Warning: install %s: %v\n", a.Name, id, err)
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func handleUISkills(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	names, err := skillsList()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": names, "total": len(names)})
}

// detectAgentsForUI returns the installable agents detected on the machine.
// Unlike detectAgents it never exits: the UI must stay up when no agent is
// installed.
func detectAgentsForUI() []agent.Agent {
	return agent.FilterProfileInstallAgents(agent.Resolve())
}
