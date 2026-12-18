# ywai — One command to set up your AI dev environment

`ywai setup` plus a TokenBank key is the whole product: it configures OpenCode
and Claude Code with the TokenBank provider, wires the default MCP servers,
copies ywai's extra skills, and installs the optional `reviewer` agent.

---

## Quick Start

### With the installer

```powershell
# Windows (PowerShell)
irm https://github.com/Yoizen/dev-ai-workflow/releases/latest/download/install.ps1 | iex
```

```bash
# macOS / Linux
curl -fsSL https://github.com/Yoizen/dev-ai-workflow/releases/latest/download/install.sh | bash
```

### With Go from a cloned repo

```bash
cd ywai
bash scripts/prepare-embedded.sh
go install -tags embedded ./cmd/ywai
```

### Usage

```bash
ywai setup                    # Interactive: TokenBank key, MCP opt-ins, everything else
ywai setup --dry-run          # Preview changes without applying
ywai setup --agent opencode   # Set up a specific agent only
ywai setup --url <url> --key <key>   # Non-interactive (or YWAI_TOKENBANK_URL / YWAI_TOKENBANK_KEY)
ywai update                   # Self-update + re-apply managed state
ywai skills                   # List extra skills
ywai mcp list                 # MCP servers: selection, tier, installed state
ywai doctor                   # Health check (add --fix to clean up + re-apply)
ywai ui                       # Minimal web UI: TokenBank key, MCPs, skills
```

`ywai install` still works as a hidden alias of `ywai setup` (deprecated for
one release), together with `ywai tokenbank setup|configure` and `ywai serve`.

---

## Commands

| Command | Description |
|---------|-------------|
| `ywai setup` | One-command setup: TokenBank, MCPs, skills, reviewer profile |
| `ywai update` | Self-update + re-apply everything ywai manages |
| `ywai skills` | List available extra skills |
| `ywai agents` | List detected AI agents |
| `ywai doctor` | Read-only health check; `--fix` = cleanup + re-apply |
| `ywai mcp` | List / add / remove / auth MCP servers |
| `ywai ui` | Minimal foreground web UI (port 5768) |
| `ywai uninstall` | Remove what ywai installed; `--purge` also deletes `~/.ywai` |

### Setup flags

| Flag | Description |
|------|-------------|
| `--agent, -a` | Specific agent (auto-detects if omitted) |
| `--dry-run` | Preview changes without applying |
| `--url` | TokenBank URL (default: `https://tokenbank.local.ysocial.net`) |
| `--key` | TokenBank API key (prefer the hidden prompt or `YWAI_TOKENBANK_KEY`) |
| `--ponytail` | Install ponytail (YAGNI / minimal-code plugin); default on (`--ponytail=false` to skip) |
| `--trail-build` | Also install the trail-build plugin (first trail graph build) |

### Configuration

Everything lives in `~/.ywai/config.yaml` (mode 0600). Edit it by hand or from
the UI; setup writes it for you:

```yaml
tokenbank_url: https://tokenbank.local.ysocial.net
tokenbank_api_key: <your-key>
agents: []                     # empty = auto-detect
mcp: [engram, trail, context7] # installed MCP servers
vision_model: ""               # vision-bridge model preference (empty = auto)
claude_code_tokenbank: false   # opt-in: use TokenBank for Claude Code too
```

---

## What setup does

1. **TokenBank**: prompts for the URL (default `https://tokenbank.local.ysocial.net`)
   and the API key, then writes the provider into opencode.json, pi and omp.
2. **MCPs**: defaults `engram` (memory), `trail` (repo context graph) and
   `context7` (library docs). Opt-ins offered during setup: `grafana`, `jam`,
   `chrome-devtools`. Everything else is available via `ywai mcp add`.
3. **Claude Code (opt-in)**: answer yes to "Use TokenBank for Claude Code too?"
   and setup writes `ANTHROPIC_BASE_URL` / `ANTHROPIC_AUTH_TOKEN` (plus the
   three tier models) into `~/.claude/settings.json`. Removing the opt-in
   restores your previous env values.
4. **Skills**: ywai's extra skills are copied into the canonical
   `~/.agents/skills` (OpenCode reads it natively; Claude Code via links).
5. **Reviewer agent**: the only profile ywai ships. Optional by design — you
   invoke it on purpose for fresh-context code review. Never a default, never
   forced.
6. **Companion CLIs**: `ado` and `trail` are installed globally (non-fatal).
7. **Cleanup**: artifacts from older ywai releases (retired agents, workflows,
   plugins, config keys) are removed automatically on every setup/update.

---

## Supported Agents

Profile install + TokenBank + MCPs: **opencode** (OpenCode 2), **claude-code**,
**pi**, **omp**.

Skills-only: cursor, codex and anything else ywai detects.

---

## Extra Skills

`ywai skills` lists everything ywai copies into your agents: TypeScript strict
patterns, React 19, Biome, Angular, .NET, DevOps (Azure Pipelines, Helm, K8s),
Playwright E2E, git-commit conventions, the Yoizen UI design system, and more.

---

## GitHub

- Issues: https://github.com/Yoizen/dev-ai-workflow/issues
- Repository: https://github.com/Yoizen/dev-ai-workflow
