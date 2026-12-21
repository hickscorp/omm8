# Working on omm8

How we add features and fix bugs. For installing and using a release, see the [README](README.md).

omm8 is a Go project. Everything but the omm8 binary (building, tests, the Markdown tools, firmware and audio helpers) runs in the dev container, so the host needs no toolchain. Coding agents working on omm8 read [AGENTS.md](AGENTS.md), which has the same rules in short.

## The dev container

The host needs Linux (the M8 reaches the container through the host's `/dev`), rootless Podman, VS Code with the Dev Containers extension, PipeWire, and the repository's udev rule, which also covers the bootloader the M8 reboots into for `tools/m8.sh flash`:

```sh
sudo cp udev/70-dirtywave-m8.rules /etc/udev/rules.d/
sudo udevadm control --reload && sudo udevadm trigger
```

Docker and plain Podman work too, with the changes in [md/dev-container.md](md/dev-container.md).

1. **Set the extension's _Docker Path_ to `podman`.**
2. **Reopen in Container.** The first start installs Go and Node from `.tool-versions` and builds `bin/omm8`, which takes a few minutes. `.devcontainer/compose.local.yml` is created empty: your own mounts go there (start from `compose.local.example.yml`, keeping only lines whose source exists on your machine).
3. **In the container's terminal:** `bin/omm8 detect` finds the M8, and `bin/omm8 bridge` serves the web UI, which VS Code forwards to http://127.0.0.1:8008.

`bin/` is first on the PATH, so `omm8` in the container is the latest `make build`. To use the same build on the host, run `tools/install.sh` there: it installs `bin/omm8` as `~/.local/bin/omm8`. What the container mounts from the host, and why, is in [md/dev-container.md](md/dev-container.md).

## The loop

```sh
make build lint test   # bin/omm8 (static, no cgo), vet, gofmt, staticcheck and shellcheck, the tests
make race              # the tests under the race detector
make device            # the editor on the real M8 (writes, then empties, a free song row at the end of track 1, and table FF when empty)
make golden            # rewrite the golden files, after a deliberate change to the reading
make md                # format the Markdown (Prettier) and check its spelling (cSpell)
make md-check          # the same checks, changing nothing (as CI does)
```

- **Before saying a change works:** `make build lint test`, and `make race` when it touches goroutines (device, observer, turns, the UI, the bridge, mcpserver, audio, midi). `make device` when it changes how omm8 drives the M8.
- **Tests need no M8:** a virtual M8 (`internal/vm8`) and real sessions in [testdata/recordings/](testdata/recordings/) with golden files of what omm8 reads from them. Record a new session with `--record F` (`omm8 serve`, `bridge` or `press`) and look at it with `omm8 replay --steps F` ([md/architecture.md](md/architecture.md#testing)).
- **After editing Markdown:** `make md`. New words go in [cspell.json](cspell.json).
- **Changelog:** a change that agents, players or scripts would notice adds a line under _Unreleased_ in [CHANGELOG.md](CHANGELOG.md), in the same commit.
- **Branches and commits:** one branch per change, pushed to `origin`, never committed on `main`: the user merges ([memory/feature-branches.md](memory/feature-branches.md)). Commit at meaningful milestones, with a plain message. Tag only when the user asks.

### Trying a change on the M8

- **By hand:** `bin/omm8 bridge`, then the web UI. Its Tools card calls the MCP tools as an agent does.
- **With an agent:** the repository registers no MCP server, because every agent started in this folder would run one, and an idle `omm8 serve` keeps the M8's port from the next command. When a session needs the tools, register the dev build for yourself only: `claude mcp add --scope local m8 -- bin/omm8 serve` in Claude Code (`claude mcp remove m8` when done), or `.omp/mcp.json` in Oh My Pi ([md/clients.md](md/clients.md)), which git ignores. `make build` replaces `bin/omm8` in place; reconnect the server (`/mcp` in Claude Code) to run the new one.
- **From scripts:** `bin/omm8 call TOOL JSON` calls tools through a real MCP client, and `tools/dev/m8call.sh` through a running bridge ([md/tools.md](md/tools.md)).

## Design rules

- **One M8, shared.** omm8 watches the screen into a snapshot model; writes are declarative, return before/after receipts, and take turns with the player on the single cursor. New features stay within that model ([md/sharing-the-m8.md](md/sharing-the-m8.md)).
- **Profiles.** Anything that depends on the M8 model, firmware or font (screen coordinates, timings, quirks) lives in `internal/profile` and nowhere else, so other models stay easy to add ([md/architecture.md](md/architecture.md#profiles)).
- **A standard Go layout:** `cmd/`, `internal/`, `testdata/`. Real sessions go in `testdata/recordings/<model>/`.
- **Pure Go, static binary:** no cgo in `bin/omm8`, so a release runs on any Linux.

## Tooling

[md/tools.md](md/tools.md) lists the helpers: tycmd and the firmware (`tools/fetch.sh`, then `tools/m8.sh list|reset|flash`), the M8 manual the reference is written from, recording and measuring the M8's audio, and long MCP sessions through a FIFO. Downloads are pinned in [tools/pins.sh](tools/pins.sh) and gitignored. `make lint` runs staticcheck as a Go tool pinned in `go.mod` (`go tool staticcheck`), and shellcheck from the dev container.

## Agents working on omm8

Claude Code, Goose and Oh My Pi all read [AGENTS.md](AGENTS.md) at the project root, and through it the shared memory in [memory/](memory/):

- **Claude Code** reads it when the project has no `CLAUDE.md` (v2.1.277 or later). With an older version, add a `CLAUDE.md` whose first line is `@AGENTS.md`.
- **Goose** reads it by default (`CONTEXT_FILE_NAMES`), and inlines the memory index it references.
- **Oh My Pi** reads it.

## Releases

A release is a `vX.Y.Z` tag; CI builds the binaries and publishes them with that version's changelog ([md/releases.md](md/releases.md)). `make dist` builds the same files locally, in `build/dist`.

## Documentation

The [README](README.md) and the pages it links to are for people who use a release and never check out the repository: keep them enough on their own, and keep development out of them. The skills live in [skills/](skills/), one folder each, and `omm8 skills` installs them from the binary ([md/clients.md](md/clients.md#skills)). A test fails when a skill names a tool or an `m8_docs` topic the server lacks; a new tool an agent would reach for gets a row in [skills/m8-compose/references/m8.md](skills/m8-compose/references/m8.md). These pages are ours:

| Page                                                     | Contents                                                                  |
| -------------------------------------------------------- | ------------------------------------------------------------------------- |
| [md/dev-container.md](md/dev-container.md)               | The dev container: what it mounts, what it assumes, Docker, plain Podman. |
| [md/tools.md](md/tools.md)                               | Downloads, firmware flashing, reboots, audio recording, MCP helpers.      |
| [md/architecture.md](md/architecture.md)                 | Packages, profiles for other M8 models, concurrency, tests, what is left. |
| [md/backlog.md](md/backlog.md)                           | What the last review left for later, and what only the M8 can confirm.    |
| [md/protocol-notes.md](md/protocol-notes.md)             | What the M8 taught us.                                                    |
| [md/releases.md](md/releases.md)                         | Versions, and how a release is made.                                      |
| [md/listening.md](md/listening.md)                       | Design: the agent hearing the M8 (levels, clipping, silences, spectrum).  |
| [md/unreachable-screens.md](md/unreachable-screens.md)   | Design: reaching tables 80 to FF, and the other screens omm8 can't open.  |
| [md/remote.md](md/remote.md)                             | Design: MCP over HTTP with tokens, and the M8 on a Raspberry Pi.          |
| [internal/reference/topics/](internal/reference/topics/) | The M8 reference the agent reads (`m8_docs`).                             |
| [AGENTS.md](AGENTS.md), [memory/](memory/)               | Instructions and shared memory for agents working on omm8.                |

## Next

- m8c tried on the device (MIDI has been, on the Model:02), the rest of [md/architecture.md](md/architecture.md#left-to-do), and what the last review left in [md/backlog.md](md/backlog.md).
- Other M8 models (Model:01, headless, clones): a profile and a recording each ([md/architecture.md](md/architecture.md#profiles)).
- Instrument names, mutes and solos, live-mode control; a scale's offsets, TUNE and NAME, once seen edited on the M8.
- Speed: the waits after presses are already short; the M8 takes about one step per 43-50 ms, so what costs is long trips ([md/protocol-notes.md](md/protocol-notes.md)). Left to try: 25 ms holds (about a tenth faster), checked for dropped presses during playback.
- Unreachable screens ([md/unreachable-screens.md](md/unreachable-screens.md#2-an-inventory-of-what-else-is-out-of-reach)): the effect settings, the scale editor, the instrument pool, the mixer's and effects' EQs and the MIDI mappings are reached (`m8_effects`, `m8_scale`, `m8_instrument_pool`, `m8_eq`, `m8_midi_mappings`); later the MIDI settings and the instruments' EQ banks.
- Listening, what is left ([md/listening.md](md/listening.md#status)): a rough pitch per segment, then the raw ALSA fallback if someone needs it.
- Remote omm8: MCP over HTTP with token auth, so agents on any computer reach an M8 plugged into a Raspberry Pi on the network; named sessions, watch, play and edit roles, and a turn the agents pass between them for jams ([md/remote.md](md/remote.md)).
- Later, for fun: a webcam theremin. Hands tracked by computer vision would drive pitch and volume over MIDI (mapped CCs, or notes and pitch bend through a track's MIDI input).
