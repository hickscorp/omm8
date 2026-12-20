---
name: no-personal-paths
description: Never commit host paths or anything else that carries the user's account name; the repo is mirrored publicly to GitHub
metadata:
  type: feedback
---

Write host paths as `~/...`, never with the user's home directory or account name, in code, docs and memory alike.

**Why:** main is mirrored to a public GitHub repository. On 2026-12-20 a memory file put a host path with the user's account name on GitHub, and the user had main's history rewritten and force-pushed to remove it.

**How to apply:** before committing, check new text for absolute home paths and user names. If one is already pushed, tell the user: the fix is a history rewrite, which is theirs to approve. Related: [[repo-audiences]].
