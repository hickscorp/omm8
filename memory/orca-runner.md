---
name: orca-runner
description: Where omm8's Forgejo CI runs (a self-hosted runner with rootless Podman and the host network, no Docker); its setup lives outside this repository
metadata:
  type: reference
---

omm8's CI (`runs-on: orca`) runs on a self-hosted Forgejo runner with rootless Podman: there is no
Docker there. Job containers use the runner host's network, so what that host reaches, a job reaches
(api.github.com and uploads.github.com do, checked 2026-12-20).

The runner's setup (config, cache, labels) lives in the user's infrastructure project, which the dev
container doesn't mount. Ask the user when a CI problem needs it; never write its host names,
accounts or paths here: this repository is public. Related: [[omm8-direction]], [[no-personal-paths]].
