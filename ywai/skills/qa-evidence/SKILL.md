---
name: qa-evidence
description: "Run BDD scenarios and file the proof. Trigger: executing scenarios, test evidence, screenshots, QA results on a work item."
---

# QA Evidence

A scenario run that leaves nothing behind is a claim, not a result. This is how to run one so the outcome survives the session: what to capture, where to put it, and how to file it against the work item.

Before the run, read `.ywai/app-guide.md` in the project (skill: `app-guide`) for the launch command, sign-in, and never-do list.

## Pick the instrument per scenario

Read the `Then`. Whatever it asserts is what you must observe — that decides the tool, not habit.

| The `Then` asserts | Run it as | Why |
|---|---|---|
| A status code, payload, or persisted record | HTTP call | A browser adds a rendering layer between you and the assertion, and every flake it brings is yours to debug |
| Something the user sees, reaches, or is told | Browser + Jev | Drive Given/When in the browser; `jev_check_page` scores the Then. You do not invent that PASS |
| A log line, metric, or emitted event | Trigger it any way, assert on the log/metric | The UI may look fine while the side effect never fired |

### UI Then is Jev's

For a visible Then: take the accessibility snapshot, call `jev_check_page` with that snapshot and the Then verbatim, and file Jev's line (`PASS`/`FAIL` + probability) next to the screenshot. A UI PASS without that line is a claim. A missing key or a failed Jev call is not PASS — it is BLOCKED. Load the `jev-gate` skill. Do not override Jev's number.

Never assert on a fixed sleep. Wait for the condition — see `playwright-e2e-testing` → Waiting.

## Evidence layout

One directory per run, referenced by path in every report:

```
.evidence/<run-id>/
  report.md                       verdict per scenario + failure detail
  <scenario-slug>.png             the screenshot at the assertion
  <scenario-slug>.before.png / .after.png  re-run proof pair (Findings section)
  <scenario-slug>.jev.md          Jev Then line (UI scenarios only)
  <scenario-slug>.http            request and response for API scenarios
  <scenario-slug>.log             the log excerpt around a failure
```

**The screenshot goes at the moment of the assertion**, not at the end of the run. A green screen captured afterwards proves the app survived; it says nothing about the step that mattered. For a failure, capture *before* any cleanup or navigation — the state that failed is the evidence, and it is gone one click later.

Name files after the scenario, not `screenshot-1`. Six months from now the name is all anyone has.

### Evidence goes to disk, not into the conversation

Capture straight to a file and cite it by path. Do **not** pull screenshots back into the session to "check" them: an image costs thousands of tokens, a run carries one per scenario, and the request grows until the provider rejects it outright — `HTTP 413`, losing the whole run rather than one step.

Read an image back only to diagnose a specific failure, one at a time. The same goes for page dumps and log tails: capture the whole thing to the file, quote only the lines that carry the failure.

The evidence exists so a person can look at it. You do not have to.

## Logs

Scope every query to the run window. A whole day of logs is not evidence, it is a haystack.

**Local (Docker):**
```sh
docker compose logs --since 5m --no-log-prefix <service>
docker logs --since 5m <container>          # bare container
```

**Shared environment (Grafana MCP):** query Loki over the run window, filtered to the service and to error level first. Widen only if that comes back empty. Check the error-rate and latency panels for the same window — a scenario that passed while the error rate tripled is a finding too.

If nothing is containerised and there is no aggregator, say where the logs actually are rather than reporting none.

## Filing QA feedback on the work item

Results belong on the ticket, not only in the chat. Use the `ado` skill.

**Every run gets a comment on the parent work item**: the verdict line per scenario, the run id, and where the evidence lives. Work item comments are HTML — a Markdown summary goes wrapped in `<pre>...</pre>` so the line breaks survive. The `ado` skill's templates reference has the rule.

```sh
ado wi comment <parent-id> --comment "<run summary>"
```

**Every failing scenario gets its own Bug**, child of the same parent:

```sh
ado wi create-child --parent <parent-id> --type Bug --title "<scenario name> fails: <what happened>"
```

One Bug per scenario, never one Bug listing five failures — they get fixed by different people at different times, and a shared ticket closes when the first one is done. The body carries: the scenario as written, expected versus actual, the evidence paths, and the log excerpt.

Do not file a Bug for a scenario that is **blocked** (the environment was down, a dependency was missing). That is not a defect in the change; report it as blocked and say what stopped it.

If work item creation is disabled for the project, put the same content in the report and say the Bugs were not filed.

## Findings: fingerprints, repeats, reopens

**Before/after pairs.** When a fix re-runs a previously red scenario, keep the earlier screenshot and add the new one: `<scenario-slug>.before.png` and `<scenario-slug>.after.png`. `report.md` links both and states what changed. The pair is the proof; one green screenshot alone is a claim.

**Finding fingerprint.** Every filed failure carries a stable fingerprint of the form `rule|screen|cause` — lowercase, hyphen-free, pipe-separated (`stock|pdp|price shows zero`). It goes into `report.md` and into every Bug built from it. Titles drift between runs; the fingerprint is what stays comparable.

**Occurrence counting.** A repeat finding whose fingerprint matches an already-filed Bug adds one occurrence to that Bug, with the new evidence path. It does not open a new Bug. Five runs, one fingerprint, one Bug with five occurrences.

**Regression reopen.** A closed Bug whose fingerprint fails again in a later run is reopened as a regression, with the new run-id referenced. It is never filed as a new Bug — the reopen is the regression signal.

## What not to do

- Do not edit, relax or skip a scenario to make it pass. It removes the signal and leaves the bug.
- Do not report `PASS` for a step you could not observe. That verdict is `BLOCKED`.
- Do not summarise away a failure ("minor rendering issue"). Record what happened; severity is someone else's call.
