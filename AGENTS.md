# Working on Oh My M8 (omm8)

omm8 lets an AI agent program and play a Dirtywave M8 Model:02 over USB while a
person plays the same M8 by hand. It reads the M8's remote display as text,
presses its buttons, and sends USB MIDI, through an MCP server (`omm8 serve`).
Start with [DEVELOPMENT.md](DEVELOPMENT.md): the workflow and the dev
container. What the device taught us is in
[md/protocol-notes.md](md/protocol-notes.md).

These instructions are for agents developing omm8 in this repository: Claude
Code, OMP and Goose all read this file. People who use omm8 never check it out:
the [README](README.md) is for them.

## Memory

The project's memory is in [memory/](memory/). Read
[memory/MEMORY.md](memory/MEMORY.md) at the start of every session. It lists
one line per memory. Open the memories that bear on the task.

@memory/MEMORY.md

Write memories only there, never in a tool's home directory. They are about
developing omm8; what helps people use it goes in the README or the user pages.

## Commands

omm8 is a Go project ([md/architecture.md](md/architecture.md)), built with
the [Makefile](Makefile).

```sh
make build lint test        # bin/omm8 (static, no cgo), vet, gofmt, staticcheck and shellcheck, the tests
make race                   # the tests under the race detector (needs gcc)
make device                 # the editor on the real M8 (writes, then empties, a free song row at the end of track 1, and table FF when empty)
make golden                 # rewrite the golden files, after a deliberate change to the reading
make md                     # format the Markdown (Prettier) and check its spelling (cSpell)
make md-check               # the same checks, changing nothing
make dist                   # the release binaries, SHA256SUMS and THIRD_PARTY_LICENSES, in build/dist
bin/omm8 screen             # the M8's screen as text
bin/omm8 serve              # MCP server (register it only when needed: DEVELOPMENT.md)
bin/omm8 bridge             # web UI on http://127.0.0.1:8008
bin/omm8 call m8_state '{}' # MCP tool calls through a real client
bin/omm8 manual WORDS...    # look in the M8 manual (or --page N), instead of grepping it
```

Before saying a change works: `make build lint test`, and `make race` when it
touches goroutines (device, observer, turns, the UI, the bridge, mcpserver,
audio, midi). After editing Markdown, `make md`; new words go in
[cspell.json](cspell.json).

Downloads (tycmd, firmware, manual) go through `tools/fetch.sh`. Binaries are
gitignored, and so are recordings in `captures/`. Developer helpers live in
[tools/dev/](tools/dev/) ([md/tools.md](md/tools.md)):

- `omm8 call --fifo F` and `tools/dev/mcp_send.sh` keep one MCP session
  open, which keeps prompts answerable.
- `record_m8.sh` and `go run ./tools/dev/audiostats` record the M8's audio
  and measure it.

Never leave a command waiting on stdin: a stray `cat >` once hung a run.

## Rules

- **Git:** one branch per change, pushed to `origin`, never committed on
  `main`: the user merges ([memory/feature-branches.md](memory/feature-branches.md)).
  Commit at meaningful milestones with a plain message. No attribution lines
  (no co-author or "generated with" lines) in commits or pull requests. Tag
  only when the user asks.
- **Changelog:** a change that agents, players or scripts would notice adds a
  line under _Unreleased_ in [CHANGELOG.md](CHANGELOG.md), in the same commit.
  Releases are `vX.Y.Z` tags, and Forgejo CI publishes them
  ([md/releases.md](md/releases.md)).
- **Docs:** two audiences. The [README](README.md) is for people with a
  release binary and no checkout: it, and the user pages it links to
  (`md/clients.md`, `mcp-tools.md`, `sharing-the-m8.md`, `models.md`,
  `cli.md`), must be enough to install, connect an agent and compose.
  [DEVELOPMENT.md](DEVELOPMENT.md) and the other `md/` pages are for us.
  Client setup covers only Claude Code, OMP and Goose.
- **Design:** the player and the agent share one M8. omm8 watches the screen
  into a snapshot model; writes are declarative, return before/after receipts,
  and take turns on the single cursor. Keep new features within that model
  ([md/sharing-the-m8.md](md/sharing-the-m8.md)).
- **Go layout:** a standard Go project (`cmd/`, `internal/`, `testdata/`).
  Anything that depends on the M8 model, firmware or font (screen
  coordinates, timings, quirks) lives in `internal/profile` and nowhere
  else, so other models stay easy to add. Real sessions go in
  `testdata/recordings/<model>/`.
- **Everything runs in the dev container**, the omm8 binary excepted. Never
  run `sudo` on the host and never ask for a password: host setup (the udev
  rule, [DEVELOPMENT.md](DEVELOPMENT.md#the-dev-container)) is the user's.

## The dev container

[.devcontainer/](.devcontainer/) is a Debian container with Go and Node through
ASDF (`.tool-versions`), the editor tools, `shellcheck` and ffmpeg, at
`/workspaces/omm8`.
It sees the host's `/dev` at `/run/host/dev`, and `post-start` links the
M8's serial port and MIDI into `/dev`, so omm8 works there as on the host.
`sudo` there is passwordless and only changes the container. Its
`compose.local.yml` is per machine and gitignored. The audio helpers reach
the host's PipeWire through its PulseAudio socket.

## The M8 is a shared, live instrument

When you test on the device:

- The person may be playing it while you work. Don't press buttons on screens
  you haven't read, and put their place back when you are done (the
  declarative tools do this when the person used the M8 in the last two
  minutes; otherwise they leave the cursor where they end).
- **Dangerous actions only when the user asks:** loading a song, a new
  project, deleting files, overwriting a saved song, system settings. The
  safety guard refuses EDIT on them unless `allow_dangerous` is set. Set it
  only for an action the user asked for, and only for that action.
- **Presses get dropped during playback**, and a view change right after
  another can be dropped while stopped too; the mixer ignores the first
  press after it opens. With `m8_press`, move one step at a time and check
  where the cursor is before every EDIT.
- Two EDIT presses within about 0.6 s are a double tap, which creates
  chains and phrases. The editor waits around lone EDIT presses; don't work
  around that wait.
