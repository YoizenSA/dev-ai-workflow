# ywai — One command to set up your AI dev environment

## Overview

**ywai** is a CLI wrapper around [gentle-ai](https://github.com/Gentleman-Programming/gentle-ai) that adds:

- Extra skills not in gentle-ai (React 19, Angular, Tailwind 4, TypeScript, etc.)
- One-command install + update workflow

**What ywai does NOT do**: reimplement gentle-ai. It **delegates** to `gentle-ai install`, `gentle-ai sync`, etc.

---

## Quick Start

```bash
# Install ywai (macOS / Linux)
curl -fsSL https://github.com/Yoizen/dev-ai-workflow/releases/latest/download/install.sh | bash

# Or install from a source checkout
cd ywai
bash scripts/prepare-embedded.sh
go install -tags embedded ./cmd/ywai

# Full install: gentle-ai + ecosystem + extra skills
ywai install

# Preview changes
ywai install --dry-run

# Specific agent with preset
ywai install --agent opencode --preset full-gentleman

# Update everything
ywai update
```

---

## Local Development

The `dev.sh` script wraps all local build/test workflows so you don't have to remember the commands.

### Subcommands

| Subcommand | What it does | When to use |
|---|---|---|
| `test` | Run all tests (`go test ./... -v`) | Before every commit |
| `test-ui` | Run only control-server UI tests (`go test ./internal/control/... -v`) | After touching UI/server code |
| `build` | Quick build WITHOUT embedded data | Fast iteration during dev |
| `build-full` | Full build WITH embedded skills/agents | Before pushing |
| `install` | Build-full + install to `$GOPATH/bin/ywai` | To test with opencode |
| `lint` | Same Go lint as CI (`go vet` + golangci-lint) | Before commit, or when CI lint is red |
| `hooks` | Install git hooks so lint fails locally | Once per clone |
| `check` | Full pipeline: lint → test → build-full → verify → install | **Before pushing to main** |
| `ui` | Build + install + start the control UI on port 5768 | To visually test the UI |
| `watch` | Hot reload: air rebuilds `ywai-dev.exe` + restarts the server on every `.go` change | Go dev loop |
| `web` | Vite dev server with HMR on port 3000, API proxied to 5768 | Frontend dev loop |
| `docker-matrix [dry\|net\|nightly]` | Docker lifecycle matrix for install/update/uninstall (default dry; skips cleanly without Docker) | Testing install lifecycle |
| `mcp-test` | Build + install + send test JSON-RPC to MCP daemon | After changing MCP protocol |
| `version` | Print the current dev version string | Debug |
| `help` | Show all available subcommands | Reference |

### Typical workflows

**Once per clone (lint before commit/push, same gate as CI):**
```bash
bash scripts/install-hooks.sh
```

**Before every commit:**
```bash
cd ywai && bash scripts/dev.sh check
```

**Quick iteration loop (no embedded):**
```bash
cd ywai && bash scripts/dev.sh build
```

**Testing UI changes:**
```bash
cd ywai && bash scripts/dev.sh test-ui
```

**Visual UI testing:**
```bash
cd ywai && bash scripts/dev.sh ui
# Opens http://localhost:5768
```

**Hot reload dev loop (exe + web):**
```bash
cd ywai && bash scripts/dev.sh watch   # terminal 1: rebuilds + restarts the server on .go changes
cd ywai && bash scripts/dev.sh web     # terminal 2: vite HMR on http://localhost:3000
```
The dev server (`ywai-dev.exe`, no embedded tag) serves the web UI from
`internal/control/web/dist`, so frontend edits need only a browser refresh;
`.go` edits are what trigger rebuild+restart. With the vite dev server
(`web`), frontend edits are live without refresh (`/api` and `/ws` proxy to
5768). One-time setup: `go install github.com/air-verse/air@latest`.

**Rebuild + re-seed after editing skills/agents (Windows dev machine) — the
sequence that works, in this order:**
```bash
# 1. Stop the watcher (air) first: it holds handles over ywai/cmd/ywai/embedded_data
#    and prepare-embedded.sh dies with "Device or resource busy".
# 2. Rebuild the binary with the new embedded data. Call Git Bash explicitly:
#    plain `bash` here is WSL and feeds /mnt/d/... paths to Windows npm (ENOENT).
cd ywai && '/c/Program Files/Git/bin/bash.exe' scripts/dev.sh install
# 3. Re-seed: dev.sh install only replaces the binary; agents read SEEDED COPIES in
#    ~/.config/opencode/skills/. --agent is required non-interactively; the agent id
#    is `opencode` even though the binary is opencode2.exe (`opencode2` is NOT valid).
ywai install --agent opencode
# 4. Verify the seed instead of trusting the exit:
grep -c "<pre>" ~/.config/opencode/skills/ado/SKILL.md   # grep whatever you changed
# 5. Hot reload back on (air rebuilds ywai-dev.exe; serve kills whoever holds 5768).
'/c/Program Files/Git/bin/bash.exe' scripts/dev.sh watch
```

Gotchas learned the hard way:

- The install can take >10 min through an agent tool pipe and report a false
  timeout — check the outcome (binary version, seeded files), not the exit code.
- A `ywai.exe serve --no-update` process alive after install is the control
  server the installer restarted, not a hung build.
- In dev mode `ywai-dev.exe` reads skills from disk; it is the seeded copies
  under `~/.config/opencode/skills/` that lag behind until step 3.
- Start `watch` DETACHED when an agent does it: a background shell is a child
  of the agent session, and an opencode server restart cancels it (watch died
  this way twice). Durable variant, logging to gitignored `ywai/tmp/`:
  `Start-Process 'C:\Program Files\Git\bin\bash.exe' -ArgumentList './scripts/dev.sh','watch' -WorkingDirectory <ywai-root> -WindowStyle Hidden -RedirectStandardOutput tmp/air-watch.log -RedirectStandardError tmp/air-watch.err`.
  After a crash+relaunch, TWO `air` processes can coexist and race on the next
  rebuild — `Get-Process air | Stop-Process -Force` before starting a new one.

### Notes

- The script auto-detects the project root (looks for `go.mod` with module `github.com/Yoizen/dev-ai-workflow/ywai`), so you can run it from any subdirectory
- Two build modes exist: `build` (fast, reads skills from disk) vs `build-full` (bundles skills into the binary, like production)
- After `install`, restart your AI agent (opencode, etc.) to pick up the new binary

---

## Commands

| Command | Description |
|---------|-------------|
| `ywai install` | Install gentle-ai + ecosystem + all extra skills |
| `ywai update` | Upgrade gentle-ai + re-seed + re-link skills |
| `ywai skills` | List available extra skills |
| `ywai agents` | List detected AI agents |
| `ywai doctor` | Run gentle-ai health check |

### Install flags

| Flag | Description |
|------|-------------|
| `--agent, -a` | Specific agent (auto-detects if omitted) |
| `--dry-run` | Preview changes without applying |
| `--mcp` | Install Microsoft Learn MCP (for opencode) |
| `--ponytail` | Install ponytail (YAGNI / minimal-code): OpenCode plugin array + Claude Code marketplace; default on (`--ponytail=false` to skip) |

---

## Supported Agents

| Agent | ID | Detection |
|-------|----|-----------|
| OpenCode | `opencode` | Binary in PATH |
| Claude Code | `claude-code` | Binary in PATH |
| Cursor | `cursor` | Binary in PATH |
| Gemini CLI | `gemini-cli` | Binary in PATH |
| VS Code Copilot | `vscode-copilot` | Binary in PATH |
| Codex | `codex` | Binary in PATH |
| Kimi Code | `kimi` | Binary in PATH |
| Qwen Code | `qwen-code` | Binary in PATH |
| Antigravity | `antigravity` | Config dir `~/.gemini/antigravity/` |
| Kiro IDE | `kiro-ide` | Binary in PATH |
| OpenClaw | `openclaw` | Binary in PATH |
| Trae IDE | `trae-ide` | Config dir `~/.trae/` |
| Windsurf | `windsurf` | Config dir `~/.codeium/windsurf/` |
| Pi | `pi` | Binary in PATH |
| Oh My Pi (OMP) | `omp` | Binary `omp` in PATH or `~/.omp/agent/` |

---

## Project Structure

```
ywai/
├── agents/               # Pre-configured agent profiles
│   ├── core/             # The 9 default-installed agents + scenario-runner (workflow persona)
│   │   └── <role>/       # Each agent: AGENT.md + permissions.json + skills.txt
│   ├── planning/         # Workflow personas (planner-draft, planner-scout)
│   ├── qa-exploratory/   # Workflow personas (verification/exploratory orchestrators, …)
│   ├── sections/         # Shared prompt sections appended at build time
│   ├── groups.json       # Group manifest driving installation
│   └── delegations.json  # Delegation rules + prompt rules per agent
├── cmd/ywai/             # CLI entry point
├── internal/
│   ├── agent/            # Agent detection (15 supported agents)
│   ├── agents/           # Profile loader, installers, delegations
│   ├── control/          # Unified web server (config API + missions + workflows)
│   ├── gentlai/          # gentle-ai wrapper (install, sync, upgrade, doctor)
│   ├── skills/           # Symlink extra skills to agent dirs
│   ├── workflows/        # Workflow Studio: model, store, validator, exporter
│   └── config/           # Paths, constants
├── skills/               # Extra skills not in gentle-ai
│   ├── angular/
│   ├── biome/
│   ├── devops/
│   ├── dotnet/
│   ├── git-commit/
│   ├── playwright/
│   ├── react-19/
│   ├── typescript/
│   └── yz-ui/
├── go.mod
├── .goreleaser.yaml
├── AGENTS.md
└── README.md
```

---

## Workflow Studio

A visual multi-agent workflow editor that designs workflows on a React Flow canvas and **exports them to opencode's native primitives**.

**Where it lives:** the `/workflows` route in the control UI (`http://localhost:5768/workflows`).

**How it works:**

1. **Design** a workflow on the canvas: drag nodes (SubAgent, AskUserQuestion, Prompt, If/Else, Switch, Skill, MCP, Group) from the palette and connect them.
2. **Edit** each node's fields in the side panel (system prompt, task prompt, tools, model, options, conditions…).
3. **Validate** the graph (structural rules: one start/end, no cycles, field limits, reachability).
4. **Export** to opencode — the workflow becomes real, runnable artifacts:

| Workflow element | opencode primitive | Output |
|---|---|---|
| Whole workflow (entry point) | Slash command | `~/.config/opencode/commands/<name>.md` (invoked as `/<name>`) |
| Orchestrator persona | Agent | `~/.config/opencode/agents/<name>-orchestrator.md` (Mermaid diagram + execution steps; delegates via native `task` tool) |
| `subAgent` nodes | Agents | `~/.config/opencode/agents/<name>-<slug>.md` (system prompt + permissions + task) |
| `askUserQuestion` / `ifElse` / `switch` | Routing instructions | embedded in the orchestrator's prompt body |

**Source of truth vs. generated output** (mirrors the agents profile split):
- Source (editable JSON): `~/.ywai/workflows/<name>.json`
- Generated (what opencode reads): `~/.config/opencode/{commands,agents}/`

**Import:** paste or upload a `workflow.json` — the format round-trips on re-export. Missing start/end nodes are added automatically.

**Backend:** `internal/workflows/` (model, store, validator, exporter, importer) + `internal/control/workflows.go` (REST API at `/api/workflows`).

---

## Available Skills

| Skill | Domain |
|:---|:---|
| `angular` / `yz-ui` | Frontend: Angular, Yoizen design system |
| `tdd` / `testing-expert` / `playwright-e2e-testing` / `condition-based-waiting` | Testing: TDD loop, test quality, E2E, anti-flaky |
| `devops` / `docker` | Azure Pipelines, Helm, Kubernetes, Dockerfiles |
| `git-commit` | Commits and branching |
| `delegate-opencode2` | Delegate a bounded task to the local `opencode2` CLI, then verify it |
| `ado` | Azure DevOps PRs and work items via the `ado` CLI |
| `codebase-design` / `diagnosing-bugs` / `improve-codebase-architecture` | Module design, bug diagnosis, architecture review |
| `adr-skill` / `diks` / `writing-great-skills` | ADRs, infra notes, skill authoring |
| `learn-ywai` / `teach` / `i-have-adhd` | Operate and learn ywai; output shaping |

Full list with triggers: `docs/src/content/docs/skills/reference.mdx`. Every skill dir needs a `.ywai-extra` marker or `ywai install` skips it and the cleanup pass deletes it.

---

## Pre-configured Agents

Role-based agent profiles in `ywai/agents/`. Each has a system prompt (`AGENT.md`), tool permissions (`permissions.json`), and linked skills (`skills.txt`). Default install ships the 9 core agents; workflow personas become agents when their seed workflow exports.

| Agent | Role | Best For |
|:------|:-----|:---------|
| `orchestrator` | Technical Lead | The only hub: receives goals, delegates, ships (solo/thin/full modes); plans architecture and UI specs itself |
| `ask` | Research & Q&A | Quick questions, explanations, research, analysis |
| `dev` | Developer | Implementation, coding, debugging, refactoring |
| `qa` | QA Engineer | Test strategy, writing tests, coverage analysis |
| `advisor` | Second Reviewer | Reviews each turn of the main agent (not invoked directly) |
| `reviewer` | Code Reviewer | PR reviews, bug finding, security audits |
| `devops` | DevOps Engineer | CI/CD, deployments, Docker, K8s, monitoring |
| `finder` | Codebase Explorer | The universal scout: locate code, map blast radius (read-only) |
| `planning` | Planning | Plan mode: research → clarify → draft plan → approval gate |

### Agent Composability

```
orchestrator is the only hub: every subagent reports back to it.
finder is the universal scout (all exploration, including QA).
dev → qa / finder; qa → reviewer.
```

---

## GitHub

- Issues: https://github.com/Yoizen/dev-ai-workflow/issues
- Repository: https://github.com/Yoizen/dev-ai-workflow
- Upstream: https://github.com/Gentleman-Programming/gentle-ai

<!-- trail:start -->
## Trail — repo context graph

This repo is indexed in `.trail/cache/`: small linked markdown nodes that explain each
system and carry exact file:line spans, kept in sync with the code through git.

For ANY task here — understanding how something works, finding where code lives,
or scoping a change — get context from the graph before grepping or opening
source files. Re-ask freely (it's cheap) and reuse literal identifiers you
already have (symbol, error string, file name) as the query. New to this repo?
Run `trail map` first — a token-budgeted orientation (dir clusters, hubs,
hotspots), no LLM, no key.

- Run `trail ask "<your question>" --source` → ranked nodes with the relevant
  code spans inlined (each hit's ≤8-line crux by default; `--full` for whole
  definitions when the crux isn't enough). Match the tool to the task shape:
  for understanding or editing, the top node IS the answer — cite its
  `covers:` file:line spans and edit straight from `--source`. For
  exhaustive tasks ("every occurrence / every caller of this pattern"), ranked
  results are top-N, not complete — run `trail grep "<literal>"` instead
  (exhaustive over indexed files, grouped by enclosing symbol), falling back
  to raw `grep -rn` only for unindexed files.
- `trail skeleton <file>` → every definition's signature + span, ~10× cheaper
  than reading the file; use it to skim an API surface.
- `trail callers <symbol>` gives precomputed, exact edges — who calls this.
  Add `--direction out` for what it calls, or `--depth N` to walk
  transitively for the full blast radius. For structural questions, skip
  ranking and use this directly.
- Or browse: `.trail/cache/INDEX.md` lists every node; follow the links.
- Monorepos and folders of multiple repos rank fairly across sub-projects —
  hits carry `[scope/]` labels naming which one they're from. Narrow with
  `trail ask "<task>" --in <scope>/` once you know where you're working.

If a returned span is truncated ("+N more lines"), open the file at that exact
range before finalizing. Only open source files when a node genuinely lacks a
needed detail, and then at the exact file:line the node points to — never
re-read whole files.

After big code changes, refresh the graph with `trail build` (deterministic,
no API key, $0).
<!-- trail:end -->
