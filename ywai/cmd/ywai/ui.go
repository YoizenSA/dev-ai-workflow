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
<link href="https://fonts.googleapis.com/css2?family=Inter+Tight:wght@300;600&family=Inter:wght@400;600&display=swap" rel="stylesheet">
<style>
:root{color-scheme:dark;--bg:#1a0f1f;--card:#2a1b31;--ink:#fff;--mut:#c9bcd4;--rose:#ff8fa3;--dusk:#8f7aa8;--line:#3a2a44}
*{box-sizing:border-box;min-width:0}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.55 Inter,system-ui,sans-serif}
main{max-width:980px;margin:0 auto;padding:40px 20px 80px}
h1{font:300 clamp(34px,6vw,52px)/1.05 "Inter Tight",system-ui,sans-serif;margin:0 0 8px}
h1 b{color:var(--rose);font-weight:600}
.lead{color:var(--mut);margin:0 0 32px}
h2{font:600 22px/1.2 "Inter Tight",system-ui,sans-serif;margin:0 0 14px}
section{background:var(--card);border-radius:14px;padding:22px;margin-bottom:18px}
label{display:block;color:var(--mut);font-size:14px;margin:12px 0 6px}
input[type=text],input[type=password]{width:100%;font:16px Inter,system-ui;padding:11px 12px;border-radius:8px;border:1px solid var(--line);background:#120a16;color:var(--ink)}
input:focus-visible,button:focus-visible{outline:2px solid var(--rose);outline-offset:2px}
.check{display:flex;gap:10px;align-items:center;margin:14px 0;color:var(--mut)}
.check input{width:20px;height:20px;accent-color:var(--rose)}
button{margin-top:8px;background:var(--rose);color:#1a0f1f;border:0;border-radius:8px;padding:12px 20px;min-height:44px;font:600 15px Inter,system-ui;cursor:pointer}
.status{display:inline-block;margin-left:12px;font-size:14px}
.ok{color:#9be7b4}.err{color:var(--rose)}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px}
.mcp{display:flex;gap:10px;align-items:flex-start;padding:12px;border-radius:10px;background:#120a16;cursor:pointer}
.mcp input{margin-top:3px;width:18px;height:18px;accent-color:var(--rose)}
.mcp b{display:block}.mcp span{color:var(--mut);font-size:13px}
.tag{display:inline-block;margin-top:4px;padding:1px 8px;border-radius:99px;font-size:12px;background:var(--line);color:var(--mut)}
.tag.default{background:var(--rose);color:#1a0f1f}
.chips{display:flex;flex-wrap:wrap;gap:6px}
.chip{padding:5px 10px;border-radius:6px;background:#120a16;color:var(--mut);font-size:13px}
.keyset{color:var(--dusk);font-size:13px}
</style>
</head>
<body>
<main>
<h1>ywai <b>setup</b></h1>
<p class="lead">TokenBank, MCP servers and skills for your AI clients.</p>

<section>
<h2>TokenBank</h2>
<form id="cfg">
  <label for="url">URL</label>
  <input type="text" id="url" placeholder="https://tokenbank.local.ysocial.net">
  <label for="key">API key <span class="keyset" id="keyset"></span></label>
  <input type="password" id="key" autocomplete="off" placeholder="Leave empty to keep the stored key">
  <div class="check"><input type="checkbox" id="claude"><label for="claude" style="margin:0">Use TokenBank for Claude Code too (replaces your Claude login)</label></div>
  <button type="submit">Save</button><span id="cfgmsg" class="status"></span>
</form>
</section>

<section>
<h2>MCP servers</h2>
<div class="grid" id="mcps">Loading…</div>
<span id="mcpmsg" class="status" style="margin:10px 0 0;display:block"></span>
</section>

<section>
<h2>Skills</h2>
<div class="chips" id="skills">Loading…</div>
</section>
</main>
<script>
{
const $ = id => document.getElementById(id);
const jget = u => fetch(u).then(r => r.json());
const jput = (u, body) => fetch(u, {method:'PUT', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body)}).then(r => r.json());
const say = (el, text, ok) => { el.textContent = text; el.className = 'status ' + (ok ? 'ok' : 'err'); };
async function loadConfig() {
  const c = await jget('/api/config');
  $('url').value = c.tokenbank_url || '';
  $('claude').checked = !!c.claude_code_tokenbank;
  $('keyset').textContent = c.tokenbank_key_set ? '· stored' : '· not set';
}
async function loadMcps() {
  const rows = await jget('/api/mcps');
  const el = $('mcps'); el.textContent = '';
  for (const s of rows) {
    const row = document.createElement('label'); row.className = 'mcp';
    const cb = document.createElement('input'); cb.type = 'checkbox'; cb.checked = s.selected; cb.dataset.id = s.id;
    const txt = document.createElement('div');
    const b = document.createElement('b'); b.textContent = s.id;
    const sp = document.createElement('span'); sp.textContent = s.name || '';
    const tag = document.createElement('span'); tag.className = 'tag ' + (s.tier || ''); tag.textContent = s.tier || '';
    txt.append(b, sp, document.createElement('br'), tag);
    row.append(cb, txt); el.append(row);
  }
}
async function loadSkills() {
  const d = await jget('/api/skills');
  const el = $('skills'); el.textContent = '';
  for (const s of d.skills || []) { const c = document.createElement('span'); c.className = 'chip'; c.textContent = s; el.append(c); }
}
$('cfg').addEventListener('submit', async e => {
  e.preventDefault();
  const body = {claude_code_tokenbank: $('claude').checked};
  if ($('url').value) body.tokenbank_url = $('url').value;
  if ($('key').value) body.tokenbank_api_key = $('key').value;
  const res = await jput('/api/config', body);
  if (res.error) say($('cfgmsg'), res.error, false);
  else if (res.apply_error) say($('cfgmsg'), 'Saved, with a warning: ' + res.apply_error, false);
  else say($('cfgmsg'), 'Saved', true);
  $('key').value = ''; loadConfig();
});
$('mcps').addEventListener('change', async () => {
  const ids = [...document.querySelectorAll('#mcps input:checked')].map(i => i.dataset.id);
  const res = await jput('/api/mcps', {mcp: ids});
  if (res.error) say($('mcpmsg'), res.error, false); else say($('mcpmsg'), 'MCP selection saved', true);
});
loadConfig(); loadMcps(); loadSkills();
}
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
