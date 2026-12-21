---
name: git-commit
description: "Conventional commits, branching, SemVer, changelog. Trigger: writing a commit, naming a branch, cutting a release."
allowed-tools: [Read, Edit, Write, Glob, Grep, Bash]
---

## Match the repo first

The rules below are the default; a repository may enforce its own. Before
committing into an unfamiliar repo, check what is configured: `lefthook.yml` or
`.husky/` for hooks, `commitlint*` for accepted types, and
`git log --oneline -20` for the scopes the project really uses. Match the repo
you are in over this skill.

## Format

```
type(scope): subject

Body: what changed and why. The diff already shows how.

Footer: work item link, BREAKING CHANGE
```

- Subject in imperative mood ("add", "fix"), lowercase, no trailing period,
  **50 characters or fewer**.
- Scope is the folder or feature the change touches, taken from `git log`.
- One logical change per commit, and every commit passes the suite on its own:
  a commit that only builds together with the next one cannot be reverted or
  bisected.

| Type | Use for | Release effect |
|---|---|---|
| `feat` | New behaviour for users | minor |
| `fix` | Bug fix | patch |
| `perf` | Faster, same behaviour | patch |
| `refactor` | Restructure, same behaviour | none |
| `docs` | Documentation only | none |
| `test` | Tests only | none |
| `build` | Build system, dependencies | none |
| `ci` | Pipeline config | none |
| `chore` | Anything else that ships nothing | none |
| `revert` | Revert a previous commit (`revert: <its subject>`) | as reverted |

A backward-incompatible change adds a `BREAKING CHANGE: <what breaks and how to
migrate>` footer (or `type!:`), which bumps **major** whatever the type.

## Linking the work item

Where the repo lives decides the syntax:

- **Azure Repos:** `#123` links work item 123. `Fixes #123` also moves it to
  done when the PR completes.
- **GitHub repo connected to Azure Boards:** `AB#123`. A bare `#123` there
  links a GitHub issue, not the work item.
- **GitHub issues:** `Fixes #123` closes the issue on merge.

```
fix(checkout): decline expired cards before charging

The gateway accepted expired cards and refunded them a day later.
Validate the expiry date before the charge request.

Fixes #4812
```

## Branches

Name branches `<type>/<work-item>-<short-slug>`, e.g. `feature/4812-expired-cards`,
`bugfix/4901-null-total`, `hotfix/5003-login-loop`. Branch from and merge back
to what the repo's history shows (`main`, or `develop` in git-flow repos);
hotfixes branch from the released branch.

## Versioning and changelog

Versions follow SemVer, derived from the commits since the last tag (the
"Release effect" column above). That mapping is why the type matters: a commit
typed wrong silently produces the wrong release.

`CHANGELOG.md` follows Keep a Changelog: entries under Added, Changed, Fixed,
Removed and Deprecated, newest version first, written for someone upgrading,
not someone reading the diff.
