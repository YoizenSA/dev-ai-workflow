---
name: code-review
description: "Review a diff for proven defects; blind dual review mode. Trigger: code review, review this PR/diff, judgment day."
---

# Code Review

A review exists to catch what would ship broken. Its unit is the **failure scenario**: concrete inputs or state → the wrong result, crash, leak or outage. A finding with a failure scenario is a defect; without one it is a preference — drop it or mark it a nit. This one rule is what keeps a review short, credible and actionable.

Review the **diff**, not the codebase: report what this change introduces or worsens. A pre-existing problem earns at most one suggestion.

Output format, severities and routing belong to the `reviewer` agent when it runs this; otherwise use the one-line format in step 5. For Azure DevOps PRs, fetch and post through the `ado` skill (`references/workflows.md` → "Code review a PR").

## Steps

1. **Scope.** Get the full diff and the intent behind it: `git diff <base>...HEAD` (or `ado pr diff <id> --hunks`, `gh pr diff <id>`), plus the ticket, PR description or the user's ask.
   *Done when* you can state in one sentence what the change is supposed to do, and you hold the complete list of changed files.

2. **Trace.** Read every changed hunk in its surrounding code, then walk outward: callers of every changed signature, every consumer of a changed return value, config or schema. Prefer `trail callers <sym>` / `trail grep` over grep when available.
   *Done when* every changed file was opened and every changed public symbol has its callers checked. "Looks fine" on a file you did not open is premature.

3. **Hunt.** Run each lens in [references/lenses.md](references/lenses.md) over the traced change. For every candidate, write its failure scenario before anything else; if you cannot, it is not a defect.
   *Done when* every lens was applied to every changed file — a lens that found nothing is recorded as clean, not skipped.

4. **Verify.** Re-read the exact code path for each blocking candidate (P0/P1) and try to prove it wrong: a guard upstream, a test that already covers it, a caller that never passes that input. Run the relevant test or a read-only check when you can. Keep what survives; set confidence from what you actually observed.
   *Done when* every blocking finding was either confirmed or downgraded.

5. **Report.** Rank by what it costs to ship (data loss and auth holes first), at most 12 findings; over budget keep the most severe and close with `(+N minor findings omitted)`. One finding per line: **what — where (`file:line`) — failure scenario — fix**. Split blocking from non-blocking; formatter/linter issues are never blocking. Close with the QA angle: what a tester should exercise, one line each.
   *Done when* every finding has a location, a failure scenario and a fix — see [references/findings.md](references/findings.md) for the bar.

Never edit code, commit or post comments during a review unless the user asks; print the review first.

## Blind dual review mode

Use on request (judgment day, dual review, adversarial review, juzgar) or for a high-risk change, conflicting review signals, or a second opinion the ordinary review cannot settle. It replaces the ordinary single review for that target; never run both. Adapted from gentleman-programming's `judgment-day` (Apache-2.0); diverges from upstream.

#Judgment Day is a standalone developer tool: judges run whenever asked, on any runtime, and need no review transaction, runtime identity, or delivery-receipt machinery to start. It replaces ordinary 4R as the adversarial method for that target; never run both.

### Hard Rules

- Resolve matching project skills before starting and pass the same paths to both judges (`jd-judge-a`, `jd-judge-b`) and the fix actor (`jd-fix-agent`).
- Build one complete immutable target, then launch two blind read-only judges in parallel with identical scope and criteria.
- Each judge returns one neutral findings result and terminates. Wait for both; never accept a partial judgment.
- Never launch `review-refuter`; two-judge agreement is the corroboration mechanism.
- Only the parent orchestrator merges/persists findings, launches the fix actor (`jd-fix-agent`), and launches scoped re-judgment.
- Fix only severe findings confirmed by both judges. WARNING/SUGGESTION rows remain `info`.
- Permit at most two fix rounds and two scoped re-judgments. Re-judgment sees only the frozen ledger plus fix delta and may record fix-caused defects.
- The only terminal verdicts are `APPROVED | ESCALATED`; never reset or extend an exhausted round budget.
- A judgment issues no receipt and carries no delivery authority: it satisfies no commit, push, PR, or release gate. When the caller explicitly wants ordinary negotiated review for the same target, run it as its own step; neither outcome authorizes delivery, which remains under ordinary repository policy.

### Decision Gates

| Condition | Action |
|---|---|
| Target unclear | Ask one scope question and stop. |
| Both judges confirm severe finding | Ask before round-one correction; then use the bounded fix actor. |
| One judge reports it | Record suspect; do not auto-fix. |
| Judges contradict | Escalate for explicit human decision. |
| Scoped re-judgment fails before round two | Parent may launch the final bounded fix round. |
| Any issue remains after round two | Escalate and stop. |

### Execution Steps

1. Build the complete immutable target and freeze the scope both judges will inspect.
2. Launch both read-only judges in parallel (`jd-judge-a`, `jd-judge-b`) against the same immutable target.
3. Merge findings into the frozen ledger and persist it through the selected artifact store.
4. Ask before round-one correction; run the fix actor (`jd-fix-agent`) only for confirmed severe IDs.
5. Run both judges again (`jd-judge-a`, `jd-judge-b`) only over the frozen ledger plus immutable fix delta.
6. Repeat once at most, then run independent final verification and return the terminal verdict.

### Output Contract

Return target identity, round, confirmed/suspect/contradiction/INFO counts, correction work units, scoped re-judgment result, artifact references, skill resolution, and exactly one final `JUDGMENT: APPROVED ✅` or `JUDGMENT: ESCALATED ⚠️`.

Judge/fix prompts and verdict shape: [references/blind-dual-review.md](references/blind-dual-review.md).
