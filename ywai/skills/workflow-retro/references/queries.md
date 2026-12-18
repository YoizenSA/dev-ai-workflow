# Queries — what to run for each question

Save every output under `/tmp/retro-YYYYMMDD/`. Open `opencode.db` read-only (`sqlite3 -readonly`).

## Sessions: who did what, how much

```sql
-- sessions in the window (ms epoch), newest first
select id, title, directory, time_created from session_v2
where time_created > (strftime('%s','now','-7 days') * 1000)
order by time_created desc;
```

Join messages/parts for agents, models, tool calls, turns and cost. Check the column names with `.schema session_v2` first: they change between OpenCode releases.

## Memory: does recall work

Call the Engram MCP tools directly: `mem_search` with each symptom, `mem_context` for the project. A symptom with real past work and no hit is a recall miss; a miss on a long prompt is the interesting one.

## Git: objective human-feedback proxy

```bash
git log --since=7.days --oneline --grep="fix\\|revert\\|retry" > git-fixes.txt
git log --since=7.days --oneline -- <hot-path> > git-hotspot.txt
```

Until session close-tags exist (`ok / retrabajo / alucinó / pidió-de-más / lento`), reverts + fixups are the signal.

## Freshness check (do this first)

The live server writes `session_v2`; the legacy `session` table is v1-era and goes stale. If analytics numbers disagree with raw counts, the reader is on the wrong schema — report it as finding #1, it blinds the whole retro:

```sql
-- row counts per schema (open opencode.db read-only)
select (select count(*) from session_v2), (select count(*) from session);
-- max session date per schema (ms epoch)
select max(time_created) from session_v2;
select max(time_created) from session;
```

If `session_v2` is current and analytics shows days-old data, say so in the report header and do not draw session conclusions.

## Windows (PowerShell)

- Never giant inline one-liners with nested quotes: the parser breaks (`TerminatorExpectedAtEndOfString`). Write `collect.ps1` in the bundle dir and run it.
- `Out-File -Encoding utf8NoBOM` always. Plain `utf8` writes BOM and breaks `json.load`.
- Python must open with `encoding='utf-8-sig'`.
