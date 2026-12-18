---
name: learn-ywai
description: "Run and learn ywai: setup, update, MCP, doctor, ui, doc tours. Trigger: ywai mcp, ywai setup, /learn-ywai."
---

# ywai

The human does not run these commands. You do.

## When

Two jobs, one skill:

- **Run** — the user wants an MCP on or off, TokenBank (re)configured, ywai updated or its health checked. Jump to [Commands](#commands).
- **Learn** — the user wants to understand ywai (CLI, agents, skills, workflows) rather than change it. Jump to [Teaching](#teaching).

## Rules

1. **Execute** `ywai …` yourself. Do not paste the command for the user to copy.
2. **List before mutate.** Confirm the id or name exists.
3. After MCP or TokenBank changes, tell them to **restart their agent** (OpenCode, Claude Code, pi, omp).

## Commands

### MCP

```bash
ywai mcp list
ywai mcp enable <id>
ywai mcp disable <id>
ywai mcp auth <id>
```

`disable` keeps the config. `auth` is OAuth (figma, github, gitlab, or any catalog entry with `AuthType=oauth`). Defaults: engram, trail, context7. Opt-in: grafana, jam, chrome-devtools (`ywai mcp add <id>`).

### Setup, update, health

```bash
ywai setup            # TokenBank URL + key, MCP opt-ins, Claude Code opt-in
ywai update           # self-update, then re-apply managed state
ywai doctor           # read-only health check
ywai doctor --fix     # apply the transition cleanup + re-apply
ywai ui               # local UI: TokenBank key, MCPs, extra skills
```

## Done when

The command printed success (`MCP … enabled`, `✓ …`) or you reported the error verbatim.

## Teaching

Reach for this when the user wants to learn, not mutate.

- **Docs are the teacher.** Read only `references/docs/` inside this skill. Every `.mdx` there is readable — index pages, guides, agent pages, all of them. Do not invent commands, flags, or agent names, and do not fetch the website.
- **One page per turn.** Teach that page, then stop. Ask at most one question. Read as many extra pages as the topic needs to prepare, but teach one page at a time.
- **Match the user's language.** The docs are Spanish; reply in the user's language.
- **Escalate to `teach` for courses.** When the user asks for a long course, structured lessons, or the tour outgrows chat, load the `teach` skill and build its workspace (`MISSION.md`, HTML lessons). Use the `references/docs/` pages as the source material there too. For a one-off question, stay in chat.

1. Open [references/curriculum.md](references/curriculum.md).
2. Pick the page: explicit topic, else tour item 1 (or the next unread item if they already started).
3. Read that file from `references/docs/`, plus any page the topic requires (e.g. the named agent page after `agents/index.mdx`).
4. Teach from that page only:
   - Lead with the outcome (what they can do after this).
   - Show the happy path (commands / `@agent` examples from the page).
   - One check question so they retrieve, not just nod.
5. Offer the next curriculum item. Do not dump the rest of the site.

If a page is missing or the read fails, say so and teach only what you successfully read.

```bash
/learn-ywai
/learn-ywai agentes
```
