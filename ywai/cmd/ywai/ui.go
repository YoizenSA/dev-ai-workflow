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
	"slices"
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
	url := fmt.Sprintf("http://localhost:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Port busy: if it is our own UI, just open it instead of failing.
		if uiAlreadyRunning(url) {
			fmt.Printf("ywai UI is already running at %s\n", url)
			openBrowser(url)
			return nil
		}
		return fmt.Errorf("port %d is in use by another program; try: ywai ui --port %d", port, port+1)
	}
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
	mux.HandleFunc("/api/auto-update", handleUIAutoUpdate)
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

// uiHTML is the whole client: four guided steps, fetch calls, zero build step.
const uiHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ywai setup</title>
<link href="https://fonts.googleapis.com/css2?family=Inter+Tight:wght@300;600&family=Inter:wght@400;600&display=swap" rel="stylesheet">
<style>
:root{color-scheme:dark;--bg:#1a0f1f;--card:#2a1b31;--ink:#fff;--mut:#d3c7dc;--rose:#ff8fa3;--dusk:#a996c0;--line:#4a3756;--well:#120a16;--good:#9be7b4}
*{box-sizing:border-box;min-width:0}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.55 Inter,system-ui,sans-serif}
main{max-width:860px;margin:0 auto;padding:40px 18px 80px}
h1{font:300 clamp(32px,6vw,50px)/1.05 "Inter Tight",system-ui,sans-serif;margin:0 0 8px}
h1 b{color:var(--rose);font-weight:600}
.lead{color:var(--mut);margin:0 0 28px}
section{background:var(--card);border-radius:14px;padding:22px;margin-bottom:18px;border:2px solid transparent}
section.todo{border-color:var(--rose)}
.head{display:flex;gap:14px;align-items:center;flex-wrap:wrap;margin-bottom:6px}
.num{flex:none;width:36px;height:36px;border-radius:50%;display:grid;place-items:center;background:var(--line);font:600 18px "Inter Tight",system-ui}
section.done .num{background:var(--good);color:#10301c}
h2{font:600 22px/1.2 "Inter Tight",system-ui,sans-serif;margin:0;flex:1}
.badge{font-size:13px;padding:3px 10px;border-radius:99px;background:var(--line);color:var(--mut)}
section.done .badge{background:#1f4a2e;color:var(--good)}
section.todo .badge{background:#5a2433;color:#ffd0d9}
.why{color:var(--mut);margin:0 0 14px}
label{display:block;font-weight:600;margin:14px 0 4px}
.hint{display:block;color:var(--mut);font-size:14px;margin:0 0 6px}
.req{color:var(--rose)}
input[type=text],input[type=password],input[type=url],select{width:100%;font:16px Inter,system-ui;padding:12px;border-radius:8px;border:1px solid var(--line);background:var(--well);color:var(--ink)}
#key{font-size:18px;padding:14px}
input.bad{border-color:var(--rose)}
:focus-visible{outline:3px solid var(--rose);outline-offset:2px}
.row{display:flex;gap:8px;align-items:stretch}.row input{flex:1}
.check{display:flex;gap:10px;align-items:flex-start;margin:16px 0;font-weight:400}
.check input{flex:none;width:22px;height:22px;margin-top:1px;accent-color:var(--rose)}
button{background:var(--rose);color:#1a0f1f;border:0;border-radius:8px;padding:12px 20px;min-height:44px;font:600 15px Inter,system-ui;cursor:pointer}
button.ghost{background:transparent;color:var(--ink);border:1px solid var(--line)}
button:disabled{opacity:.6;cursor:wait}
.actions{display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin-top:16px}
.msg{font-size:15px}
.msg.ok{color:var(--good)}.msg.err{color:#ffb3c1}
.msg details{font-size:13px;color:var(--mut);margin-top:4px}
.msg details code{display:block;overflow-wrap:anywhere}
.spin{display:inline-block;width:14px;height:14px;border:2px solid currentColor;border-right-color:transparent;border-radius:50%;animation:s .8s linear infinite;vertical-align:-2px;margin-right:6px}
@keyframes s{to{transform:rotate(360deg)}}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(240px,1fr));gap:10px}
.tool{background:var(--well);border-radius:10px;border:1px solid var(--line)}
.tool.on{border-color:var(--rose)}
.tool>label{display:flex;gap:10px;align-items:flex-start;margin:0;padding:14px;cursor:pointer;font-weight:400}
.tool>label input{flex:none;width:20px;height:20px;margin-top:2px;accent-color:var(--rose)}
.tool b{display:block}.tool small{display:block;color:var(--mut);font-size:14px}
.tool .id{color:var(--dusk);font-size:12px;margin-top:4px}
.fields{padding:0 14px 14px;border-top:1px solid var(--line)}
.fields p{margin:10px 0 0;color:#ffd0d9;font-size:14px}
.chips{display:flex;flex-wrap:wrap;gap:6px}
.chip{padding:5px 10px;border-radius:6px;background:var(--well);color:var(--mut);font-size:13px}
.status{display:flex;gap:12px;align-items:center;flex-wrap:wrap;padding:14px;border-radius:10px;background:var(--well);margin-top:18px}
.dot{width:12px;height:12px;border-radius:50%;background:var(--rose);flex:none}.dot.ok{background:var(--good)}
details.adv{margin-top:18px;border-top:1px solid var(--line);padding-top:12px}
details.adv>summary{cursor:pointer;font-weight:600;padding:6px 0}
.box{margin-top:12px;padding:12px;border-radius:10px;background:var(--well)}
.box code{display:block;color:var(--mut);font-size:13px;overflow-wrap:anywhere;margin-top:6px}
.box button{margin-top:6px;padding:6px 12px;min-height:36px;font-size:14px}
dialog{background:var(--card);color:var(--ink);border:1px solid var(--line);border-radius:14px;max-width:560px;width:calc(100% - 32px)}
dialog::backdrop{background:#000a}
dialog pre{white-space:pre-wrap;overflow-wrap:anywhere;background:var(--well);padding:10px;border-radius:8px;font-size:13px;max-height:40vh;overflow:auto}
.sr{position:absolute;left:-9999px}
@media (max-width:520px){main{padding:24px 12px 60px}section{padding:16px}.row{flex-direction:column}}
</style>
</head>
<body>
<main>
<h1>ywai <b>setup</b></h1>
<p class="lead">Four quick steps to connect your AI assistants. Your changes are saved on this computer only.</p>

<section id="s1">
<div class="head"><span class="num" aria-hidden="true">1</span><h2>Connect your TokenBank key</h2><span class="badge" id="b1">Checking…</span></div>
<p class="why">Your key lets the AI assistants use the company's AI models. You only need to do this once.</p>
<form id="cfg" novalidate>
  <label for="key">Your TokenBank key <span class="req">*</span></label>
  <span class="hint" id="keyhint">Where do I get it? Open TokenBank in your browser, sign in, go to your profile and copy your API key. Ask your team lead if you can't find it.</span>
  <div class="row">
    <input type="password" id="key" autocomplete="off" spellcheck="false" aria-describedby="keyhint keystate" placeholder="Paste your key here">
    <button type="button" class="ghost" id="showkey" aria-pressed="false">Show</button>
  </div>
  <span class="hint" id="keystate"></span>
  <label class="check" for="claude"><input type="checkbox" id="claude"><span>Also use TokenBank in Claude Code<span class="hint" style="margin:0">Claude Code will use your TokenBank key instead of your personal Claude login.</span></span></label>
  <details class="adv"><summary>TokenBank address (only change if told to)</summary>
    <label for="url">TokenBank address</label>
    <span class="hint">Looks like https://tokenbank.yourcompany.com</span>
    <input type="url" id="url" placeholder="https://…">
  </details>
  <div class="actions"><button type="submit" id="cfgbtn">Save and check</button><span id="cfgmsg" class="msg" role="status" aria-live="polite"></span></div>
</form>
<label for="model">Default AI model</label>
<span class="hint">The model your assistant uses unless you pick another one. You can leave it as it is.</span>
<select id="model"><option value="">Loading…</option></select>
<div class="actions" style="margin-top:6px"><span id="modelmsg" class="msg" role="status" aria-live="polite"></span></div>
</section>

<section id="s2">
<div class="head"><span class="num" aria-hidden="true">2</span><h2>Pick the tools your assistant can use</h2><span class="badge" id="b2">Checking…</span></div>
<p class="why">Tick a tool to turn it on. Some tools need a little information from you; we'll ask for it right there.</p>
<div class="grid" id="mcps">Loading…</div>
<div class="actions"><button type="button" id="mcpbtn">Save tools</button><span id="mcpmsg" class="msg" role="status" aria-live="polite"></span></div>
<div class="status"><span class="dot" id="brdot"></span><span id="browse" style="flex:1">Browser control: checking…</span><button type="button" class="ghost" id="browsebtn" hidden>Fix it</button></div>
<div class="actions" style="margin-top:6px"><span id="browsemsg" class="msg" role="status" aria-live="polite"></span></div>
</section>

<section id="s3">
<div class="head"><span class="num" aria-hidden="true">3</span><h2>Skills</h2><span class="badge" id="b3">Checking…</span></div>
<p class="why">Skills teach your assistant how to do specific jobs. They're installed for you; nothing to do here unless something is flagged.</p>
<p id="skillsum"></p>
<div class="chips" id="skills"></div>
<details class="adv" id="adv"><summary>Advanced: clean up and update skills</summary>
  <p class="hint">These actions change files on your computer. Each one shows you what will happen and asks before doing anything.</p>
  <div class="actions"><button type="button" class="ghost" id="standardize">Remove duplicate copies…</button><span id="stdmsg" class="msg" role="status" aria-live="polite"></span></div>
  <div id="dups"></div>
  <div class="actions"><button type="button" class="ghost" id="upstream">Check for skill updates</button><span id="upmsg" class="msg" role="status" aria-live="polite"></span></div>
  <div id="upstreamres"></div>
</details>
</section>

<section id="s4">
<div class="head"><span class="num" aria-hidden="true">4</span><h2>Done</h2><span class="badge" id="b4">Not yet</span></div>
<p class="why" id="donemsg">Finish the steps above. When every step is green you can close this page and open your AI assistant.</p>
<label class="check" for="autoupd"><input type="checkbox" id="autoupd"><span>Keep ywai up to date automatically<span class="hint" style="margin:0" id="autoupdmsg">Checks once a day. Open sessions are never interrupted.</span></span></label>
</section>
</main>

<dialog id="dlg" aria-labelledby="dlgt">
  <h2 id="dlgt"></h2><p id="dlgp"></p><pre id="dlgpre"></pre>
  <div class="actions"><button type="button" id="dlgok">Yes, do it</button><button type="button" class="ghost" id="dlgno">Cancel</button></div>
</dialog>

<script>
{
const $ = id => document.getElementById(id);
const el = (tag, props, ...kids) => { const e = Object.assign(document.createElement(tag), props || {}); e.append(...kids); return e; };
// api never throws: plain-text errors from the guard become {error}.
async function api(method, url, body) {
  try {
    const opt = {method};
    if (body !== undefined) { opt.headers = {'Content-Type':'application/json'}; opt.body = JSON.stringify(body); }
    const r = await fetch(url, opt), t = await r.text();
    let d; try { d = JSON.parse(t); } catch { d = {error: t.trim() || ('HTTP ' + r.status)}; }
    if (!r.ok && !d.error) d.error = 'HTTP ' + r.status;
    return d;
  } catch (e) { return {error: 'network: ' + e.message}; }
}
const human = raw => {
  const r = String(raw || '').toLowerCase();
  if (r.startsWith('network')) return 'The setup app is not responding. Make sure "ywai ui" is still running, then reload this page.';
  if (r.includes('tokenbank not configured')) return 'Add your TokenBank key in step 1 first.';
  if (r.includes('could not fetch models') || r.includes('401') || r.includes('unauthorized')) return 'TokenBank did not accept that key. Check you copied all of it and try again.';
  if (r.includes('needs an endpoint url')) return 'This tool needs its web address. Fill it in and try again.';
  if (r.includes(' needs ')) return 'Some required information is missing. Fill in the fields marked * and try again.';
  if (r.includes('permission denied')) return "We couldn't write a settings file on your computer (permission denied).";
  if (r.includes('last copy')) return "That's the only copy of this skill, so it can't be removed.";
  return 'Something went wrong. Try again; if it keeps happening, send the details below to your team.';
};
// say shows a plain message; the raw error stays behind a details toggle.
function say(m, ok, text, raw) {
  m.textContent = ''; m.className = 'msg ' + (ok ? 'ok' : 'err');
  m.append((ok ? '✓ ' : '✗ ') + text);
  if (raw) m.append(el('details', {}, el('summary', {textContent:'Details'}), el('code', {textContent: String(raw)})));
}
// busy disables a button and shows a spinner while fn runs.
async function busy(btn, label, fn) {
  const old = btn.textContent; btn.disabled = true; btn.textContent = '';
  btn.append(el('span', {className:'spin', ariaHidden:'true'}), label);
  try { return await fn(); } finally { btn.disabled = false; btn.textContent = old; }
}
function confirmDlg(title, text, detail) {
  $('dlgt').textContent = title; $('dlgp').textContent = text;
  $('dlgpre').textContent = detail || ''; $('dlgpre').hidden = !detail;
  const d = $('dlg'); d.showModal(); $('dlgno').focus();
  return new Promise(res => {
    const done = v => { d.close(); $('dlgok').onclick = $('dlgno').onclick = d.oncancel = null; res(v); };
    $('dlgok').onclick = () => done(true); $('dlgno').onclick = () => done(false); d.oncancel = () => done(false);
  });
}
const state = {key:false, tools:true, browse:true, skills:true};
function step(n, ok, text) { const s = $('s' + n); s.classList.toggle('done', ok); s.classList.toggle('todo', !ok); $('b' + n).textContent = text; }
function refreshDone() {
  step(2, state.tools && state.browse, state.tools && state.browse ? 'Done' : 'Needs attention');
  const all = state.key && state.tools && state.browse;
  step(4, all, all ? 'All set' : 'Not yet');
  $('donemsg').textContent = all
    ? "You're all set. You can close this page and open your AI assistant. Come back any time to change something."
    : 'Finish the steps marked "Needs attention" above. When every step is green you can close this page.';
}
const isURL = v => /^https?:\/\/[^\s/]+\.?[^\s]*$/i.test(v.trim());

// Step 1
$('showkey').addEventListener('click', () => {
  const k = $('key'), show = k.type === 'password';
  k.type = show ? 'text' : 'password'; $('showkey').textContent = show ? 'Hide' : 'Show'; $('showkey').setAttribute('aria-pressed', show);
});
async function loadConfig() {
  const c = await api('GET', '/api/config');
  if (c.error) { step(1, false, 'Needs attention'); return; }
  $('url').value = c.tokenbank_url || '';
  $('claude').checked = !!c.claude_code_tokenbank;
  $('keystate').textContent = c.tokenbank_key_set ? 'A key is already saved. Leave the box empty to keep it, or paste a new one to replace it.' : 'No key saved yet.';
  $('key').placeholder = c.tokenbank_key_set ? 'Key saved (hidden). Paste a new one to replace it' : 'Paste your key here';
  return c;
}
async function loadModels() {
  const d = await api('GET', '/api/models');
  const sel = $('model'); sel.textContent = '';
  const ok = !d.error && (d.models || []).length > 0;
  sel.append(el('option', {value:'', textContent: ok ? 'Choose a model' : 'Available after your key is connected'}));
  for (const m of d.models || []) sel.append(el('option', {value:m.id, textContent:m.name || m.id}));
  sel.value = d.default_model || ''; sel.disabled = !ok;
  state.key = ok;
  step(1, ok, ok ? 'Done' : 'Needs attention');
  refreshDone();
  return d;
}
$('cfg').addEventListener('submit', async e => {
  e.preventDefault();
  const m = $('cfgmsg'), url = $('url').value.trim(), key = $('key').value.trim();
  $('url').classList.remove('bad'); $('key').classList.remove('bad');
  if (url && !isURL(url)) { $('url').classList.add('bad'); $('url').closest('details').open = true; say(m, false, 'The TokenBank address should start with https://'); $('url').focus(); return; }
  if (!key && !state.key && $('keystate').textContent.startsWith('No key')) { $('key').classList.add('bad'); say(m, false, 'Paste your TokenBank key first.'); $('key').focus(); return; }
  await busy($('cfgbtn'), 'Checking…', async () => {
    const body = {claude_code_tokenbank: $('claude').checked};
    if (url) body.tokenbank_url = url;
    if (key) body.tokenbank_api_key = key;
    const res = await api('PUT', '/api/config', body);
    if (res.error) { say(m, false, human(res.error), res.error); return; }
    $('key').value = ''; await loadConfig();
    const d = await loadModels();
    if (d.error || !(d.models || []).length) say(m, false, human(d.error || 'could not fetch models'), d.error);
    else if (res.apply_error) say(m, false, 'Your key works, but we could not update every assistant. Try again; if it keeps happening, send the details to your team.', res.apply_error);
    else say(m, true, 'Connected. ' + d.models.length + ' AI models are available to you.');
  });
});
$('model').addEventListener('change', async () => {
  const sel = $('model'); if (!sel.value) return;
  sel.disabled = true; $('modelmsg').textContent = 'Saving…'; $('modelmsg').className = 'msg';
  const res = await api('PUT', '/api/default-model', {model: sel.value});
  sel.disabled = false;
  if (res.error) say($('modelmsg'), false, human(res.error), res.error); else say($('modelmsg'), true, 'Default AI model saved.');
});

// Step 2
const friendly = {
  'context7':'Up-to-date documentation for code libraries, so answers are not outdated.',
  'microsoft-learn':'Official Microsoft and Azure documentation.',
  'meta-devtools':'Tools for building on Meta platforms (WhatsApp, Facebook, Instagram).',
  'chrome-devtools':'Lets the assistant open and inspect web pages in Chrome.',
  'grafana':'Look at your logs, metrics and dashboards in Grafana.',
  'jam':'Read bug reports recorded with Jam.',
  'playwright':'Lets the assistant click through websites to test them.',
  'github':'Read and work with GitHub repositories, issues and pull requests.',
  'postgres':'Ask questions about a PostgreSQL database.',
  'mysql':'Ask questions about a MySQL database.',
  'engram':'Memory: the assistant remembers decisions between conversations.',
  'trail':'Helps the assistant find its way around your code faster.',
  'brave-search':'Search the web with Brave.',
  'codemod':'Large, repeatable code upgrades.'
};
const urlHint = {};
let tools = [], keep = [];
async function loadMcps() {
  const rows = await api('GET', '/api/mcps');
  const box = $('mcps'); box.textContent = '';
  if (rows.error) { say($('mcpmsg'), false, human(rows.error), rows.error); state.tools = false; refreshDone(); return; }
  // ponytail: browse has its own status row; keep its selection untouched.
  keep = rows.filter(s => s.id === 'browse' && s.selected).map(s => s.id);
  tools = rows.filter(s => s.id !== 'browse');
  for (const s of tools) {
    const tb = s.source === 'tokenbank', locked = tb && !s.optional;
    const cb = el('input', {type:'checkbox', checked:s.selected || locked, disabled:locked, id:'t-' + s.id});
    const card = el('div', {className:'tool' + (s.selected ? ' on' : '')},
      el('label', {htmlFor:cb.id}, cb, el('span', {},
        el('b', {textContent:s.name}), el('small', {textContent:friendly[s.id] || s.description || ''}),
        el('span', {className:'id', textContent:(s.tier === 'default' ? 'Recommended · ' : '') + (locked ? 'Included with TokenBank · from TokenBank · ' : tb ? 'from TokenBank · ' : '') + s.id}))));
    s.cb = cb; s.inputs = [];
    if (s.url_required || (s.env || []).length) {
      const f = el('div', {className:'fields', hidden:!s.selected});
      const field = (key, label, hint, type, value, required, stored) => {
        const id = 'f-' + s.id + '-' + key.replace(/\W/g, '_');
        const inp = el('input', {type, id, value:value || '', autocomplete:'off', spellcheck:false});
        if (stored) inp.placeholder = 'Saved (hidden). Leave empty to keep it';
        inp.dataset.key = key; inp.dataset.required = required && !stored ? '1' : '';
        const lab = el('label', {htmlFor:id}, label, required ? el('span', {className:'req', textContent:' *'}) : '');
        const h = el('span', {className:'hint', id:id + '-h', textContent:hint});
        inp.setAttribute('aria-describedby', h.id);
        inp.addEventListener('input', () => { inp.classList.remove('bad'); s.dirty = true; });
        f.append(lab, h, inp); s.inputs.push(inp);
      };
      if (s.url_required) field('url', 'Web address', urlHint[s.id] || 'The address of this tool, starting with https://', 'url', s.url, true, false);
      for (const e of s.env || []) field('env:' + e.name, (e.description || e.name).replace(/\s*\(.*\)$/, ''), (e.description || '') + ' · ' + e.name, e.secret ? 'password' : 'text', e.secret ? '' : e.value, e.required, e.secret && e.set);
      s.note = el('p', {hidden:true}); f.append(s.note);
      card.append(f); s.fields = f;
    }
    cb.addEventListener('change', () => { card.classList.toggle('on', cb.checked); if (s.fields) s.fields.hidden = !cb.checked; s.dirty = true; $('mcpmsg').textContent = ''; if (tb) $('mcpbtn').click(); });
    box.append(card);
  }
  state.tools = true; refreshDone();
}
$('mcpbtn').addEventListener('click', async () => {
  const m = $('mcpmsg'); let firstBad = null;
  const config = {};
  for (const s of tools) {
    if (!s.cb.checked || !s.inputs.length) continue;
    const v = {env:{}}; let missing = 0, badURL = 0;
    for (const i of s.inputs) {
      i.classList.remove('bad');
      const val = i.value.trim();
      if (i.dataset.required && !val) { missing++; i.classList.add('bad'); firstBad = firstBad || i; }
      else if (i.type === 'url' && val && !isURL(val)) { badURL++; i.classList.add('bad'); firstBad = firstBad || i; }
      if (i.dataset.key === 'url') v.url = val; else v.env[i.dataset.key.slice(4)] = val;
    }
    s.note.hidden = !(missing || badURL);
    s.note.textContent = missing ? 'Please fill in the fields marked *.' : badURL ? 'The web address should start with https://' : '';
    if (s.dirty) config[s.id] = v;
  }
  if (firstBad) { say(m, false, 'Some tools need more information. Check the highlighted fields.'); firstBad.focus(); return; }
  const ids = tools.filter(s => s.cb.checked).map(s => s.id).concat(keep);
  await busy($('mcpbtn'), 'Saving…', async () => {
    const res = await api('PUT', '/api/mcps', {mcp: ids, config});
    if (res.error) { say(m, false, human(res.error), res.error); return; }
    await loadMcps(); say(m, true, 'Tools saved. Restart your AI assistant to use them.');
  });
});
async function loadBrowse() {
  const d = await api('GET', '/api/browse');
  const ready = !d.error && d.installed && (d.wired || []).length > 0;
  let text = 'Browser control: ' + (ready ? 'ready' : d.installed ? 'installed but not connected to your assistants' : 'not installed');
  if (ready && !d.extension_connected) text += ' (open Chrome and turn on the browse extension to use it)';
  $('browse').textContent = text;
  $('brdot').className = 'dot' + (ready ? ' ok' : '');
  $('browsebtn').hidden = ready;
  $('browsebtn').textContent = d.installed ? 'Connect it' : 'Install it';
  state.browse = ready; refreshDone();
}
$('browsebtn').addEventListener('click', () => busy($('browsebtn'), 'Installing…', async () => {
  const res = await api('POST', '/api/browse', {});
  if (res.error) say($('browsemsg'), false, human(res.error), res.error); else say($('browsemsg'), true, 'Browser control is installed.');
  await loadBrowse();
}));

// Step 3
async function loadSkills() {
  const d = await api('GET', '/api/skills/surface');
  const chips = $('skills'), dups = $('dups'); chips.textContent = ''; dups.textContent = '';
  if (d.error) { $('skillsum').textContent = 'We could not read your skills.'; step(3, false, 'Needs attention'); return; }
  // A host link to another listed copy (how Claude reads ~/.agents/skills) is the same skill, not a copy.
  const copies = s => { const paths = new Set(s.entries.map(e => e.path)); return s.entries.filter(e => !e.symlink || !paths.has(e.symlink)).length; };
  const list = (d.skills || []).filter(s => !s.name.startsWith('.')), flagged = list.filter(s => s.status === 'duplicate' || s.status === 'shadowed');
  $('skillsum').textContent = list.length + ' skills installed.' + (flagged.length ? ' ' + flagged.length + ' have more than one copy, which can confuse your assistant. Open "Advanced" below to clean them up.' : '');
  for (const s of list) chips.append(el('span', {className:'chip', textContent: s.name + (copies(s) > 1 ? ' (' + copies(s) + ' copies)' : '')}));
  for (const s of flagged) {
    const box = el('div', {className:'box'}, el('b', {textContent: s.name + ' has ' + copies(s) + ' copies'}));
    for (const e of s.entries) {
      const btn = el('button', {type:'button', className:'ghost', textContent:'Remove this copy'});
      btn.setAttribute('aria-label', 'Remove copy of ' + s.name + ' at ' + e.path);
      btn.addEventListener('click', async () => {
        if (!await confirmDlg('Remove this copy of ' + s.name + '?', 'This deletes the folder below from your computer. The other copies stay.', e.path)) return;
        await busy(btn, 'Removing…', async () => {
          const res = await api('POST', '/api/skills/surface/remove', {path: e.path});
          if (res.error) say($('stdmsg'), false, human(res.error), res.error); else say($('stdmsg'), true, 'Copy removed.');
        });
        loadSkills();
      });
      box.append(el('code', {textContent: e.location + ': ' + e.path + (e.broken ? ' (broken link)' : '')}), btn);
    }
    dups.append(box);
  }
  step(3, !flagged.length, flagged.length ? 'Needs attention' : 'Done');
}
$('standardize').addEventListener('click', () => busy($('standardize'), 'Looking…', async () => {
  const m = $('stdmsg'), plan = await api('POST', '/api/skills/surface/standardize', {dry_run: true});
  if (plan.error) { say(m, false, human(plan.error), plan.error); return; }
  const acts = plan.actions || [];
  if (!acts.length) { say(m, true, 'No duplicates. Nothing to clean up.'); return; }
  const lines = acts.map(a => a.name + '\n  keep:   ' + a.keep + '\n' + a.remove.map(p => '  delete: ' + p).join('\n'));
  if (!await confirmDlg('Remove duplicate copies of ' + acts.length + ' skill(s)?', 'For each skill we keep one copy and delete the others listed below.', lines.join('\n\n'))) { m.textContent = ''; return; }
  const res = await api('POST', '/api/skills/surface/standardize', {dry_run: false});
  if (res.error) say(m, false, human(res.error), res.error); else say(m, true, 'Cleaned up ' + acts.length + ' skill(s).');
  loadSkills();
}));
$('upstream').addEventListener('click', () => busy($('upstream'), 'Checking (can take a minute)…', async () => {
  const box = $('upstreamres'); box.textContent = '';
  const d = await api('POST', '/api/skills/upstream', {});
  if (d.error) { say($('upmsg'), false, human(d.error), d.error); return; }
  const label = {'up-to-date':'Up to date', 'update-available':'Update available', 'local-edits':'Changed on this computer', 'error':"Couldn't check"};
  const res = d.results || [];
  say($('upmsg'), true, res.length ? 'Checked ' + res.length + ' skill(s). Nothing was changed.' : 'No skills come from an online source.');
  for (const s of res) box.append(el('div', {className:'box'}, el('b', {textContent: s.name + ': ' + (label[s.status] || s.status)}), el('code', {textContent: s.error || s.source || ''})));
}));

async function loadAutoUpdate() {
  const d = await api('GET', '/api/auto-update'); if (d.error) return;
  $('autoupd').checked = !!d.enabled;
  $('autoupdmsg').textContent = d.last_run ? 'Last automatic update: ' + new Date(d.last_run).toLocaleString() + ' — v' + String(d.version).replace(/^v/, '') : 'Checks once a day. Open sessions are never interrupted.';
}
$('autoupd').addEventListener('change', async () => {
  const res = await api('PUT', '/api/auto-update', {enabled: $('autoupd').checked});
  if (res.error) say($('autoupdmsg'), false, human(res.error), res.error); else loadAutoUpdate();
});
loadConfig(); loadModels(); loadMcps(); loadBrowse(); loadSkills(); loadAutoUpdate();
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
	Description string      `json:"description"`
	Tier        string      `json:"tier"`
	Selected    bool        `json:"selected"`
	URLRequired bool        `json:"url_required"`
	URL         string      `json:"url,omitempty"`
	Env         []mcpEnvRow `json:"env,omitempty"`
	Source      string      `json:"source,omitempty"`
	Optional    bool        `json:"optional,omitempty"`
}

// loadTokenBankMCPs registers the internal MCP servers TokenBank serves to
// this key, so CatalogByID resolves them. Failures leave the list empty.
// A var so tests can stand in a TokenBank list.
var loadTokenBankMCPs = func(cfg *config.UserConfig) {
	if cfg.TokenBankURL == "" || cfg.TokenBankAPIKey == "" {
		mcppkg.SetRemoteEntries(nil)
		return
	}
	var es []mcppkg.CatalogEntry
	tokenBankOptional = map[string]bool{}
	for _, m := range fetchTokenBankMCPs(cfg.TokenBankURL, cfg.TokenBankAPIKey) {
		if m.ID == "" || m.URL == "" {
			continue
		}
		es = append(es, mcppkg.CatalogEntry{ID: m.ID, Name: m.Name, Description: m.Description, Type: "remote", URL: m.URL, Tools: m.Tools, Source: "tokenbank"})
		tokenBankOptional[m.ID] = m.Optional()
	}
	if len(es) == 0 {
		if os.Getenv("YWAI_DEBUG") != "" {
			fmt.Fprintln(os.Stderr, "debug: tokenbank served no internal MCP servers (offline or older TokenBank)")
		}
	}
	mcppkg.SetRemoteEntries(es)
}

// tokenBankOptional marks which loaded TokenBank ids are opt-in.
var tokenBankOptional = map[string]bool{}

// fetchTokenBankMCPs is tokenbank.FetchMCPs; a var so tests stub TokenBank.
var fetchTokenBankMCPs = tokenbank.FetchMCPs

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
		r := mcpRow{ID: e.ID, Name: e.Name, Description: e.Description, Tier: tier[e.ID], Selected: selected[e.ID], URLRequired: e.URLRequired}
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
	optIn := map[string]bool{}
	for _, id := range cfg.TokenBankMCPsOptIn {
		optIn[id] = true
	}
	for _, e := range mcppkg.RemoteEntries() {
		// Required = always installed by setup/update; optional = user choice.
		opt := tokenBankOptional[e.ID]
		rows = append(rows, mcpRow{ID: e.ID, Name: e.Name, Description: e.Description, Tier: "tokenbank", Selected: !opt || optIn[e.ID], Source: e.Source, Optional: opt})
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
		loadTokenBankMCPs(cfg)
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
		if cfg, err := config.LoadConfig(); err == nil {
			loadTokenBankMCPs(cfg)
		}
		want := map[string]bool{}
		optIn := []string{}
		for _, id := range body.MCP {
			id = strings.TrimSpace(id)
			if _, known := mcppkg.CatalogByID(id); !known && !wiredByYwai[id] {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("unknown MCP id %q", id)})
				return
			}
			if e, _ := mcppkg.CatalogByID(id); e.Source == "tokenbank" {
				if tokenBankOptional[id] {
					optIn = append(optIn, id)
				}
				continue // required ones are managed by setup/update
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
			if e, _ := mcppkg.CatalogByID(id); !want[id] && e.Source != "tokenbank" {
				_ = removeMCPFromAgents(id)
			}
		}
		var kept []string
		if body.MCP != nil {
			kept = []string{}
		}
		for _, id := range body.MCP {
			if want[strings.TrimSpace(id)] {
				kept = append(kept, strings.TrimSpace(id))
			}
		}
		cfg.MCP = kept
		sort.Strings(optIn)
		optInChanged := !slices.Equal(optIn, sortedCopy(cfg.TokenBankMCPsOptIn))
		if optInChanged {
			cfg.TokenBankMCPsOptIn = optIn
		}
		if err := config.SaveConfig(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if optInChanged {
			syncTokenBankMCPs(cfg, detectAgentsForUI(), false)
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

// handleUIAutoUpdate reads and toggles the daily auto-update; turning it off
// removes the scheduled job right away.
func handleUIAutoUpdate(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	switch r.Method {
	case http.MethodGet:
		st := loadAutoUpdateState()
		out := map[string]any{"enabled": cfg.AutoUpdateEnabled()}
		if !st.LastRun.IsZero() {
			out["last_run"], out["version"] = st.LastRun, st.Version
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPut, http.MethodPost:
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
			return
		}
		cfg.AutoUpdate = &body.Enabled
		if err := config.SaveConfig(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		applyScheduler(cfg, false)
		writeJSON(w, http.StatusOK, map[string]any{"saved": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func sortedCopy(in []string) []string {
	out := slices.Clone(in)
	sort.Strings(out)
	return out
}

// uiAlreadyRunning reports whether a ywai UI answers at url.
func uiAlreadyRunning(url string) bool {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url + "/api/config")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
