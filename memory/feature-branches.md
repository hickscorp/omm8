---
name: feature-branches
description: work goes on one feature branch per change, pushed to origin, in its own worktree when another session holds the main checkout; the user opens the PRs and merges; never commit to main
metadata:
  type: feedback
---

Make every change on its own feature branch (`feature/…`, `docs/…`), never on `main`. Push each branch to `origin` (Forgejo), then give the user instructions to open the PRs and merge them: one line per branch, the merge order, and which branches depend on others or touch the same files (CHANGELOG _Unreleased_ always does). Don't merge yourself.

**Why:** the user merges pull requests themselves, between agents working in parallel (other sessions use worktrees under `.claude/worktrees/`). Commits left on a local `main` get in their way. They asked for this on 2026-12-21, replacing an earlier "commit to main directly" for docs.

**How to apply:** before the first commit of a task, branch from a fresh `origin/main`. Branch the next task from `origin/main` too, unless it needs the previous one: then stack it, and say so in the merge order. See [[omm8-direction]].

**Several sessions at once:** the main checkout `/workspaces/omm8` belongs to one session only. Before switching branches there, check `git status` for files you didn't touch (another session's uncommitted work). If you find any, work in your own worktree (`git worktree add .claude/worktrees/<task> -b <branch>`) and tell that session. On 2026-12-21 two sessions shared the main checkout, and one's eq-editors work sat on the other's skills branch, a commit away from landing on the wrong branch.
