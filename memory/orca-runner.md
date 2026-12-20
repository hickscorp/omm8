---
name: orca-runner
description: Where omm8's Forgejo CI runs (Orca, rootless Podman, host network) and where that setup is documented
metadata:
  type: reference
---

omm8's CI (`runs-on: orca`) runs on the host Orca, runner `ci`, as the user `runner`, with rootless
Podman: there is no Docker there. Job containers use Orca's host network, so what Orca reaches, a
job reaches (api.github.com and uploads.github.com do, checked 2026-12-20). To try something as a
job would: `ssh runner@orca.hq.internal 'podman run --rm --network host IMAGE ...'`.

The setup (runner config, cache, labels) lives in the user's Infrastructure project
(`~/Documents/Infrastructure` on the host, not mounted in the dev container):
`services/apps/forgejo-runner/ci/config.yaml`, `md/hosts/orca.md`. Its Claude transcripts are under
the host's `~/.claude/projects/` folder for that project. Related: [[omm8-direction]].
