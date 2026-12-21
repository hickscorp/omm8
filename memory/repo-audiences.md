---
name: repo-audiences
description: The repository is for developing omm8; users start from the README with a release binary and no checkout; all tooling runs in the dev container
metadata:
  type: project
---

The repository is for the development of omm8, and it is public. Two audiences, kept apart:

- **Users** download a release binary and never check out the repository. The README alone gets them started: install, the udev rule (inline), the web UI, connecting an agent, and the skills (`omm8 skills install` writes them into an agent's folder). User pages: README, md/clients.md, md/mcp-tools.md, md/sharing-the-m8.md, md/models.md, md/cli.md.
- **Developers** (us, and coding agents) start from DEVELOPMENT.md. AGENTS.md, memory/, tools/ and the dev pages (md/dev-container.md, md/tools.md, md/architecture.md, md/backlog.md, md/protocol-notes.md, md/releases.md, and the designs md/listening.md, md/unreachable-screens.md, md/remote.md) are theirs.

Everything but the omm8 binary runs in the dev container: no host fallbacks (no Podman-built lint image, no root scripts), and nothing about one person's machine or infrastructure.

**Why:** decided on 2026-12-19 while preparing the repository to go public: users should not need a checkout, and a public repository carries no private setup.

**How to apply:** user-facing knowledge (how to compose, play, connect) goes in the README or the user pages, not in AGENTS.md or memory/. A new helper goes in the dev container, documented in md/tools.md. See [[omm8-direction]].
