# Unreachable screens

A design for reaching the M8 screens and numbered things that omm8 can't
open today, starting with tables 80 to FF. Nothing here is built yet.

## The gap

Tables 80 to FF belong to no instrument: a phrase or table plays them with
`TBX` (aux table), and the M8's demo `DEMOS/GEN_FLUTEALCHEMY.M8S` keeps its
harmony and vibrato there (`TBX80`, `TBX81`). `m8_read` can't read them:

```
m8_read {"what":"table","number":"80"}
FAILED: cannot step from instrument 7F toward 80
```

[`OpenTable`](../internal/editor/instrument.go) goes to the instrument of the
same number, then to its table, and instruments end at 7F.
[`SetTable`](../internal/editor/declarative.go) opens tables the same way, and
`m8_set_table` takes an `instrument`, so it can't write them either.

## What the M8 does (6.6.5)

Seen on the device on 2026-12-21, by hand with `m8_press`:

- The table view steps its own number past 7F: from table 00, `option+up`
  eight times reached table 80 (one press per 16 tables, as on the
  instrument view), and `option+right` reached 81.
- The table view titles them `TABLE 80` and draws them like any table, with
  no instrument parameters.

Not checked yet:

- Whether stepping the table view's number also changes the current
  instrument (the one a new note takes), below 80 and above it.
- What `option+down` and `option+left` do at 00 and FF (wrap or stop).
- Where `shift+up` (to the instrument view) goes from a table above 7F.
- Where a table's speed comes from above 7F, with no `TBL.TIC`: a `TIC` on
  the last row, or on the `TBX` row of the phrase.

## Plan

### 1. Tables 80 to FF (the feature)

- **Opening.** A table opens through its instrument up to 7F, as now. Above
  7F it opens the table view from wherever omm8 can reach one (any
  instrument's table), then steps there with
  [`stepTo`](../internal/editor/nav.go), which already steps by 16 and by
  one. The chords stay in the profile (`Firmware.Nav.Step`); any limit (the
  highest instrument, the highest table) goes in
  [internal/profile](../internal/profile/), not in the editor.
- **Reading.** `m8_read {"what":"table","number":"80"}` answers as for any
  table, from what omm8 has seen when it is current. The observer files
  `TABLE 80` under `known` like the others.
- **Writing.** `m8_set_table` takes `table` as well as `instrument` (one of
  the two). With `table` above 7F there is no `TBL.TIC`: refuse `tic` there,
  and say so in the tool's text (a `TIC` row sets the speed).
- **Putting the user back.** `Restore` already calls
  `GotoNumbered("table", n)`; check that a user left on table 80 gets put
  back there, and test it.
- **Moving the instrument.** If stepping the table view changes the current
  instrument, put it back after, as the other writes do.

### 2. An inventory of what else is out of reach

List every view and numbered thing the M8 6.6.5 has, against what omm8
reaches (`m8_goto`, `m8_read`, the writes). Candidates: EQs (the instrument's
and the mixer's), the effect settings view (`X`), MIDI settings and
mappings, the scale editor, the instrument pool. Write the list in this page.
Build only what is small and asked for. The rest goes under _Next_ in
[DEVELOPMENT.md](../DEVELOPMENT.md).

### 3. Docs and tests

- A recording of the steps above in `testdata/recordings/m8-model02/`, with
  tests that replay it (opening table 80 from the song view, from the
  instrument view, and while the song plays).
- `make device` covers a table above 7F: write a row of an unused one, read
  it, empty it.
- [protocol-notes.md](protocol-notes.md): what the device showed.
  [mcp-tools.md](mcp-tools.md) and the `tables` topic of `m8_docs`: tables
  80 to FF, reached by number. A line in [CHANGELOG.md](../CHANGELOG.md).

## Working on it

- Branch `feature/unreachable-screens`, in its own worktree.
- Other sessions use the M8 too. Before any use of the device, ask them for
  a gap, wait for each to answer, and tell them when it is over. Leave the
  song as you found it: don't load, save or start a new project unless the
  user asks.
- Done when `make build lint test race` pass, `make device` passes on the
  M8, and reading table 81 of `GEN_FLUTEALCHEMY` gives the rows below.

| Row | FX1     | FX2     | FX3     |
| --- | ------- | ------- | ------- |
| 0   | `TSPFA` | `RNL06` | `CHAC0` |
| 1   | `HOP00` | `HOP00` | `HOP00` |
| F   | `TIC60` | `TIC60` | `TIC60` |
