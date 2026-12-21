---
name: diagnose-ci-failures
description: "Diagnose a failed Azure Pipelines or GitHub Actions run and plan the fix. Trigger: CI red, build failed, check the pipeline."
---

# Diagnose CI failures

Find which step of a CI run failed, pull **only that step's log**, name the cause, and hand back a fix plan. The output is a plan for review, never code changes: a red pipeline is often an environment or flake problem, and editing code before knowing which wastes a round trip.

## 1. Pick the CI system

Read `git remote get-url origin`:

| Remote contains | CI | Go to |
|---|---|---|
| `dev.azure.com` or `visualstudio.com` | Azure Pipelines | step 2a |
| `github.com` | GitHub Actions | step 2b |

Anything else: say which CI you found and stop.

## 2a. Azure Pipelines

Needs `curl` and `jq`. Auth comes from the same PAT the `ado` skill uses: `AZURE_DEVOPS_PAT` (or `ado show` to check it is set). Never print it; pass it through the environment. `ORG` and `PROJECT` come from the remote URL (`https://dev.azure.com/<ORG>/<PROJECT>/_git/<repo>`).

**Find the build.** A PR build runs on `refs/pull/<prId>/merge`; a branch build on `refs/heads/<branch>`. Get the PR id with `ado pr list` (or the user gives it), then:

```bash
curl -sf -u ":$AZURE_DEVOPS_PAT" -G \
  "https://dev.azure.com/$ORG/$PROJECT/_apis/build/builds" \
  --data-urlencode "branchName=refs/pull/$PR/merge" --data-urlencode '$top=5' \
  --data-urlencode "api-version=7.1" \
  | jq -r '.value[] | [.id, .definition.name, .status, (.result // "-"), .startTime] | @tsv'
```

No PR yet: use `branchName=refs/heads/$(git branch --show-current)`. Take the newest build (first row). Still running: report which jobs already failed, which are pending, and suggest waiting.

**Find the failed step.** The timeline lists every stage, job and task with its result and log id:

```bash
curl -sf -u ":$AZURE_DEVOPS_PAT" \
  "https://dev.azure.com/$ORG/$PROJECT/_apis/build/builds/$BUILD/timeline?api-version=7.1" \
  | jq -r '.records[] | select(.result=="failed" or .result=="abandoned" or .result=="canceled")
      | [.type, .name, .result, (.log.id // "-"), (.issues // [] | map(.message) | join(" | "))] | @tsv'
```

Read the `issues` column first; it often names the cause outright. Where to look:

- A **Task** that `failed` with a log id: its log has the real output. Pull it (below).
- A **Job** or **Phase** whose issues carry an agent error (`No space left on device`, `lost communication with the server`, a timeout) while its tasks are `abandoned`: the agent died, not the code. That is an infra cause; there is nothing in the task logs to find.
- A Stage that only says `failed`: it is reporting a child. Look at its jobs.

**Pull only that log**, to a file, and read the tail:

```bash
curl -sf -u ":$AZURE_DEVOPS_PAT" \
  "https://dev.azure.com/$ORG/$PROJECT/_apis/build/builds/$BUILD/logs/$LOG_ID?api-version=7.1" \
  -o "${TMPDIR:-/tmp}/ci-$BUILD-$LOG_ID.log"
grep -n -iE "error|failed|exception|##\[error\]" "${TMPDIR:-/tmp}/ci-$BUILD-$LOG_ID.log" | tail -40
```

A `401` or `203` means the PAT is missing or lacks *Build (Read)*: say so and stop; do not retry.

## 2b. GitHub Actions

Set `GH_PAGER=cat` on every `gh` call.

```bash
GH_PAGER=cat gh pr view --json number,url,statusCheckRollup     # checks and their run URLs
GH_PAGER=cat gh run view <run-id> --log-failed > "${TMPDIR:-/tmp}/ci-<run-id>.log"
```

No PR for the branch: `gh run list --branch "$(git branch --show-current)" --limit 5`.

## 3. Name the cause

Classify each failed step before planning. The class decides the fix:

| Class | Typical signal (.NET / Node / Angular) | Fix lives in |
|---|---|---|
| Compile / type | `error CS1061`, `TS2339`, `NG8001`, `Cannot find module` | Code |
| Test | `Failed!  - Failed: 2`, `● suite › test`, `Expected … Received` | Code or test |
| Lint / format | `eslint`, `prettier --check`, `dotnet format --verify-no-changes` | Code (mechanical) |
| Dependency / restore | `NU1101`, `npm ERR! ERESOLVE`, `404 Not Found` from a feed | Lockfile or feed config |
| Infra / environment | agent out of disk, timeout, `docker: command not found`, expired service connection, ACR/Helm auth | Pipeline or agent, not code |
| Flaky | passes on re-run, timing-dependent assertion, port in use | Test isolation |

Before calling something a code defect, check it is not infra or flaky: did the same step pass on the previous run of `main`, and does it reproduce locally with the same command?

## 4. Plan the fix

Report, per failed step:

- **What failed**: pipeline, stage/job/task (or workflow/job/step), build link.
- **Evidence**: the 3–10 log lines that carry the error, with the log file path. Never paste the whole log.
- **Cause**: the class from step 3 and the one-sentence reason.
- **Fix**: the change, the file it lands in, and the local command that proves it (`dotnet test`, `npm run lint`, `ng build`).

Order: infra and dependency first (they mask everything after them), then compile, then tests, then lint.

Do not edit code, re-queue the pipeline, or push until the user approves the plan. When they do and there is no PR yet, create it with the `ado` skill (`ado pr create`) on Azure DevOps, or `gh pr create` on GitHub.
