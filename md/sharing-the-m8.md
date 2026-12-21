# Sharing the M8 with its player

The aim is for a person to play the M8 with its buttons while an agent works on the same song. Over USB, the M8 accepts button presses and sends its screen; it never reports its own button presses. omm8 works within that.

## The model: snapshots, not events

While connected, omm8 receives every change to the M8's screen, whoever caused it. On the M8, editing always happens on screen: the value under the cursor changes and is redrawn.

The observer reads each screen once the view's text has been quiet for 80 ms, and records the cells it shows. A cell is a song cell, a chain, phrase or table row's column, or an instrument parameter, each with its value and the time it was seen.

- **Snapshots, not replayed events.** A newer observation of a cell replaces the older one, so the order in which edits arrive can't corrupt the model. There is one ordered stream, the M8's screen, and it is the source of truth.
- **Unknown until seen.** What omm8 has never seen is unknown. `m8_read` visits it when needed.
- **Stale after prompts.** After a prompt (new or loaded project, clearing unused items...) or an unknown view (file browser), everything seen before is marked stale, because it may have changed off screen.
- **Half-drawn screens are ignored.** A row is recorded only if every cell has a complete format.

## Who changed what

Each change is marked:

- **`omm8`** when it's a cell the editor said it would edit, or a cell in the same row or instrument (inserting an effect also writes its value). The editor declares its targets before pressing.
- **`user`** otherwise. A cell only changes when someone edits it, so a change to a cell omm8 wasn't editing is the user's, even during an omm8 action.

Cursor and view moves count as the user's when omm8 hasn't pressed anything for half a second.

`m8_state` lists the changes the user made since the caller's last `m8_state`, so an agent can follow what the player does: one per cell, from its first value to its last, the latest 40. omm8's own changes are only counted there, since its answers carry their receipts; the web UI lists both. An agent and the web UI's tools card each have their own bookmark, and a write reports what the user changed during it without taking those changes from the next `m8_state`.

## Taking turns on the cursor

There is one cursor. omm8 can't lock the device's buttons, so it takes turns:

```mermaid
flowchart TD
  write[A write] --> idle{"Buttons left alone for 4 s,<br>within 6.5 s?"}
  idle -->|no| busy[BUSY: nothing changed]
  idle -->|yes, or force| press[Next edit press]
  press --> check{"Cursor still on the cell,<br>value one the presses can produce?"}
  check -->|no| stopped[STOPPED: receipts so far, cursor left to the user]
  check -->|yes, more to do| press
  check -->|yes, done| done["Receipts, the user's cursor put back<br>if they used the M8 in the last 2 min"]
```

1. **Before a write**, it waits until the user has left the buttons alone for 4 s, for up to 6.5 s. If the user is still going, it answers `BUSY` and changes nothing. `force` overrides this, for when the user asked for the change right now. The first write after omm8 connects watches the M8 for 1 s first, since omm8 has not yet seen what the user is doing. A user who takes the cursor during a write (`STOPPED`) counts as active again, so an immediate retry waits too.
   - The M8 must also not be in the middle of something: an open prompt (going to another view would cancel it), or a view omm8 doesn't know, such as a file browser or the settings, answers `BUSY`. `force` goes through those. Three things answer `BUSY` even with `force`, and on a claimed M8: an open effect picker or character picker (letting go of EDIT would write whatever it shows), and a button the user holds, from the web UI or m8c (the M8 gets both hands' buttons at once, so a SHIFT the user holds would turn omm8's DOWN into SHIFT+DOWN).
   - Buttons that `m8_press` left held (`~`) are let go of first.
   - **A claimed M8** doesn't wait. When the user says they aren't using the M8, the agent claims it (`m8_claim`): writes then skip the wait for the user, and the 1 s watch after connecting, and don't put the cursor back (step 4). The first thing the user does on the M8 ends the claim: the next answer says so, and writes take turns again. The agent gives it back with `m8_claim(false)` when the user wants it.
2. **Before each edit press**, the cursor must still be where the editor put it.
3. **After each press**, it must still be on the same cell, and the new value must be one the presses can produce. A press may be dropped or stopped at a limit, but nothing else is allowed. Any other result means the user is acting: the write stops with `STOPPED` and the receipts so far, and the cursor is left to the user.
4. **After a write**, if the user used the M8 in the last two minutes, the cursor goes back to the view and cell where it was; otherwise it stays where the write left it. After a failed action it always goes back, unless the user took it: a failure changed nothing worth showing. A turn that began in live mode ends in live mode, in the song view: going back to a chain or phrase would leave live mode, so the cursor isn't put back there.

What remains is a window of about one press, 30–60 ms. If the user changes the very cell omm8 is stepping, and their change happens to land on a value omm8's presses could also have produced, it goes unnoticed. That's rare, and the cell still ends up with the value omm8 was setting.

`m8_press`, `m8_keyjazz`, `m8_screen` and `m8_redraw` don't take turns: they act at once, without waiting for the user. Only the safety guard stands between `m8_press` and the M8, so an agent reads the screen right before pressing.

The player's buttons, from the web UI or m8c, are let go of when they leave: a browser tab that closes, hides or stops saying which buttons it holds (it repeats that every second), or m8c disconnecting. A new connection also starts by letting go of every button, in case an earlier session ended without doing so.

### Receipts

Each written cell reports `before` (the last drawing of the cell before the press) and `after` (the first redraw after it). Both come from the same ordered display stream.

For a value stepped with `edit+arrows`, the expected result follows from `before` and the steps. A mismatch is how interference is detected. Presses that were dropped and repeated are noted in the receipt.

## MIDI: changes without the cursor

USB MIDI reaches the M8 without touching the cursor or the view, so it works while the user edits. Only setting it up takes a turn, like a write: mapping a CC (`m8_midi_map`), reading the mappings (`m8_midi_mappings`), and entering live mode for a first cue.

- **CC** mapped to a parameter sets it absolutely (`m8_midi_map` once, then `m8_midi_cc`, with sweeps in the background).
- **Song row cues** in live mode (`m8_midi_cue`). Outside live mode, `m8_midi_cue` first enters it: the song view, where the cursor stays.
- **Track MIDI input** (`m8_midi_note`).

Writes through the cursor are for building material. MIDI is for performing.

## Tested on the device

A second thread sent raw button presses during omm8's writes, the way the device's own buttons would:

| Scenario                                                    | Result                                                                |
| ----------------------------------------------------------- | --------------------------------------------------------------------- |
| The user keeps pressing                                     | `BUSY`, nothing written.                                              |
| The user moves the cursor during a phrase write             | `STOPPED` after one cell, with its receipt.                           |
| The user edits another cell during a write                  | omm8 finishes its own cells and reports the user's change separately. |
| The user was in phrase 01, row 4; omm8 then edited chain 01 | The cursor went back to phrase 01, row 4, instrument column.          |
