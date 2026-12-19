# Tools

Everything here runs in the dev container ([DEVELOPMENT.md](../DEVELOPMENT.md#the-dev-container)). Third-party files are downloaded on demand, never committed: `tools/bin/`, `tools/cache/` and `tools/firmware/` are gitignored. Every URL and SHA-256 is pinned in [tools/pins.sh](../tools/pins.sh); a file whose hash does not match is deleted. To upgrade, change a URL and its hash together.

| Command                                   | What it does                                                                                                                                                                    |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tools/fetch.sh tycmd`                    | TyTools RPM → `tools/bin/tycmd` (Teensy uploader: reboots and USB firmware updates).                                                                                            |
| `tools/fetch.sh firmware`                 | M8 firmware zip → `tools/firmware/m8-model02-<version>.{hex,bin}`.                                                                                                              |
| `tools/fetch.sh manual`                   | The M8 manual → `tools/cache/manual.pdf` and `manual.txt` (the source of `internal/reference/topics/`).                                                                         |
| `tools/m8.sh list`                        | Lists Teensy boards (the M8 shows as "Teensy MicroMod (M8)").                                                                                                                   |
| `tools/m8.sh reset`                       | Reboots the M8: playback stops, and what isn't saved may be lost. Dangerous: only when the user asks.                                                                           |
| `tools/m8.sh flash [HEX]`                 | USB firmware update, with the pinned hex by default. Dangerous: only when the user asks.                                                                                        |
| `bin/omm8 press --each --record F CHORDS` | Presses chords and prints the screen after each, with the safety guard, recording the session.                                                                                  |
| `bin/omm8 call TOOL JSON...`              | Calls MCP tools through a real stdio client, for end-to-end checks; `-` reads `TOOL JSON` lines from stdin. `OMM8_SERVER` picks another server command.                         |
| `bin/omm8 call --fifo F`                  | One long MCP session fed `TOOL JSON` lines through a FIFO, until `quit`; `tools/dev/mcp_send.sh OUT CALL` sends one and waits for its answer.                                   |
| `tools/dev/record_m8.sh SECONDS OUT`      | Records the M8's USB audio from the host's PipeWire with `parecord` and normalises it with ffmpeg (`.mp3` or `.wav`).                                                           |
| `go run ./tools/dev/audiostats FILE`      | Level, spectral centroid and peak frequency per second of a recording (decoded with ffmpeg).                                                                                    |
| `tools/dev/m8call.sh TOOL [JSON]`         | One MCP tool call through a running bridge's `/call` (the web UI's Tools card): the bridge keeps the M8, and the web UI shows every move. For scripts that run beside a bridge. |
| `make md`                                 | Formats the Markdown with Prettier and spell-checks it with cSpell, pinned in `lint/`. The project's words are in `cspell.json`.                                                |
| `make golden`                             | Rewrites the golden files of `testdata/recordings/` (what omm8 reads at every settled frame).                                                                                   |
