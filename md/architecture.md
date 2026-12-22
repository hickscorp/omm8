# Architecture

omm8 is one Go binary without cgo. Its only dependencies are `golang.org/x/sys`, the official MCP SDK, its JSON Schema package, `jfreymuth/pulse` (a pure Go PulseAudio client, for the audio) and `ledongthuc/pdf` (a pure Go PDF reader, for the manual). `staticcheck` is a tool in `go.mod`, not linked into omm8.

```mermaid
flowchart LR
  agent[AI agent] <-->|MCP| server[omm8 serve]
  server --> turns --> editor --> device
  player[Player] -->|web UI or m8c| bridge -->|the player's presses| device
  device <-->|"USB serial: display, buttons"| m8[M8]
  device -->|every settled screen| observer --> model
  model --> editor
  model --> server
  server <-->|"MIDI tools, the clock"| midi <-->|"USB MIDI (ALSA raw MIDI)"| m8
  m8 -->|"USB audio, through PipeWire"| audio --> server
```

- The **device** connection holds the serial port. A reader goroutine decodes the display stream into a **raster** (the screen as characters, rectangles and a cursor), and presses go out as button states, merged with the player's.
- The **observer** parses each screen with **view** once its text has been quiet for 80 ms, and records the cells it shows in the **model**: a snapshot per cell, with when it was seen and who changed it ([sharing-the-m8.md](sharing-the-m8.md)).
- The **editor** navigates and edits. Each move and each value is checked on screen, and each edited cell gets a receipt. **turns** runs one editor action at a time, waits for the player to leave the buttons alone, stops when they step in, and puts their cursor back when they used the M8 in the last two minutes.
- **midi** sends notes and CCs to the M8's USB MIDI port, so it never needs the cursor, and reads the M8's MIDI clock (`--clock`).
- **audio** records the M8's USB audio input through PipeWire or PulseAudio, beside any other program recording it, and measures it for `m8_listen`. It presses nothing, and stamps what it hears with the song position the model shows.
- The **bridge** and the **web UI** are the player's way in when omm8 holds the port: the screen in a browser, or m8c on a pseudo-terminal. Their presses go through omm8, which records them as the player's.

## Packages

Packages depend downwards: `wire` ← `profile` ← `raster` ← `view` ← `model` ← `editor` ← `turns` ← `ui` ← `mcpserver`, with `transport` and `device` under `editor`, `bridge` on `device` and `model`, `audio` on `profile` alone, and `midi` on nothing. Only `cmd/omm8` and `mcpserver` put the pieces together.

| Package                | Contents                                                                                                                                                                                                                                                                                                     |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `cmd/omm8`             | The command: `detect`, `screen`, `press`, `replay`, `serve`, `bridge`, `call`, `manual`, `skills`, `prompt`, `config`, `version` ([cli.md](cli.md)). A flag on the command line wins over the environment (`OMM8_TOOLS`), which wins over the settings files. A closed stdout ends the command.              |
| `internal/settings`    | The settings files, the user's and the project's (`.omm8/config.json`): the flags' defaults and table recipes. A project's file may not choose the manual nor put the web UI off loopback (`Trusted`).                                                                                                       |
| `internal/wire`        | SLIP, packets, buttons, outgoing messages. No I/O.                                                                                                                                                                                                                                                           |
| `internal/recording`   | The `OMM8REC1` recording format.                                                                                                                                                                                                                                                                             |
| `internal/profile`     | What depends on the M8 model, firmware and font (below).                                                                                                                                                                                                                                                     |
| `internal/transport`   | The serial port (raw, exclusive, through Go's poller), USB discovery through sysfs, recording replay.                                                                                                                                                                                                        |
| `internal/raster`      | Draw commands to a character grid, the cursor (four bars at the corners of a rectangle, or a background), the accent colour, grid inference for unknown fonts, the text render.                                                                                                                              |
| `internal/device`      | The connection: the reader goroutine, the handshake, presses, waits, recordings, the raw stream for m8c.                                                                                                                                                                                                     |
| `internal/view`        | A screen to a View: kind, number, cursor cell, grid rows, parameters, playback, prompt.                                                                                                                                                                                                                      |
| `internal/model`       | Snapshots, who changed what, changes, staleness; the notes omm8 plays itself (keyjazz, MIDI), so they aren't read as playback.                                                                                                                                                                               |
| `internal/songflow`    | How the song plays from the cells seen: loops at empty cells, the SNG and HOPFF that change them.                                                                                                                                                                                                            |
| `internal/explain`     | What a table does, from its rows and the tempo: loops, speed, chance, randomness, commands on the whole song. Where a song's randomness and control are (the generative map).                                                                                                                                |
| `internal/recipe`      | Table recipes: their JSON, their settings' types, expanding them to rows; omm8's own in `builtin.json`.                                                                                                                                                                                                      |
| `internal/conductor`   | A timeline of events in bars or times to the effect commands of a conductor track, bar by bar.                                                                                                                                                                                                               |
| `internal/observer`    | Settled screens to the model.                                                                                                                                                                                                                                                                                |
| `internal/safety`      | Refuses EDIT on prompts, dangerous project items, the song snapshot's recall and an unmeasured M8; the checked press sequence.                                                                                                                                                                               |
| `internal/editor`      | Checked navigation and edits, receipts, the declarative writes and reads, and `Restore`: the way back to the player's view, along a trail of what the action moved (the song cell, the chain row, the current instrument and its parameter, the project's item).                                             |
| `internal/turns`       | One action at a time: BUSY, STOPPED, force, the cursor put back (or a note saying it could not be), the result text.                                                                                                                                                                                         |
| `internal/midi`        | MIDI out through ALSA raw MIDI, and the M8's clock in. Opened without blocking: a port another program holds fails at once, and one omm8 holds is closed to other programs.                                                                                                                                  |
| `internal/audio`       | The M8's audio: recorded through PipeWire or PulseAudio, measured window by window, summed up for `m8_listen` ([listening.md](listening.md)).                                                                                                                                                                |
| `internal/mcpserver`   | The MCP tools ([mcp-tools.md](mcp-tools.md)), the connection on demand, the UI and the pty, the background work. With `serve --tools`, it offers only some tools, only the bullets of the instructions whose tools it offers, and says so: in the instructions, and in an answer that names a tool it lacks. |
| `internal/ui`          | The web UI: Server-Sent Events, `POST` for buttons, embedded assets. `/live` (tempo, position, levels) answers 204 without `--clock` or `--audio`.                                                                                                                                                           |
| `internal/bridge`      | m8c through a pseudo-terminal. omm8 keeps no descriptor of m8c's end, so a closed m8c reads as EIO, and the bridge lets go of m8c's buttons and keyjazz note then. One writer for m8c's port, and m8c's redraws run in omm8's turn (`Bridge.Redraw`).                                                        |
| `internal/manual`      | Dirtywave's manual for `m8_manual` and `omm8 manual`: downloaded once (pinned, checked by SHA-256) into the user's cache, or read from a copy; its text by page, its sections from the PDF outline, and a word search.                                                                                       |
| `internal/reference`   | The M8 reference for agents (`topics/`, embedded), digested from the manual.                                                                                                                                                                                                                                 |
| `skills`               | The agent skills omm8 comes with, one folder each (`SKILL.md` and its references), embedded for `omm8 skills`; the roles they play, with the tools each uses (`serve --tools`, `Role.Extra` for a live role's tools its skill doesn't name) and their system prompt (`omm8 prompt`).                         |
| `internal/vm8`         | A virtual M8 for tests, drawn from the profile: the song (live mode, selections), chains, phrases, grooves, tables, instruments and modulators (a stand-in, not any M8 engine), the project, mixer, effect settings, scales, EQ editors, pool, MIDI mappings and file browsers.                              |
| `internal/golden`      | Makes and reads the golden files of the recordings.                                                                                                                                                                                                                                                          |
| `testdata/recordings/` | Real sessions, one folder per hardware model ([README](../testdata/recordings/README.md)).                                                                                                                                                                                                                   |
| `tools/dev/`           | Developer helpers: audio recording, `audiostats`, `presstime`, MCP calls through a FIFO or a bridge, `pr.sh` for pull requests ([tools.md](tools.md)).                                                                                                                                                       |

The module path is `omm8`. The packages are under `internal/`, `skills` excepted, which stays at the top so users find the skills on GitHub: the module is a program, not a library.

## Profiles

Every screen coordinate, timing and firmware quirk lives in `internal/profile`, and nowhere else, so other M8 models (the Model:01, the headless M8, clones) cost a description and a recording, not a rewrite.

A profile is **hardware × firmware × font**, resolved from the M8's SystemInfo packet at connection, and again whenever it changes (the player can switch fonts at any time):

- **Hardware**: screen size, USB IDs, MIDI card name, the audio device, fonts (cell size and origin), cursor styles, press timing, the waits for the screen (`Waits`: the handshake, a serial write the M8 must take, a press's redraw, the screen settling before and after presses and prompts, the cursor's blink, an EQ editor opening, a note showing in the track display, the pacing of a MIDI mapping), and capabilities (own buttons, MIDI).
- **Firmware**: a version range, the layout in character cells (titles, grids and their columns, lists, the track display and the views without one, view map, message rows, prompts, the parameter an instrument draws first, the placed values of the mixer, effect settings, scale and EQ editors, with the other names their labels show and the names they step through), cell formats (which also tell when a placed view is fully drawn), the FX list, the double-tap window, the transpose and note steps, the chords between views (live mode included) and the last number of each kind, shared marks, a new project's grooves, the dangerous project items and the views where shift+edit recalls the song snapshot.
- **Patches**: small named changes for one hardware, firmware range or font, each with its evidence, so a model's quirks don't fork the shared descriptions.

`Resolve` always returns a profile. When a part is unknown it picks the nearest one and lists its guesses in `Notes`; the profile is then unverified, and the commands and the UI say so. `safety.CheckConn` refuses EDIT on an unverified profile unless the connection was opened with `--unverified` (`device.Options.Unverified`). The Model:02 on firmware 6.2 to 6.6.5 with the large font is verified. The Model:01, the headless M8 and the beta are described from their specifications but unverified.

Code asks the profile for capabilities, never for a model.

Themes are not in the profile: the player picks the colours. The reading tells roles apart by their colours being different, never by their values: the cursor by its corner bars or background, labels by the colour of the words at column 1, the accent by the cursor's text. `TestOtherThemes` (`internal/golden`) replays every recording repainted (inverted, rotated, and with two roles merged into one colour) and checks that it reads the same, and `TestThemes` (`internal/editor`) writes through a virtual M8 drawing in other themes. A theme whose accent is its text colour loses only the view map's level (a fallback for finding the way back: `Home` takes the profile's chords back first) and the accent line.

## Concurrency

- **One goroutine reads the connection.** It decodes, applies draw commands under a mutex, and wakes waiters by closing a channel that is then replaced. Waits take a context and a condition.
- **One writer to the M8.** Messages go out under one lock. A write the M8 doesn't take within `Waits.Send` fails the connection, and later writes fail at once, so nothing waits on a frozen M8.
- **Two hands, one button state.** omm8's buttons and the player's (bridge, web UI) are sent together under `buttonsMu`. omm8 puts no new button down while the player holds one (`device.PlayerHeldError`). The editor counts the player's button states (`PlayerPresses`) and stops with STOPPED at its next press after one.
- **One cursor, one lock.** `turns` holds it for an editor action or a raw press sequence (`Raw`). The UI and the pty don't take it: the player's presses go straight to the M8, and an action they interrupt stops. When an action ends, cancelled or not, `turns` lets go of whatever omm8 still holds.
- **Background work in the server**, each part with its own lock: background batches (`m8_batch`), CC sweeps (`m8_midi_cc`), the note-offs of `m8_midi_note`, the audio recorder (`--audio`) and the clock reader (`--clock`). They run on the server's context, not the request's: cancelling the request that started a batch or a sweep stops nothing, `stop=true` does. `Server.Close` stops them, sends the pending note-offs, closes the MIDI port, then takes the turns lock to close the connection.
- **Contexts everywhere.** Cancelling an MCP request stops its presses between two chords. What must end an interrupted action (letting go of EDIT, a picker going back, closing a selection) runs without the cancel.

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
make device           # on a real M8 (below)
```

- **Lint.** `make lint` runs `go vet`, gofmt, staticcheck (`go tool staticcheck`, which downloads itself on first use) and shellcheck. `make md-check` checks the Markdown without changing it.
- **Golden recordings.** For each recording in `testdata/recordings/`, a golden file holds what omm8 reads at every settled frame: text, cursor, accent and View. `raster` and `view` must read the same. After a deliberate change to the reading, check the failures, then rewrite them: `make golden`.
- **The virtual M8.** `editor`, `turns`, `mcpserver`, `ui` and `bridge` run against `internal/vm8`, including dropped presses and the user pressing mid-write.
- **No device in `make test`.** `make test` and `make race` empty `OMM8_DEVICE`, and the server's tests replace its openers of the M8, its MIDI and its audio.
- **On the device.** `make device` runs `TestDevice` (`internal/turns`): it writes, then empties, a free song row at the end of track 1, and table FF when it is empty. While its phrase exists, it reads the mixer, effect settings, scale 00, each EQ editor, the pool, an instrument, the MIDI mappings, the project and groove 00, writes one value of each as it already is, and checks that the cursor is back. A failed step's writes are emptied all the same. MCP calls go through a real client with `omm8 call` ([cli.md](cli.md#mcp-calls)).

## Left to do

What the last review left for later, and what only the M8 can confirm, is in [backlog.md](backlog.md).

Features the jams asked for:

- **Confirm a TYPE change** on the user's edited instrument. The M8 asks `LOSE CHANGES TO INSTRUMENT?`; omm8 answers OK only for an instrument it set up itself (`model.SetUp`), CANCEL otherwise. `m8_instrument` could confirm it with `allow_dangerous`, for a change the user asked for.
- **Type instrument names.** `m8_project` types the project's NAME with the character picker (`setName`); `m8_instrument` still refuses an instrument's NAME (`TextParams` in the profile).
- **Melody variations put back afterwards.** `m8-perform` ([skills/](../skills/)) plays sweeps, throws and cues over MIDI, and `m8_batch` times them; a move that varies a melody, then puts it back, is still to write.
- **Composite tools** that do the clicking around in one call, as `m8_save` and `m8_load` do with the file browsers, spare agents a batch of checked presses. Which other screens need one is still to see.

For developing omm8:

- **Lend the port.** `TIOCEXCL` lets one process hold the M8, and a running `omm8 serve` keeps it. A second command (`screen`, `press`, `call`, `bridge`, `make device`) then fails, and so does a dev build tried beside a jam. Worse, a server whose web UI is open, or with `--pty`, retries every 2 s and takes the port back as soon as it is freed. The holder could lend it instead. `omm8 serve` listens on a control socket (`$XDG_RUNTIME_DIR/omm8.sock`). When `device.Open` finds the port busy, it asks the holder through the socket. The holder takes the turns lock (`Raw`), drops its connection, and its `Conn` answers BUSY ("lent to `omm8 screen`, pid N") until the borrower's socket closes, crash included. The UI stream and the pty go through `Conn`, so they wait too. Then the next call reconnects, and `MarkStale` re-reads what changed meanwhile. The borrower is one more party taking turns on the M8. Releasing the port while idle would not do: the observer must keep watching the player.
- **Check the Markdown in CI.** The CI job's Node is 20, and cSpell needs 22.18 and npm: until the job has them, its "Check the Markdown" step only warns.

From before:

- **Try m8c on the device.** The pty passed with a stand-in for m8c; it has not met the real thing. (MIDI has: CCs, mappings, sweeps and cues work on the Model:02.)
- **Click through the web UI's Tools card in a real browser.** It was checked with `curl` and screenshots only.
- **Offer only the tools the device supports**, such as no MIDI tools without a MIDI port. Today they answer FAILED.
- **Take turns with observed presses.** The player's presses through the UI or m8c are recorded as theirs, and an agent's action stops at its next press after one. omm8 could queue its presses between theirs instead.
- **`omm8 calibrate`**: a guided tour of the views, recorded into `testdata/recordings/<model>/`, from which a new model's description is written and tested. Until then, `--record` on `omm8 press`, `serve` or `bridge` makes the recording.

### Known gaps

Reviews of the whole code base looked for what could surprise the player or damage their song. What could change the song, the settings or the files unasked, or leave a button or a note held, was fixed. These were judged less serious and are left to do; the larger ones, and those to check on the M8, are in [backlog.md](backlog.md). "Plausible" ones were read in the code, not reproduced on the device.

The editor:

- **The in-place fallback is silent.** While the song plays, `m8_write_phrase` builds a new chain at a free row at the end of the song. With none free, it builds it in place, and the track may run ahead while the chain is short; nothing in the answer says so. `FreeSongRow` also looks only at the target track, in the last 16 rows.
- **A failed out-of-the-way build can leave its chain** when the user stepped in or the call was cancelled: omm8 presses nothing more and the error says where (song row and track), for `m8_set_song` to empty. A retry picks another free row.
- **`adjust` gives up when every press of a batch is dropped** ("value stuck"), though dropped presses are expected during playback. The write stops safely with its receipts.
- **The `00` probe.** On a hex cell showing `00` with no check function, `adjust` presses `edit+right` to learn the column's step, which briefly changes the value.
- **Stepping a TYPE or a named value** passes through the values in between. On an unedited instrument, each intermediate TYPE resets its parameters with no prompt (plausible). With dropped presses it can give up between two values; the receipt keeps the old one.
- **`m8_instrument` with `type`** resets an instrument's parameters when the type changes. On an edited instrument the M8 asks first and omm8 cancels; on an unedited one nothing warns.
- **`confirmLoss`** (`LOSE CHANGES TO INSTRUMENT?`) reads the cursor before the double-tap wait of its EDIT, where the file browsers now read it after.
- **Presses that don't count the player's.** `MIDIMap` doesn't check the cursor again before its OPTION hold, so a user move in that moment maps the CC to another parameter; neither it nor the picker's held EDIT checks the player's presses through omm8.
- **A selection left open by hand.** When `MoveCursor` finds no cursor on the song view, it presses OPTION once, which would also close (copy) a selection the player left open.
- **A phrase shared through its chain** is found from the song cells omm8 has seen: a chain also used further down the song, unseen this session, is missed.
- **The setFX names.** On an empty FX cell, a command the step's instrument doesn't offer is found out after EDIT (the cell is cleared again): the profile lists only the global commands, not each instrument type's.
- **`m8_conductor` needs a phrase** somewhere in the song before it writes: it reads the groove first, and the groove view opens from a phrase.
- **What Restore leaves.** Views omm8 can't open (prompts, pickers, file browsers) are not put back. When the player was on another view, the cursors of the mixer, effect settings, EQ editors, scale and groove stay where the action left them. When Restore doesn't run (the player idle for two minutes, or a claim), the current instrument is the last one the action passed.
- **The double-tap window is omm8's own.** A user's EDIT less than 0.6 s before omm8's lone EDIT makes a double tap. The window is tiny, and `createHere` checks what was created.

Turns, the model and the observer:

- **The observer can starve.** It records a screen after 80 ms without new text in the view's area. The M8 redraws the play marker every 16 ms, but only changes count, and the track display is outside that area: at 120 BPM it recorded each step within about 130 ms (measured in the song and phrase views). A step shorter than 80 ms (above about 187 BPM with the default groove) would leave no quiet moment, and user edits would go unseen while their cells still look fresh (plausible, not measured). A maximum age, after which it records anyway, would fix it; a forced reading should then take only the playback, since a screen read mid-draw can truncate a value.
- **Instrument parameters are checked only in part.** A frame counts when TYPE is drawn first and nothing is still drawing or cut short, and a grid row shown as a parameter is left out; another truncated value can still be recorded as a user change. A scale's body drawn under the next scale's title matches every format.
- **A partial grid counts as complete** in `FindChainRow` (`m8_read` checks for 16 rows, that does not), so omm8 may create a phrase that exists.
- **`ChangesSince` keeps 500 changes** and drops older ones without saying how many.
- **Restore sees only the player's presses through omm8.** A move on the M8's own buttons in the last moment of an action shows only on screen, and the cursor may be moved back over it (plausible; moves only, no edits).
- **Mappings are forgotten** whenever the model goes stale, prompts included (`m8_instrument`'s type change too), so `m8_midi_cc` loses the channel it learned.
- **Picker detection** needs only a `>` line and rows of 3-letter words, which another unknown view could match.
- **Not measured on the M8:** whether it asks before a song snapshot's recall, and what it does with none (`Safety.SnapshotRecall`); an octave step on a note under a scale (taken as 12 semitones); the project SCALE's first digit as the key; whether a mapping row's CH filters CCs when CC MAP CHAN is ALL; the waits `Send` (1 s), `EQOpen` (1.5 s, from one observation), `Selected` (500 ms), `Note` and `NoteShown`.

The device, the server and the UI:

- **`--listen` off loopback**, given on the command line or in the user's settings file, serves `/buttons` and `/call` (with `allow_dangerous`) to the network, unauthenticated. The Host and header checks only guard loopback, so listening on 0.0.0.0 turns off the Host check ([dev-container.md](dev-container.md#without-vs-code)). A project's settings file can't set it.
- **`allow_dangerous` covers a whole chord sequence**, moves included, not only its last EDIT.
- **A press between `Close`'s release and its disconnect stays down.**
- **A second Ctrl+C can't stop a hung `Close`.** A serial write the M8 doesn't take no longer hangs it (`Waits.Send`), but `Close` still waits on the turns lock with no timeout.
- **A recording that stops under `serve --record` goes unreported**: `Server.Close` drops the error `Conn.Close` returns; only `omm8 press` reports it.
- **Lean sessions** (`serve --tools`): some tool descriptions still name tools the role lacks (`m8_batch`'s examples, `m8_project` naming `m8_save`, `m8_conductor` naming `m8_groove`, `m8_set_song` naming `m8_write_phrase`). The instructions tell the agent that such a tool is out of reach; answers add it themselves.
- **Two omm8 processes run as root can share the port**: `TIOCEXCL` doesn't stop root. A `flock` on the device would.
- **`transport.Find` takes the first M8** when several are plugged in.
- **Smaller:** a failed UI session is cached by `sync.Once`; `Raw` ignores ctx while it waits for the lock; a partial `m8_press` with `REFUSED` is answered as text, not an error.

Docs and tools:

- **`tools/dev/mcp_send.sh` can hang** on a FIFO nobody reads; `record_m8.sh` can cut its output short; `fetch.sh` leaves a temporary directory behind.
- **CI** pins `upload-artifact` by hash but `checkout`, `cache` and `forgejo-release` by tag, and any `v*` tag publishes a release.
- **Live performance advice** ("use unused rows") doesn't say how to check that a row is unused.
