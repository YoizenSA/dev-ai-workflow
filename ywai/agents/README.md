# ywai Agents

ywai ships exactly one agent profile: `reviewer`.

## reviewer

| Agent | Role | Best For |
|-------|------|----------|
| `reviewer` | Code Reviewer | PR reviews, blind reviews, bug finding, security audits |

`reviewer` is **optional**: ywai never sets it as the default agent and never
forces delegation to it. You invoke it on purpose (`@reviewer` or the task
tool) when you want a fresh-context review.

Everything else — the orchestrator, role agents, groups, delegations, and
workflow sub-agents — was removed. Use your agent host's native capabilities
instead: one capable primary agent plus OpenCode/Claude Code's own subagent
tooling.

## Layout

```
agents/
├── core/reviewer/   # AGENT.md + permissions.json + skills.txt
└── sections/        # shared prompt sections (context-gathering.md)
```
