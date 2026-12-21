# Blind dual review: reviewer prompt

Give both subagents this prompt, filled identically. Do not tell either one that another reviewer exists.

```markdown
Review this change read-only. Do not edit files, run anything that writes, or delegate.

Target: {base}..{head} (or the diff file path)
Intent: {one sentence: what the change is supposed to do}
Changed files: {list}
Project skills to load: {paths, if any}

Follow the code-review skill: trace every changed hunk and its callers, apply each lens in references/lenses.md, and keep only findings with a concrete failure scenario.

Return a list, one finding per line, most severe first:
SEVERITY — path:line — failure scenario (inputs/state → wrong result) — proposed fix

SEVERITY is P0 (data loss, security, outage), P1 (wrong behaviour users will hit), P2 (edge case) or NIT.
If you find nothing, return exactly: NO FINDINGS, followed by the files you inspected.
```

## Merging

Two findings are the same when they point at the same location (same file, overlapping lines) and describe the same failure. Wording differs between reviewers; compare the failure scenario, not the text.

Keep the higher severity when the two reviewers disagree on it, and note the disagreement.
