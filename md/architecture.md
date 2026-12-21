# Architecture

omm8 is one Go binary without cgo. Its only dependencies are `golang.org/x/sys`, the official MCP SDK, its JSON Schema package and `jfreymuth/pulse` (a pure Go PulseAudio client, for the audio).

```mermaid
flowchart LR
  agent[AI agent] <-->|MCP| server[omm8 serve]
  server --> turns --> editor --> device
  player[Player] -->|web UI or m8c| bridge -->|the player's presses| device
  device <-->|"USB serial: display, buttons"| m8[M8]
  device -->|every settled screen| observer --> model
  model --> editor
  model --> server
  server -->|MIDI tools| midi -->|"USB MIDI (ALSA raw MIDI)"| m8
  m8 -->|"USB audio, through PipeWire"| audio --> server
```

- The **device** connection holds the serial port. A reader goroutine decodes the display stream into a **raster** (the screen as characters, rectangles and a cursor), and presses go out as button states.
- The **observer** parses each screen with **view** once its text has been quiet for 80 ms, and records the cells it shows in the **model**: a snapshot per cell, with when it was seen and who changed it ([sharing-the-m8.md](sharing-the-m8.md)).
- The **editor** navigates and edits. Each move and each value is checked on screen, and each edited cell gets a receipt. **turns** runs one editor action at a time, waits for the player to leave the buttons alone, stops when they step in, and puts their cursor back.
- **midi** writes to the M8's USB MIDI port, so it never needs the cursor.
- **audio** records the M8's USB audio input through PipeWire or PulseAudio, beside any other program recording it, and measures it for `m8_listen`. It presses nothing, and stamps what it hears with the song position the model shows.
- The **bridge** and the **web UI** are the player's way in when omm8 holds the port: the screen in a browser, or m8c on a pseudo-terminal. Their presses go through omm8, which records them as the player's.

## Packages

Packages depend downwards: `wire` ← `profile` ← `raster` ← `view` ← `model` ← `editor` ← `turns` ← `mcpserver`, with `transport` and `device` under `editor`, and `audio` on `profile` alone. Only `cmd/omm8` and `mcpserver` put the pieces together.

| Package                | Contents                                                                                                                                                                                                                                                                  |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cmd/omm8`             | The command: `detect`, `screen`, `press`, `replay`, `serve`, `bridge`, `call`, `version` ([cli.md](cli.md)).                                                                                                                                                              |
| `internal/wire`        | SLIP, packets, buttons, outgoing messages. No I/O.                                                                                                                                                                                                                        |
| `internal/recording`   | The `OMM8REC1` recording format.                                                                                                                                                                                                                                          |
| `internal/profile`     | What depends on the M8 model, firmware and font (below).                                                                                                                                                                                                                  |
| `internal/transport`   | The serial port (raw, exclusive, through Go's poller), USB discovery through sysfs, recording replay.                                                                                                                                                                     |
| `internal/raster`      | Draw commands to a character grid, the cursor, the accent colour, grid inference for unknown fonts, the text render.                                                                                                                                                      |
| `internal/device`      | The connection: the reader goroutine, the handshake, presses, waits, recordings, the raw stream for m8c.                                                                                                                                                                  |
| `internal/view`        | A screen to a View: kind, number, cursor cell, grid rows, parameters, playback, prompt.                                                                                                                                                                                   |
| `internal/model`       | Snapshots, who changed what, changes, staleness.                                                                                                                                                                                                                          |
| `internal/songflow`    | How the song plays from the cells seen: loops at empty cells, the SNG and HOPFF that change them.                                                                                                                                                                         |
| `internal/explain`     | What a table does, from its rows and the tempo: loops, speed, chance, randomness, commands on the whole song. Where a song's randomness and control are (the generative map).                                                                                             |
| `internal/recipe`      | Table recipes: their JSON, their settings' types, expanding them to rows; omm8's own in `builtin.json`.                                                                                                                                                                   |
| `internal/conductor`   | A timeline of events in bars or times to the effect commands of a conductor track, bar by bar.                                                                                                                                                                            |
| `internal/observer`    | Settled screens to the model.                                                                                                                                                                                                                                             |
| `internal/safety`      | Refuses EDIT on prompts and dangerous project items; the checked press sequence.                                                                                                                                                                                          |
| `internal/editor`      | Checked navigation and edits, receipts, the declarative writes and reads.                                                                                                                                                                                                 |
| `internal/turns`       | One action at a time: BUSY, STOPPED, force, the cursor put back, the result text.                                                                                                                                                                                         |
| `internal/midi`        | MIDI out through ALSA raw MIDI.                                                                                                                                                                                                                                           |
| `internal/audio`       | The M8's audio: recorded through PipeWire or PulseAudio, measured window by window, summed up for `m8_listen` ([listening.md](listening.md)).                                                                                                                             |
| `internal/mcpserver`   | The MCP tools ([mcp-tools.md](mcp-tools.md)), the connection on demand, the UI and the pty.                                                                                                                                                                               |
| `internal/ui`          | The web UI: Server-Sent Events, `POST` for buttons, embedded assets.                                                                                                                                                                                                      |
| `internal/bridge`      | m8c through a pseudo-terminal.                                                                                                                                                                                                                                            |
| `internal/manual`      | Dirtywave's manual for `m8_manual` and `omm8 manual`: downloaded once (pinned, checked by SHA-256) into the user's cache, or read from a copy; its text by page, its sections from the PDF outline, and a word search.                                                    |
| `internal/reference`   | The M8 reference for agents (`topics/`, embedded), digested from the manual.                                                                                                                                                                                              |
| `skills`               | The agent skills omm8 comes with, one folder each (`SKILL.md` and its references), embedded for `omm8 skills`; the roles they play, with the tools each uses (`serve --tools`) and their system prompt (`omm8 prompt`). Outside `internal/` so users find them on GitHub. |
| `internal/vm8`         | A virtual M8 for tests: song, chains and phrases, drawn from the profile.                                                                                                                                                                                                 |
| `internal/golden`      | Makes and reads the golden files of the recordings.                                                                                                                                                                                                                       |
| `testdata/recordings/` | Real sessions, one folder per hardware model ([README](../testdata/recordings/README.md)).                                                                                                                                                                                |
| `tools/dev/`           | Developer helpers: audio recording, `audiostats`, MCP calls through a FIFO or a bridge ([tools.md](tools.md)).                                                                                                                                                            |

The module path is `omm8`. Everything is under `internal/`: the module is a program, not a library.

## Profiles

Every screen coordinate, timing and firmware quirk lives in `internal/profile`, and nowhere else, so other M8 models (the Model:01, the headless M8, clones) cost a description and a recording, not a rewrite.

A profile is **hardware × firmware × font**, resolved from the M8's SystemInfo packet at connection, and again whenever it changes (the player can switch fonts at any time):

- **Hardware**: screen size, USB IDs, MIDI card name, fonts (cell size and origin), cursor styles, press timing, the waits for the screen (`Waits`: the handshake, a press's redraw, the screen settling before and after presses and prompts, the cursor's blink, the pacing of a MIDI mapping), and capabilities (own buttons, MIDI).
- **Firmware**: a version range, the layout in character cells (titles, grids and their columns, track display, view map, message rows, prompts, the parameter an instrument draws first), cell formats, the FX list, the double-tap window, the transpose and note steps, the chords between views (live mode included), shared marks, the dangerous project items.
- **Patches**: small named changes for one hardware, firmware range or font, each with its evidence, so a model's quirks don't fork the shared descriptions.

`Resolve` always returns a profile. When a part is unknown it picks the nearest one and lists its guesses in `Notes`; the profile is then unverified, and the commands and the UI say so. `safety.CheckConn` refuses EDIT on an unverified profile unless the connection was opened with `--unverified` (`device.Options.Unverified`). The Model:02 on firmware 6.2 to 6.6.5 with the large font is verified. The Model:01, the headless M8 and the beta are described from their specifications but unverified.

Code asks the profile for capabilities, never for a model.

Themes are not in the profile: the player picks the colours. The reading tells roles apart by their colours being different, never by their values: the cursor by its corner bars or background, labels by the colour of the words at column 1, the accent by the cursor's text. `TestOtherThemes` (`internal/golden`) replays every recording repainted (inverted, rotated, and with two roles merged into one colour) and checks that it reads the same, and `TestThemes` (`internal/editor`) writes through a virtual M8 drawing in other themes. A theme whose accent is its text colour loses only the view map's level (a fallback for finding the way back) and the accent line.

## Concurrency

- **One goroutine reads the connection.** It decodes, applies draw commands under a mutex, and wakes waiters by closing a channel that is then replaced. Waits take a context and a condition.
- **One cursor, one lock.** `turns` holds it for an editor action or a raw press sequence. The UI and the pty don't take it: the player's presses go straight to the M8, and an action they interrupt stops.
- **Contexts everywhere.** Cancelling an MCP request stops its presses between two chords.

## Web UI style

The UI looks like OMP's stats dashboard (`omp stats`): neon pink on black, with compact controls. Dark theme only.

| Token                           | Value                                                                                                |
| ------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Background, panel, card, raised | `#000`, `#09090a`, `#0e0e10`, `#17171a`                                                              |
| Text, from strong to faint      | `#ededef`, `#a0a0a8`, `#6c6c74`, `#46464c`                                                           |
| Lines (hairline borders)        | white at 6%, 9%, 14% and 22% opacity                                                                 |
| Accent (neon pink)              | `#f068c8`; strong `#ed4abf`; soft `#ed4abf24`; line `#ed4abf59`                                      |
| Accent gradient                 | `linear-gradient(100deg, #5ad8e6, #ed4abf)` (cyan to pink), glowing (`box-shadow: 0 0 12px #ed4abf`) |
| Status                          | ok `#3ecf8e`, warn `#f5a524`, bad `#ff6166`                                                          |
| Type                            | Inter at 13.5 px, line height 1.5; labels 12.5 px; a monospace font for the M8 screen and hex values |
| Controls                        | 30 px high, 8 px radius, 1 px border, 12 px padding, 13 px text; chips 6 px radius, cards 12 px      |
| Layout                          | a 52 px top bar with a blurred background, cards with a gradient border, stat tiles                  |

## Testing

```sh
make lint test race   # everything offline
make device           # on a real M8 (writes, then empties, a free song row at the end of track 1)
```

- **Golden recordings.** For each recording in `testdata/recordings/`, a golden file holds what omm8 reads at every settled frame: text, cursor, accent and View. `raster` and `view` must read the same. After a deliberate change to the reading, check the failures, then rewrite them: `make golden`.
- **The virtual M8.** `editor`, `turns`, `mcpserver`, `ui` and `bridge` run against `internal/vm8`, including dropped presses and the user pressing mid-write.
- **On the device.** `TestDevice`, and MCP calls through a real client (`omm8 call`, [cli.md](cli.md#mcp-calls)).

## Left to do

Features the jams asked for:

- **Confirm a TYPE change** on the user's edited instrument. The M8 asks `LOSE CHANGES TO INSTRUMENT?`; omm8 answers OK only for an instrument it set up itself (`model.SetUp`), CANCEL otherwise. `m8_instrument` could confirm it with `allow_dangerous`, for a change the user asked for.
- **Type instrument names.** `m8_project` types the project's NAME with the character picker (`setName`); `m8_instrument` still refuses an instrument's NAME (`TextParams` in the profile).
- **Read the MIDI mappings back** from PROJECT > MIDI MAPPINGS when omm8 connects, so it knows the song's mappings after a restart without mapping again. Record that screen first: its layout is not known.
- **Unattended jams** ran as shell scripts calling the bridge's `/call` ([tools/dev/m8call.sh](../tools/dev/m8call.sh)). `m8_batch` now runs a timed series of tool calls in the background; `m8-autopilot` ([skills/](../skills/)) uses it for moves between writes; a skill of repeatable live moves (sweeps, melody variations put back afterwards) is still to write.
- **Composite tools** that do the clicking around in one call, as `m8_save` and `m8_load` do with the file browsers, spare agents a batch of checked presses. Which other screens need one is still to see.

For developing omm8:

- **Lend the port.** `TIOCEXCL` lets one process hold the M8, and a running `omm8 serve` keeps it. A second command (`screen`, `press`, `call`, `bridge`, `make device`) then fails, and so does a dev build tried beside a jam. Worse, a server whose web UI is open, or with `--pty`, retries every 2 s and takes the port back as soon as it is freed. The holder could lend it instead. `omm8 serve` listens on a control socket (`$XDG_RUNTIME_DIR/omm8.sock`). When `device.Open` finds the port busy, it asks the holder through the socket. The holder takes the turns lock (`Raw`), drops its connection, and its `Conn` answers BUSY ("lent to `omm8 screen`, pid N") until the borrower's socket closes, crash included. The UI stream and the pty go through `Conn`, so they wait too. Then the next call reconnects, and `MarkStale` re-reads what changed meanwhile. The borrower is one more party taking turns on the M8. Releasing the port while idle would not do: the observer must keep watching the player.

From before:

- **Try m8c on the device.** The pty passed with a stand-in for m8c; it has not met the real thing. (MIDI has: CCs, mappings, sweeps and cues work on the Model:02.)
- **Click through the web UI's Tools card in a real browser.** It was checked with `curl` and screenshots only.
- **Offer only the tools the device supports**, such as no MIDI tools without a MIDI port. Today they answer with an error.
- **Take turns with observed presses.** The player's presses through the UI or m8c are recorded as theirs, but an agent's action still stops when they press. omm8 could queue its presses between theirs instead.
- **`omm8 calibrate`**: a guided tour of the views, recorded into `testdata/recordings/<model>/`, from which a new model's description is written and tested. Until then, `--record` on any command makes the recording.

### Known gaps

A review of the whole code base looked for what could surprise the player or damage their song. What could change the song, the settings or the files unasked, or leave a button or a note held, was fixed. These were judged less serious and are left to do. "Plausible" ones were read in the code, not reproduced on the device.

The editor:

- **The in-place fallback is silent.** While the song plays, `m8_write_phrase` builds a new chain at a free row at the end of the song. With none free, it builds it in place, and the track may run ahead while the chain is short; nothing in the answer says so. `FreeSongRow` also looks only at the target track, in the last 16 rows.
- **A failed out-of-the-way build can leave its chain** when the user stepped in or the call was cancelled: omm8 presses nothing more and the error says where (song row and track), for `m8_set_song` to empty. A retry picks another free row.
- **`adjust` gives up when every press of a batch is dropped** ("value stuck"), though dropped presses are expected during playback. The write stops safely with its receipts.
- **The `00` probe.** On a hex cell showing `00` with no check function, `adjust` presses `edit+right` to learn the column's step, which briefly changes the value.
- **Stepping a TYPE or a named value** passes through the values in between. On an unedited instrument, each intermediate TYPE resets its parameters with no prompt (plausible). With dropped presses it can give up between two values; the receipt keeps the old one.
- **`m8_instrument` with `type`** resets an instrument's parameters when the type changes. On an edited instrument the M8 asks first and omm8 cancels; on an unedited one nothing warns.
- **`MIDIMap`** doesn't check the cursor again before its OPTION hold, so a user move in that moment maps the CC to another parameter. `level = n/2` is a step off for odd values.
- **The double-tap window is omm8's own.** A user's EDIT less than 0.6 s before omm8's lone EDIT makes a double tap. The window is tiny, and `createHere` checks what was created.

Turns, the model and the observer:

- **The observer can starve.** It records a screen after 80 ms without new text in the view's area. The M8 redraws the play marker every 16 ms, but only changes count, and the track display is outside that area: at 120 BPM it recorded each step within about 130 ms (measured in the song and phrase views). A step shorter than 80 ms (above about 187 BPM with the default groove) would leave no quiet moment, and user edits would go unseen while their cells still look fresh (plausible, not measured). A maximum age, after which it records anyway, would fix it; a forced reading should then take only the playback, since a screen read mid-draw can truncate a value.
- **Instrument parameters have no completeness check.** A truncated value is recorded as a user change.
- **A partial grid counts as complete** in `FindChainRow` (`m8_read` checks for 16 rows, that does not), so omm8 may create a phrase that exists.
- **The stale mark after an unknown view** relies on its title not parsing; a file browser with a title in capitals would read as a view of its own name and not mark stale.
- **`ChangesSince` keeps 500 changes** and drops older ones without saying how many.
- **Restore doesn't check whether the user moved** in the last moment of an action, and moves the cursor back over them (moves only, no edits).
- **Picker detection** needs only a `>` line and rows of 3-letter words, which another unknown view could match.

The device, the server and the UI:

- **`--listen` off loopback** serves `/buttons` and `/call` (with `allow_dangerous`) to the network, unauthenticated. The Host and header checks only guard loopback.
- **`allow_dangerous` covers a whole chord sequence**, moves included, not only its last EDIT.
- **Button states may reach the wire out of order** when the player's UI and an omm8 action press at the same moment (`SetButtons` sends outside its lock); a press between `Close`'s release and its disconnect stays down.
- **A second Ctrl+C can't stop a hung `Close`.**
- **Two omm8 processes run as root can share the port**: `TIOCEXCL` doesn't stop root. A `flock` on the device would.
- **`transport.Find` takes the first M8** when several are plugged in.
- **The bridge's `copyDisplay` can block forever** on a pty nobody reads.
- **Smaller:** a failed UI session is cached by `sync.Once`; `Close` waits on the turns lock with no timeout; `Raw` ignores ctx while it waits for the lock; a partial `m8_press` with `REFUSED` is answered as text, not an error.

Docs and tools:

- **`tools/dev/mcp_send.sh` can hang** on a FIFO nobody reads; `record_m8.sh` can cut its output short; `fetch.sh` leaves a temporary directory behind.
- **CI** pins actions by tag, not by hash, and any `v*` tag publishes a release.
- **Live performance advice** ("use unused rows") doesn't say how to check that a row is unused.
