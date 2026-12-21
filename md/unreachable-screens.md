# Unreachable screens

A design for reaching the M8 screens and numbered things that omm8 can't
open, starting with tables 80 to FF. Tables 80 to FF are built (branch
`feature/unreachable-screens`); the inventory of the rest is below; the
tools for generative tables are not built.

## The gap

Tables 80 to FF belong to no instrument: a phrase or table plays them with
`TBX` (aux table), and the M8's demo `DEMOS/GEN_FLUTEALCHEMY.M8S` keeps its
harmony and vibrato there (`TBX80`, `TBX81`). `m8_read` couldn't read them:

```
m8_read {"what":"table","number":"80"}
FAILED: cannot step from instrument 7F toward 80
```

[`OpenTable`](../internal/editor/instrument.go) went to the instrument of the
same number, then to its table, and instruments end at 7F.
[`SetTable`](../internal/editor/declarative.go) opened tables the same way, and
`m8_set_table` took only an `instrument`, so it couldn't write them either.

## What the M8 does (6.6.5)

Seen on the device on 2026-12-21, by hand with `omm8 press`, recorded in
`testdata/recordings/model02/table-*.bin`:

- The table view steps its own number past 7F: from table 00, `option+up`
  eight times reached table 80 (one press per 16 tables, as on the
  instrument view), and `option+right` reached 81.
- The table view titles them `TABLE 80` and draws them like any table, with
  no instrument parameters.
- Stepping the table view's number through tables 00 to 7F makes each one's
  instrument the current one (the instrument view's number): after table 00
  to 81, shift+left showed `INST. 70`. Tables above 7F leave it as it was.
- Nothing wraps: `option+up` from F0 gives FF, then neither `option+up` nor
  `option+right` moves; `option+down` from 0F gives 00, then neither
  `option+down` nor `option+left` moves.
- shift+up from table 80 opens the current instrument's modulators
  (`INST. MODS 70`); shift+down there goes back to table 80. shift+left
  goes to the instrument view (`INST. 70`).
- A table above 7F gets its speed from a `TIC` in it: tables 80 and 81 of
  `GEN_FLUTEALCHEMY` have `TIC60` in every column of row F.

Checked by ear (`m8_listen`, a WAVSYNTH sine, firmware 6.6.5):

- `TBX` runs a table on a track that plays no note, and it moves on row by
  row: a `TSP07` on its row 1 raised the other track a fifth.
- A `TIC` on a row the loop never reaches sets the table's speed: with
  `TIC60` only on row F, a loop on rows 0-2 stayed on row 0.
- `TSP` is an absolute song transpose (`TSPF4` an octave down, `TSP00`
  back); the project's TRANSPOSE doesn't show it.
- Why 20 s of `GEN_FLUTEALCHEMY`'s audio showed no move of the chord is
  not known.

Not checked yet:

- Whether the "current instrument" the table view moves is also the one a
  new note takes: shift+right from a phrase opens the instrument of the step
  under the cursor, whatever the table view did.

## Plan

### 1. Tables 80 to FF (built)

- **Opening.** A table opens through its instrument up to 7F, as before.
  Above 7F, `openAuxTable` opens the table view from wherever omm8 reaches
  one, then steps there with [`stepTo`](../internal/editor/nav.go). The
  highest instrument and table are `Firmware.Nav.Last` in
  [internal/profile](../internal/profile/).
- **Reading.** `m8_read {"what":"table","number":"80"}` answers as for any
  table, from what omm8 has seen when it is current.
- **Writing.** `m8_set_table` takes `table` (00-FF) or `instrument` (00-7F).
  `tic` is refused on a table above 7F: a `TIC` row sets its speed.
- **Putting the user back.** `Restore` puts a user left on table 80 back
  there (tested on the virtual M8).
- **Moving the instrument.** The steps change the current instrument, so the
  editor keeps the one it started from, and `Restore` steps the instrument
  view back to it before it puts the cursor back.

### 2. An inventory of what else is out of reach

Every view the M8 6.6.5 showed, from shift+arrows on each view of the main
row (2026-12-21, `GEN_FLUTEALCHEMY` loaded), and the views the manual names
behind EDIT, against what omm8 reaches:

| View                                       | How the M8 reaches it                              | omm8                                                                                                         |
| ------------------------------------------ | -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| Song, chain, phrase                        | the main row (shift+left/right)                    | read and write (`m8_read`, `m8_set_*`, `m8_write_phrase`, `m8_goto`)                                         |
| Instrument 00-7F                           | the main row                                       | read and write (`m8_read`, `m8_instrument`)                                                                  |
| Table 00-FF                                | the main row; option+arrows step the number        | read and write (`m8_read`, `m8_set_table`), 80-FF since this branch                                          |
| Instrument modulators (`INST. MODS`)       | shift+up from the instrument or table view         | read and write (`m8_read` instrument `mods`, `m8_instrument`)                                                |
| Groove 00-FF                               | shift+up from the phrase view                      | read and write (`m8_read`, `m8_groove`)                                                                      |
| Project                                    | shift+up from the song or chain view               | its settings (`m8_project`) and SAVE (`m8_save`)                                                             |
| Mixer                                      | shift+down from any view of the main row           | read and write (`m8_mixer`)                                                                                  |
| Live mode                                  | shift+left on the song view                        | entered and left by the writes and cues                                                                      |
| Effect settings (`X`)                      | shift+down from the mixer                          | read and write (`m8_effects`)                                                                                |
| Scale editor (`SCALE 02`)                  | shift+up from the groove view                      | read; KEY and the notes' EN written (`m8_scale`)                                                             |
| Instrument pool                            | shift+up from the instrument modulators            | read; DRY, MX, DE and RV written (`m8_instrument_pool`)                                                      |
| EQ editors (mixer `EQ`, effects' INPUT EQ) | EDIT on the mixer's `EQ` or an effect's INPUT EQ   | read and write (`m8_eq`)                                                                                     |
| Instrument EQ banks                        | EDIT on the instrument's `EQ`                      | **not reached**: the bank shows in `m8_instrument_pool`, but its editor isn't opened                         |
| MIDI settings, MIDI mappings               | EDIT on the PROJECT > MIDI rows                    | **not reached**: `m8_midi_map` makes a mapping from the instrument view, but the list of mappings isn't read |
| Effect help (the effect picker)            | EDIT held, up or down, on an effect command        | reached: the writes pick commands with it                                                                    |
| Theme, system settings, render, file views | EDIT on PROJECT items (dangerous ones are guarded) | **not reached on purpose**: dangerous, only by `m8_press` with `allow_dangerous`                             |

Nothing is above the project view, and nothing below the effect settings.
None of the views out of reach is small enough to build without being asked
for; they go under _Next_ in [DEVELOPMENT.md](../DEVELOPMENT.md): the
effect settings and the scale editor first, since a song's sound and key
depend on them.

### 3. Docs and tests (done)

- Recordings in `testdata/recordings/model02/` (`table80-*.bin`: `m8_read`
  of table 80 from the song view, from the instrument view, and while the
  song plays; `table-*.bin`: the steps by hand), with golden files and tests
  that replay them (`internal/editor/table_test.go`), beside tests on the
  virtual M8, which now has instrument and table views.
- `make device` covers a table above 7F: it writes rows of table FF when it
  is empty, reads them, and empties it.
- [protocol-notes.md](protocol-notes.md): what the device showed.
  [mcp-tools.md](mcp-tools.md) and the `tables` topic of `m8_docs`: tables
  80 to FF, reached by number. A line in [CHANGELOG.md](../CHANGELOG.md).

## Then: tools for generative tables

Once tables 80 to FF are reachable, omm8 can help agents write generative
music: songs whose phrases hold few notes, and whose tables roll dice (`RNL`,
`RND`, `CHA`) and run alongside the voices (`TBX`). The M8's demo
`GEN_FLUTEALCHEMY` is built that way. These ideas go roughly from the
cheapest to the largest; each is its own step, built when the user asks.

1. **A free table, picked for you.** `table: "auto"` in `m8_set_table` takes
   a table above 7F that no `TBL` or `TBX` omm8 has seen uses, as `m8_clone`
   takes a free chain, and answers its number.
2. **A `generative` topic in `m8_docs`.** The patterns, each with its rows:
   `RNL` and `RND` beside the command they randomize; `CHA` for "sometimes";
   `TIC` on the last row; a `HOP` loop; `TSP` in a table for key changes;
   `VMV` with `REP` for a fade; a groove of one long step for a conductor
   track; a phrase that loops on itself above an empty song row. Only
   documentation, and every table an agent writes gets better.
3. **Receipts that explain.** A table write answers, beside its receipts, what
   the table does: how long its loop lasts at the current tempo, the chance
   of each row, the range each `RNL` or `RND` covers (`TSPFA` with `RNL06`:
   transposes the whole song every 4 s, 75% of the time). It flags the
   commands that act on the whole song (`TSP`, `VMV`, `DJC`): in a table the
   player shares, they change the player's song too. A pure function of the
   rows and the tempo: no device time.
4. **Recipes, written declaratively.** `m8_table_recipe` writes a named
   pattern with a few settings: `vibrato` (chance, speed and depth at most),
   `transpose` (range, chance, every how many bars), `drift` (a modulator's
   rate), `gate`, `octave`. It expands to rows, writes them as `m8_set_table`
   would, and answers the rows, so the agent sees them and can edit them.
5. **A conductor timeline.** Events in bars or seconds ("start table 81 at
   0:08, fade from 1:36 over 32 s, end at 2:08") become a groove of one long
   step, a conductor phrase (`TBX`, `VMV` and `REP`, `SNG`) and an ending
   phrase (`RMX`, `OFF`, `HOPFF`). Built on `m8_groove` and
   `m8_write_phrase`.
6. **A generative map in `m8_read`.** A song read with `generative` lists
   where the randomness and the control are: loops (`HOP`), random and chance
   commands, aux tables and who starts them, conductor tracks (long grooves),
   commands on the whole song. That is what a person needs to explain a song
   like `GEN_FLUTEALCHEMY`, and today it takes a read of every chain, phrase
   and table.
7. **Listening to the results.** With `m8_listen`
   ([listening.md](listening.md)), play a generative song several times and
   report how loudness and key vary between runs, whether a `REP` fade
   bottoms out or wraps, and whether some roll of the dice clips.

Ideas 2 and 3 come first: cheap, almost no device time, and they make every
table an agent writes easier to understand.

## Working on it

- Branch `feature/unreachable-screens`, in its own worktree.
- Other sessions use the M8 too. Before any use of the device, ask them for
  a gap, wait for each to answer, and tell them when it is over.
- `GEN_FLUTEALCHEMY` stays unchanged: reading it is fine, writing to it is
  not. Every write, `make device` included, happens in a new song, after the
  user agrees to start one. Don't load or save unless the user asks.
- Done when `make build lint test race` pass, `make device` passes on the
  M8, and reading table 81 of `GEN_FLUTEALCHEMY` gives the rows below.

| Row | FX1     | FX2     | FX3     |
| --- | ------- | ------- | ------- |
| 0   | `TSPFA` | `RNL06` | `CHAC0` |
| 1   | `HOP00` | `HOP00` | `HOP00` |
| F   | `TIC60` | `TIC60` | `TIC60` |
