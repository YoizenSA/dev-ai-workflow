package main

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/Yoizen/dev-ai-workflow/ywai/internal/agent"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/config"
	mcppkg "github.com/Yoizen/dev-ai-workflow/ywai/internal/mcp"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/plugins"
	"github.com/Yoizen/dev-ai-workflow/ywai/internal/skills"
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
	mux.HandleFunc("/api/browse", handleUIBrowse)
	mux.HandleFunc("/api/skills", handleUISkills)
	mux.HandleFunc("GET /api/skills/surface", handleUISkillSurface)
	mux.HandleFunc("POST /api/skills/surface/remove", handleUISkillSurfaceRemove)
	mux.HandleFunc("POST /api/skills/surface/standardize", handleUISkillSurfaceStandardize)
	mux.HandleFunc("POST /api/skills/upstream", handleUISkillUpstream)
	mux.HandleFunc("GET /api/models", handleUIModels)
	mux.HandleFunc("PUT /api/default-model", handleUIDefaultModel)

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
input[type=text],input[type=password],select{width:100%;font:16px Inter,system-ui;padding:11px 12px;border-radius:8px;border:1px solid var(--line);background:#120a16;color:var(--ink)}
input:focus-visible,button:focus-visible,select:focus-visible{outline:2px solid var(--rose);outline-offset:2px}
.check{display:flex;gap:10px;align-items:center;margin:14px 0;color:var(--mut)}
.check input{width:20px;height:20px;accent-color:var(--rose)}
button{margin-top:8px;background:var(--rose);color:#1a0f1f;border:0;border-radius:8px;padding:12px 20px;min-height:44px;font:600 15px Inter,system-ui;cursor:pointer}
.status{display:inline-block;margin-left:12px;font-size:14px}
.ok{color:#9be7b4}.err{color:var(--rose)}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px}
.mcp{display:flex;gap:10px;align-items:flex-start;padding:12px;border-radius:10px;background:#120a16;cursor:pointer}
.mcp input{margin-top:3px;width:18px;height:18px;accent-color:var(--rose)}
.mcpfields{padding:4px 12px 12px}.mcpfields input{width:100%;margin-bottom:6px}
.mcp b{display:block}.mcp span{color:var(--mut);font-size:13px}
.tag{display:inline-block;margin-top:4px;padding:1px 8px;border-radius:99px;font-size:12px;background:var(--line);color:var(--mut)}
.tag.default{background:var(--rose);color:#1a0f1f}
.chips{display:flex;flex-wrap:wrap;gap:6px}
.chip{padding:5px 10px;border-radius:6px;background:#120a16;color:var(--mut);font-size:13px}
.keyset{color:var(--dusk);font-size:13px}
.chip.dup{color:var(--rose)}
.dup-row{margin-top:14px;padding:12px;border-radius:10px;background:#120a16}
.dup-row code{display:block;color:var(--mut);font-size:13px;margin-top:8px;overflow-wrap:anywhere}
.dup-row button{margin-top:4px;padding:6px 12px;min-height:32px;font-size:13px}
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
<label for="model">Default model (OpenCode)</label>
<select id="model"><option value="">Loading…</option></select>
<span id="modelmsg" class="status" style="margin:8px 0 0;display:block"></span>
</section>

<section>
<h2>MCP servers</h2>
<div class="grid" id="mcps">Loading…</div>
<span id="mcpmsg" class="status" style="margin:10px 0 0;display:block"></span>
</section>

<section>
<h2>Browse (OpenCode)</h2>
<div id="browse">Loading…</div>
<button type="button" id="browsebtn" style="margin-top:10px">Install / rewire browse</button>
<span id="browsemsg" class="status" style="margin:10px 0 0;display:block"></span>
</section>

<section>
<h2>Skills</h2>
<div class="chips" id="skills">Loading…</div>
<button type="button" id="standardize" style="margin-top:10px">Standardize skills</button>
<span id="stdmsg" class="status" style="margin:10px 0 0;display:block"></span>
<button type="button" id="upstream" style="margin-top:10px">Check upstream skills</button>
<div id="upstreamres"></div>
<div id="dups"></div>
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
    const card = document.createElement('div'); card.dataset.id = s.id;
    const row = document.createElement('label'); row.className = 'mcp';
    const cb = document.createElement('input'); cb.type = 'checkbox'; cb.checked = s.selected; cb.dataset.id = s.id; cb.className = 'mcpsel';
    const txt = document.createElement('div');
    const b = document.createElement('b'); b.textContent = s.id;
    const sp = document.createElement('span'); sp.textContent = s.name || '';
    const tag = document.createElement('span'); tag.className = 'tag ' + (s.tier || ''); tag.textContent = s.tier || '';
    txt.append(b, sp, document.createElement('br'), tag);
    row.append(cb, txt); card.append(row);
    if (s.url_required || (s.env || []).length) {
      const f = document.createElement('div'); f.className = 'mcpfields'; f.hidden = !s.selected;
      const field = (name, label, type, value, ph) => {
        const l = document.createElement('label'); l.textContent = label;
        const i = document.createElement('input'); i.type = type; i.autocomplete = 'off'; i.dataset.field = name; i.value = value || ''; i.placeholder = ph || '';
        f.append(l, i);
      };
      if (s.url_required) field('url', 'Endpoint URL (required)', 'url', s.url, 'https://…');
      for (const e of s.env || []) {
        const label = e.name + (e.required ? ' (required)' : '') + (e.set ? ' · stored' : '') + ' — ' + (e.description || '');
        field('env:' + e.name, label, e.secret ? 'password' : 'text', e.secret ? '' : e.value, e.secret && e.set ? 'Leave empty to keep the stored value' : '');
      }
      const save = document.createElement('button'); save.type = 'button'; save.textContent = 'Save ' + s.id;
      save.addEventListener('click', () => { cb.checked = true; saveMcps(s.id); });
      f.append(save); card.append(f);
      cb.addEventListener('change', () => { f.hidden = !cb.checked; });
    }
    el.append(card);
  }
}
async function saveMcps(only) {
  const ids = [...document.querySelectorAll('#mcps input.mcpsel:checked')].map(i => i.dataset.id);
  const config = {};
  for (const card of document.querySelectorAll('#mcps > div')) {
    const id = card.dataset.id;
    if (id !== only) continue; // only the card being saved sends values
    const fields = card.querySelectorAll('.mcpfields input');
    if (!fields.length || !ids.includes(id)) continue;
    const v = {env: {}};
    for (const i of fields) {
      if (i.dataset.field === 'url') v.url = i.value;
      else v.env[i.dataset.field.slice(4)] = i.value;
    }
    config[id] = v;
  }
  const res = await jput('/api/mcps', {mcp: ids, config});
  if (res.error) { say($('mcpmsg'), res.error, false); return; }
  say($('mcpmsg'), 'MCP selection saved', true);
  loadMcps();
}
async function loadBrowse() {
  const d = await jget('/api/browse');
  const el = $('browse'); el.textContent = '';
  const parts = [d.installed ? 'installed' + (d.version ? ' ' + d.version : '') : 'not installed',
    (d.wired || []).length ? 'wired in ' + d.wired.join(', ') : 'not wired'];
  if (d.installed) parts.push(d.extension_connected ? 'extension connected' : 'extension not connected');
  el.textContent = parts.join(' · ');
}
$('browsebtn').addEventListener('click', async () => {
  say($('browsemsg'), 'Installing…', true);
  const res = await fetch('/api/browse', {method:'POST', headers:{'Content-Type':'application/json'}, body:'{}'}).then(r => r.json());
  if (res.error) say($('browsemsg'), res.error, false); else say($('browsemsg'), 'Browse installed and wired', true);
  loadBrowse();
});
async function loadSkills() {
  const d = await jget('/api/skills/surface');
  const el = $('skills'), dups = $('dups'); el.textContent = ''; dups.textContent = '';
  for (const s of d.skills || []) {
    const flagged = s.entries.length > 1;
    const c = document.createElement('span'); c.className = 'chip' + (flagged ? ' dup' : '');
    c.textContent = flagged ? s.name + ' ×' + s.entries.length : s.name; el.append(c);
    if (!flagged) continue;
    const row = document.createElement('div'); row.className = 'dup-row';
    const b = document.createElement('b'); b.textContent = s.name + ' · ' + s.status; row.append(b);
    for (const e of s.entries) {
      const p = document.createElement('code'); p.textContent = e.location + ': ' + e.path + (e.broken ? ' (broken link)' : '');
      const btn = document.createElement('button'); btn.textContent = 'Remove this copy';
      btn.addEventListener('click', async () => {
        if (!confirm('Delete ' + e.path + '?')) return;
        const res = await fetch('/api/skills/surface/remove', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({path:e.path})}).then(r => r.json());
        if (res.error) alert(res.error);
        loadSkills();
      });
      row.append(p, btn);
    }
    dups.append(row);
  }
}
const stdPost = dry => fetch('/api/skills/surface/standardize', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({dry_run:dry})}).then(r => r.json());
$('standardize').addEventListener('click', async () => {
  const plan = await stdPost(true);
  if (plan.error) { say($('stdmsg'), plan.error, false); return; }
  const acts = plan.actions || [];
  if (!acts.length) { say($('stdmsg'), 'Nothing to standardize', true); return; }
  const lines = acts.map(a => a.name + ' (' + a.status + ')\n  keep:   ' + a.keep + '\n' + a.remove.map(p => '  remove: ' + p).join('\n'));
  if (!confirm('Standardize ' + acts.length + ' skill(s)?\n\n' + lines.join('\n\n'))) return;
  const res = await stdPost(false);
  if (res.error) say($('stdmsg'), res.error, false); else say($('stdmsg'), 'Standardized ' + acts.length + ' skill(s)', true);
  loadSkills();
});
$('upstream').addEventListener('click', async () => {
  const el = $('upstreamres'); el.textContent = 'Checking upstream repos…';
  const d = await fetch('/api/skills/upstream', {method:'POST', headers:{'Content-Type':'application/json'}, body:'{}'}).then(r => r.json());
  el.textContent = '';
  if (d.error) { el.textContent = d.error; return; }
  const label = {'up-to-date':'up to date', 'update-available':'update available', 'local-edits':'local edits', 'error':'error'};
  for (const s of d.results || []) {
    const row = document.createElement('div'); row.className = 'dup-row';
    const b = document.createElement('b'); b.textContent = s.name + ' · ' + (label[s.status] || s.status);
    const c = document.createElement('code'); c.textContent = s.error || s.source;
    row.append(b, c); el.append(row);
  }
  if (!(d.results || []).length) el.textContent = 'No skills with an upstream source';
});
async function loadModels() {
  const d = await jget('/api/models');
  const sel = $('model'); sel.textContent = '';
  const none = document.createElement('option'); none.value = ''; none.textContent = d.error ? 'Unavailable: ' + d.error : '— not set —'; sel.append(none);
  for (const m of d.models || []) { const o = document.createElement('option'); o.value = m.id; o.textContent = m.name || m.id; sel.append(o); }
  sel.value = d.default_model || '';
}
$('model').addEventListener('change', async () => {
  if (!$('model').value) return;
  const res = await jput('/api/default-model', {model: $('model').value});
  if (res.error) say($('modelmsg'), res.error, false); else say($('modelmsg'), 'Default model saved', true);
});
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
$('mcps').addEventListener('change', e => {
  if (!e.target.classList.contains('mcpsel')) return;
  // A newly checked server with fields to fill waits for its Save button.
  const f = e.target.closest('div').querySelector('.mcpfields');
  if (e.target.checked && f) { say($('mcpmsg'), 'Fill in ' + e.target.dataset.id + ' and press Save', true); return; }
  saveMcps();
});
loadConfig(); loadMcps(); loadSkills(); loadModels(); loadBrowse();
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
			"mcp":                   cfg.EffectiveMCP(),
		})
	case http.MethodPut, http.MethodPost:
		var body struct {
			TokenBankURL        string `json:"tokenbank_url"`
			TokenBankAPIKey     string `json:"tokenbank_api_key"`
			ClaudeCodeTokenBank *bool  `json:"claude_code_tokenbank"`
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

type mcpEnvRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Set         bool   `json:"set"`
	Value       string `json:"value,omitempty"` // never filled for secrets
}

type mcpRow struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Tier        string      `json:"tier"`
	Selected    bool        `json:"selected"`
	URLRequired bool        `json:"url_required"`
	URL         string      `json:"url,omitempty"`
	Env         []mcpEnvRow `json:"env,omitempty"`
}

// mcpAgentTargets are the agent configs ywai writes MCP entries into; they
// are also where a server's env and URL live (no separate store).
var mcpAgentTargets = []string{"opencode", "claude-code", "pi", "omp"}

// storedMCPValues reads an installed server's env and URL back from the first
// agent config that has it.
func storedMCPValues(id string) (map[string]string, string) {
	for _, target := range mcpAgentTargets {
		section, err := mcppkg.ReadAgentConfig(target)
		if err != nil {
			continue
		}
		e, ok := section[id].(map[string]any)
		if !ok {
			continue
		}
		env := map[string]string{}
		for _, key := range []string{"env", "environment"} {
			if m, ok := e[key].(map[string]any); ok {
				for k, v := range m {
					if s, ok := v.(string); ok {
						env[k] = s
					}
				}
			}
		}
		url, _ := e["url"].(string)
		return env, url
	}
	return map[string]string{}, ""
}

// mcpCatalogRows builds the UI's MCP table: every catalog id exactly once,
// with the most specific tier label (default > setup option > opt-in), plus
// the env/URL each server needs and whether they are already set.
func mcpCatalogRows(cfg *config.UserConfig) []mcpRow {
	selected := map[string]bool{}
	for _, id := range cfg.EffectiveMCP() {
		selected[id] = true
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
	var rows []mcpRow
	for _, e := range mcppkg.Catalog() {
		r := mcpRow{ID: e.ID, Name: e.Name, Tier: tier[e.ID], Selected: selected[e.ID], URLRequired: e.URLRequired}
		if e.URLRequired || len(e.RequiredEnv) > 0 {
			env, url := storedMCPValues(e.ID)
			if e.URLRequired {
				r.URL = url
			}
			for _, spec := range e.RequiredEnv {
				er := mcpEnvRow{Name: spec.Name, Description: spec.Description, Required: spec.Required, Secret: spec.Secret, Set: env[spec.Name] != ""}
				if !spec.Secret {
					er.Value = env[spec.Name]
				}
				r.Env = append(r.Env, er)
			}
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

type mcpValues struct {
	Env map[string]string `json:"env"`
	URL string            `json:"url"`
}

// handleUIMCPs lists the catalog with each server's selection state; a PUT
// with {"mcp": [ids], "config": {id: {env, url}}} replaces the selection and
// (re)installs servers that are new or got new values. Empty values keep
// what is stored.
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
			MCP    []string             `json:"mcp"`
			Config map[string]mcpValues `json:"config"`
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
		// Resolve and validate values for every server to (re)install before
		// touching anything, so a bad request changes nothing.
		type install struct {
			entry mcppkg.CatalogEntry
			url   string
			creds map[string]string
		}
		var installs []install
		for id := range want {
			_, submitted := body.Config[id]
			if wiredByYwai[id] || (current[id] && !submitted) {
				continue
			}
			entry, _ := mcppkg.CatalogByID(id)
			creds, url := storedMCPValues(id)
			in := body.Config[id]
			for k, v := range in.Env {
				if v = strings.TrimSpace(v); v != "" {
					creds[k] = v
				}
			}
			if u := strings.TrimSpace(in.URL); u != "" {
				url = u
			}
			if missing := mcppkg.ValidateCreds(entry.RequiredEnv, creds); len(missing) > 0 {
				names := make([]string, 0, len(missing))
				for _, m := range missing {
					names = append(names, m.Name)
				}
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("%s needs %s", id, strings.Join(names, ", "))})
				return
			}
			if entry.URLRequired && url == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("%s needs an endpoint URL", id)})
				return
			}
			if len(creds) == 0 {
				creds = nil
			}
			installs = append(installs, install{entry, url, creds})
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
		for _, in := range installs {
			for _, a := range detectAgentsForUI() {
				if err := installCatalogEntry(a, in.entry, in.url, in.creds); err != nil {
					fmt.Printf("  [%s] Warning: install %s: %v\n", a.Name, in.entry.ID, err)
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

// handleUIBrowse reports OpenCode's browse CLI: installed, version, which
// agent configs carry its MCP entry and whether the extension is connected.
// POST runs plugins.InstallBrowseCLI (install + wire) for the UI's agents.
func handleUIBrowse(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		st := map[string]any{"installed": false, "wired": []string{}}
		bin, err := exec.LookPath("browse")
		if err == nil {
			st["installed"] = true
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			out, _ := exec.CommandContext(ctx, bin, "--version").Output()
			cancel()
			st["version"] = strings.TrimSpace(string(out))
			st["extension_connected"] = plugins.BrowseExtensionConnected()
		}
		var wired []string
		for _, target := range mcpAgentTargets {
			if section, err := mcppkg.ReadAgentConfig(target); err == nil && section["browse"] != nil {
				wired = append(wired, target)
			}
		}
		if wired != nil {
			st["wired"] = wired
		}
		writeJSON(w, http.StatusOK, st)
	case http.MethodPost:
		var names []string
		for _, a := range detectAgentsForUI() {
			names = append(names, a.Name)
		}
		if err := plugins.InstallBrowseCLI(names); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"installed": true})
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

// handleUISkillSurface reports every skill copy OpenCode can load from the
// UI's working directory, with duplicates and shadows flagged.
func handleUISkillSurface(w http.ResponseWriter, r *http.Request) {
	wd, _ := os.Getwd()
	writeJSON(w, http.StatusOK, skills.Scan(wd))
}

// handleUISkillSurfaceRemove deletes one copy of a skill. The path is checked
// against a fresh scan (no arbitrary paths) and the last copy is refused.
func handleUISkillSurfaceRemove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "path is required"})
		return
	}
	wd, _ := os.Getwd()
	if err := skills.RemoveCopy(skills.Scan(wd), body.Path); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": body.Path})
}

// handleUISkillSurfaceStandardize plans (dry_run) or applies the dedupe of
// every duplicate/shadowed skill. The plan always comes from a fresh scan;
// the client never sends paths.
func handleUISkillSurfaceStandardize(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
		return
	}
	wd, _ := os.Getwd()
	s := skills.Scan(wd)
	plan := skills.PlanStandardize(s)
	if body.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "actions": plan})
		return
	}
	if err := skills.ApplyStandardize(s, plan); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "actions": plan})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": true, "actions": plan})
}

// upstreamSkillsDir is swapped in tests so they never hit the network.
var upstreamSkillsDir = skills.UpstreamSourceDir

// handleUISkillUpstream reports the `ywai skills sync` dry-run per skill.
// POST only so the Content-Type guard applies (it clones upstream repos).
func handleUISkillUpstream(w http.ResponseWriter, r *http.Request) {
	res := skills.SyncUpstream(upstreamSkillsDir(), nil, false)
	if res == nil {
		res = []skills.UpstreamResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

// handleUIModels lists the TokenBank models for the default-model select.
// The key stays server-side.
func handleUIModels(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	out := map[string]any{"default_model": cfg.DefaultModel, "models": []any{}}
	if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
		out["error"] = "TokenBank not configured"
		writeJSON(w, http.StatusOK, out)
		return
	}
	resp, err := tokenbank.FetchModels(cfg.TokenBankURL, cfg.TokenBankAPIKey)
	if err != nil {
		out["error"] = "could not fetch models"
		writeJSON(w, http.StatusOK, out)
		return
	}
	type model struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	models := make([]model, 0, len(resp.Models))
	for _, m := range resp.Models {
		models = append(models, model{ID: m.ID, Name: m.Name})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	out["models"] = models
	writeJSON(w, http.StatusOK, out)
}

// handleUIDefaultModel stores the chosen default model and writes it to
// OpenCode. A UI choice is explicit, so it overwrites any current `model`.
func handleUIDefaultModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Model) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "model is required"})
		return
	}
	cfg, err := config.LoadConfig()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	cfg.DefaultModel = strings.TrimSpace(body.Model)
	if err := config.SaveConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := tokenbank.SetOpenCodeDefaultModel(cfg.DefaultModel, "", true); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

// detectAgentsForUI returns the installable agents detected on the machine.
// Unlike detectAgents it never exits: the UI must stay up when no agent is
// installed.
var detectAgentsForUI = func() []agent.Agent {
	return agent.FilterProfileInstallAgents(agent.Resolve())
}
