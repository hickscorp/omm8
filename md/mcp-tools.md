# MCP tools

The server (`omm8 serve`, stdio) is named `m8`. It keeps one connection to the M8 open and watches the screen all the time. Its built-in instructions explain the workflow to the agent.

## Know

| Tool        | What it does                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ----------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `m8_state`  | Presses nothing. Returns the view, the cursor, playback, an open prompt, whether the user is using the M8, the background batches of `m8_batch`, what omm8 has seen (`known`, as number ranges by kind), and the cells the user changed since the caller's last `m8_state`. Each cell is listed once, from its first value to its last, and only the latest 40 (`older_changes` counts the rest); omm8's own changes, already in its answers, are only counted (`omm8_changes`), so the answer stays small over a long session. Each caller (an agent, the web UI) has its own bookmark. While a prompt shows, `playing` is `null`: the prompt hides what tells. |
| `m8_read`   | Song rows, a chain, a phrase, a table or an instrument, as JSON. It answers from what omm8 has seen when that is current, and visits the screen otherwise.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `m8_docs`   | The M8 reference in [internal/reference/topics/](../internal/reference/topics/): effects, instruments, modulation, tables, shortcuts, live performance.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `m8_screen` | The screen as text, with the cursor and the accented cells.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |

## Write

You state the result you want. omm8 changes only the cells that differ, so repeating a call changes nothing. Every write returns a receipt for each cell it changed, with the value before and after.

| Tool                  | What it does                                                                                                                                                                                                                                                                                                                                                          |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `m8_write_phrase`     | Writes steps at a song position (track, song row, chain row), creating the chain and phrase if needed. While the song plays, a new chain is built at a free song row and put in its cell once its phrase is written; if the end of the song has no free row, it is built in place. If the write fails, the chain built out of the way is taken back out of the song.  |
| `m8_set_song`         | Puts chains into song cells, or empties them.                                                                                                                                                                                                                                                                                                                         |
| `m8_set_chain`        | Sets a chain's rows (phrase, transpose). With `exact`, rows not given are emptied. A chain used in several song cells is refused.                                                                                                                                                                                                                                     |
| `m8_set_phrase`       | Sets a phrase's steps (note, volume, instrument, 3 effects such as `ARP37`). With `exact`, the phrase is exactly the steps given.                                                                                                                                                                                                                                     |
| `m8_set_table`        | Sets an instrument's table rows and its speed (`tic`). Also takes `exact`.                                                                                                                                                                                                                                                                                            |
| `m8_instrument`       | Sets an instrument's type and its parameters by their on-screen labels, then returns all its parameters. It refuses NAME, which is text, and values of several cells such as an FM synth's `RATIO` and `LEV/FB` (one per operator), before changing anything. It reaches the instrument through a phrase, as the M8 requires: on a new project, write a phrase first. |
| `m8_mixer`            | Sets mixer levels by name (`MIX`, `OUTPUT VOL`, `TRACK 1` to `TRACK 8`, the `MX` `DE` `RE` returns, `INPUT` and `USB` with their sends, `LIM`, `DJF`, `OTT`), then returns them all; without levels it only reads them. It puts back the song view's track column, which the mixer's track row moves.                                                                 |
| `m8_play` / `m8_stop` | Plays from a song row, or stops.                                                                                                                                                                                                                                                                                                                                      |
| `m8_goto`             | Goes to a view. With a song row and track it follows the chain (and phrase) there; it never creates one: an empty cell is an error.                                                                                                                                                                                                                                   |

Chains and phrases are reached through the song cell or chain row that holds them, as on the M8. omm8 looks first where its model saw them; when the M8 shows something else there (the player changed the song meanwhile), it looks on the screen.

A phrase used in several places is refused unless `allow_shared` is set. Its title carries a mark (`*` or `^`), and editing it would change every use.

Every argument is checked before the first press: numbers are hex 00-FF (instruments 00-7F, rows 0-F, tracks 1-8), effects are three letters and a hex value, and a row given twice is refused. A mistake anywhere answers `FAILED` and changes nothing. With `exact`, the list (`steps` or `rows`) must be given: pass an empty list to empty a phrase, chain or table on purpose.

Each write answers with one of these:

| Answer    | Meaning                                                                                                                                            |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ok`      | Done. Receipts follow.                                                                                                                             |
| `BUSY`    | The user is using the M8, or the M8 shows a prompt, the effect picker or a view omm8 doesn't know (a file browser, settings). Nothing was changed. |
| `STOPPED` | The user acted during the write. Receipts follow for what was done before it stopped.                                                              |
| `FAILED`  | The write went wrong. The reason and the screen follow.                                                                                            |

Any changes the user made during the write come after the receipts. See [sharing-the-m8.md](sharing-the-m8.md).

## Perform (MIDI, never touches the cursor)

| Tool           | What it does                                                                                                                                                                                                                                                               |
| -------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `m8_midi_map`  | Maps a CC to an instrument parameter (a one-time write; the mapping is saved in the song). Mapping again is safe: an existing mapping is checked, not changed. omm8 forgets its mappings when it restarts, and `m8_midi_cc` says so for a CC it did not map: map it again. |
| `m8_midi_cc`   | Sets a CC value, or sweeps from one value to another over a duration in the background.                                                                                                                                                                                    |
| `m8_midi_cue`  | Cues a song row in live mode: the note number is the row, on channel 11.                                                                                                                                                                                                   |
| `m8_midi_note` | Plays a note through a track's MIDI input.                                                                                                                                                                                                                                 |

Notes, velocities and values are 0-127, CCs 0-119 (120-127 are MIDI channel mode messages), channels 1-16 and note lengths at most 60 s: a value out of range is refused (`FAILED: ...`), and nothing is sent. Notes still sounding when omm8 stops are ended.

## Several calls at once

`m8_batch` runs a list of tool calls in one call, so the agent doesn't wait between them: a series of presses, the notes of a melody, CC moves, several writes. Each step is `{"tool": ..., "args": {...}}`, with the arguments the tool takes in a call of its own, and goes through that tool: writes still take turns with the user, who can step in between two steps.

```json
{
  "steps": [
    {
      "tool": "m8_press",
      "args": { "chords": "down*2" },
      "expect": "cursor: row 8"
    },
    { "tool": "m8_press", "args": { "chords": "edit" } },
    {
      "tool": "m8_midi_note",
      "args": { "note": 60, "duration_ms": 200 },
      "at_ms": 500
    },
    {
      "tool": "m8_midi_note",
      "args": { "note": 63, "duration_ms": 200 },
      "at_ms": 750
    }
  ]
}
```

| Argument          | What it does                                                                                                                                                 |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `steps[].at_ms`   | The step starts no earlier than this many milliseconds after the batch started: the rhythm of a melody or of CC moves.                                       |
| `steps[].wait_ms` | The step starts no earlier than this many milliseconds after the step before ended.                                                                          |
| `steps[].expect`  | Text the step's answer must contain, such as `cursor: row 8`. Without it, the step counts as `FAILED`.                                                       |
| `keep_going`      | Runs every step. Otherwise the batch stops at the first step that answers `FAILED`, `BUSY`, `STOPPED` or `REFUSED`, and answers with that status.            |
| `quiet`           | Answers with only the steps that did not succeed and the last one.                                                                                           |
| `background`      | Answers at once and runs the steps on their own. `m8_state` lists the batches running and the last five to end. `m8_state` itself can't be a step then.      |
| `stop`            | Stops the background batches before their next step (a step under way gets up to 3 s to finish, so a write puts the cursor back), then runs `steps`, if any. |

Every step's tool and arguments are checked against the tool's schema before the first step runs, so a typo runs nothing. Values (hex, ranges) are checked by each tool when its step runs. A batch has at most 256 steps, and `at_ms` and `wait_ms` are at most 10 minutes.

## Low level

| Tool         | What it does                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `m8_press`   | Presses buttons (`shift+right edit*2 down*4`). A trailing `~` keeps a chord's modifiers down for the next chords, even in a later call; the first chord without `~` is pressed with them still down, then everything lets go (a plain `edit` only lets go): `edit~ down~ right~ edit` opens the character picker, moves in it, and writes the character; `down*3~` moves three times with EDIT still down. Unlike the writes, it doesn't wait for the user: read the screen first. The safety guard refuses any chord with EDIT on dangerous items (NEW, LOAD, SAVE, USB-DRIVE, system settings), on prompts (but a lone EDIT on cancel), and on views omm8 doesn't know such as file browsers; `edit+option` and a repeated EDIT only on song, chain, phrase and table views (and `edit+option` on a name, where it deletes a character). `allow_dangerous` lifts it. A chord refused in a picker (effect commands, the characters of a name) keeps EDIT held, so the picker stays open. A write first lets go of anything `~` left held. |
| `m8_keyjazz` | Plays a note on the current instrument without recording it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `m8_redraw`  | Asks the M8 to redraw the whole screen. The device's own screen flashes once.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |

For manual tests, `omm8 call TOOL 'json' [TOOL 'json'...]` calls the tools through a real MCP client. `omm8 call --fifo F` keeps one session open (and one connection, so prompts stay answerable) and runs `TOOL JSON` lines written to the FIFO ([cli.md](cli.md#mcp-calls)).
