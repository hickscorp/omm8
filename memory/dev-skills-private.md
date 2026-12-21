---
name: dev-skills-private
description: skills for developing omm8 (the improve loop, the release demo) are the user's own: they live in .claude/skills/, gitignored, never in the repository
metadata:
  type: feedback
---

Skills that help develop omm8, such as `omm8-improve` and the release demo, live in `.claude/skills/<name>/` in the main checkout. `.claude/` is gitignored, so they stay local and private to the user: never commit them, and don't point to them from the repository's pages.

**Why:** the user said so on 2026-12-21, when a release-demo skill was proposed for `tools/dev/`. The repository is public, and `skills/` holds the skills omm8 ships to its users.

**How to apply:** a new developer skill and its scripts go in `.claude/skills/`. Anything it needs from the repository (a make target, a tool in `tools/dev/`) is committed on its own, documented for developers without naming the skill. Related: [[repo-audiences]], [[feature-branches]].
