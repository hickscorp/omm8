# Generative songs

Songs that come out different every time they play: few notes, and tables that roll dice beside them. Source: the effect commands of the manual (see effects and tables), and the M8's demo `DEMOS/GEN_FLUTEALCHEMY.M8S`, read on a Model:02 with firmware 6.6.5. Rows below are `row: FX1 FX2 FX3`; empty columns are left out.

## 1. The building blocks

- **Randomize a command: `RNL` beside it, or `RND` after it.** `RNL XY` randomizes the command to its LEFT, `RND XY` the previous one in its own column (the nearest above it), never one beside it; X and Y are how far each digit may move, 0 none to F full. `PAN00 RNLFF` pans anywhere; `PVB00 RNL25` gives a vibrato of speed 0-2 and depth 0-5 (gentle). In the first FX column, `RNL` randomizes the note and instrument (phrase) or the note and velocity (table).
- **Sometimes: `CHA`.** In a table, `CHA XX` is the chance (00-FF) of everything to its left on the row: `CHA80` about half the time, `CHAC0` about three times in four. In a phrase, `CHA XY` has a chance for the left (X) and the right (Y), 0 never to F always.
- **Loop a table: `HOP`.** In a table, `HOP XY` jumps to row Y, X times (`HOP00` on row 1 loops row 0 for ever: a row whose `HOP` hops, or whose `THO` moves the column, takes no time, seen on the M8; once a counted `HOP` such as `HOP10` has hopped its X times, its row lasts a row and what is on it plays). `THO 0X` hops the columns on its row at once: every column, while they keep in step.
- **Run a table beside the voice: `TBX`.** `TBX80` in a phrase starts table 80 on that track alongside the instrument's own table; `TBX00` stops it. Tables 80-FF belong to no instrument, so they are free for this (`m8_set_table` with `table`, or `table: "auto"` to pick a free one). Each track that starts it runs its own copy, and rolls its own dice. It runs, and moves on row by row, on a track that plays no note too (seen on the M8, 6.6.5).
- **Set a table's speed: `TIC`.** Tables 80-FF have no `TABLE TIC`. A `TIC` on the phrase row of the `TBX` sets it (manual), and so does a `TIC` anywhere in the table, even on a row the loop never reaches: `GEN_FLUTEALCHEMY` puts `TIC60` in each column of row F (60 hex = 96 ticks a row, one bar at the default groove), and on the M8 such a `TIC` on row F set the speed of a loop on rows 0-2. Without any `TIC`, the same loop moved on within a second. Put a `TIC` in every FX column: each column runs at the speed of its own, the transpose and volume at FX1's, and a column without one doesn't follow the others (seen on the M8: with `TIC` in FX1 only, FX2 and FX3 ran about 8 times faster).

## 2. Patterns

To find these in a song, `m8_read` the song with `generative`: it lists the loops, chances, random commands, aux tables, conductor tracks, grooves and commands on the whole song.

`m8_table_recipe` writes several of them with a few settings: `vibrato` (2.2), `drift` (2.3), `transpose` (2.5), and the `gate` and `octave` of m8_docs tables. Its answer has the rows, to change with `m8_set_table`.

### 2.1 A voice that changes on its own

A phrase that strikes once, then loops on two steps for ever (`HOP` jumps to row 1 of the next phrase; with the track's chain one row long and an empty song row below, the next phrase is this one again):

```
0: C-7 64 00  PAN00 RNLFF TBX80   strike, random pan, start table 80
1: C-7        PSL01 RNL0F         strike again, a slide of random speed
2:            HOP01               back to row 1
```

### 2.2 A vibrato that wavers (table 80)

```
0: PVB00 RNL25 CHA80   half the time, a new gentle vibrato
1: HOP00 HOP00 HOP00   loop on row 0
F: TIC60 TIC60 TIC60   one row a bar
```

Started by every voice with `TBX80`, each voice wavers on its own, like an ensemble.

### 2.3 Drift that drifts (an instrument's table)

Modulators set to a drunk LFO wander; a table re-rolls their speed:

```
0: LF302 LF402   the LFO speeds of MOD3 and MOD4
1: RND01 RND07   re-roll them
2: HOP01 HOP01   loop on row 1
F: TIC18 TIC18
```

### 2.4 One phrase, many voices

Several tracks share one phrase; each track's chain transposes it (chain rows hold a phrase and a transpose), which spreads one line into a chord across octaves. Change the phrase once and every voice changes.

### 2.5 A conductor track

A track with no notes shapes the form over minutes:

`m8_conductor` writes one from a timeline of bars or times: the groove, `GRV`, and the phrases below.

- A groove of one long step (`m8_groove` with `["60"]`: 96 ticks, one bar a step at the default tempo) set with `GRV` on that track only: a 16-step phrase then lasts 16 bars, while the other tracks keep their groove.
- Phrases on it start and stop aux tables (`TBX`), set the main volume (`VMV`), and move on with `SNG` (song hop, phrases only) or end with `HOPFF` (stop the track).
- `TSP XX` in a table or phrase transposes the whole song by XX semitones (80-FF are negative: `TSPF4` is an octave down), and `TSP00` puts it back; the project's TRANSPOSE doesn't show it (seen on the M8). New notes take it. `TSPFA RNL06 CHAC0` moves the key often, by a random interval, and it works from a table on the conductor track, which plays no note. Why 20 s of `GEN_FLUTEALCHEMY`'s audio showed no move of the chord is not known.
- A fade: `VMVE0` then `REP` with negative steps on later rows lowers the main volume (`REP` repeats the last command, adding its value every step). It stops at 00, in silence, and doesn't wrap around to loud (seen on the M8: `VMV20` then `REPF0`); after the song stops, the mixer's MIX shows its old value. `RTO XX` sets where a `REP` stops.

### 2.6 An ending

`GEN_FLUTEALCHEMY` ends on a song row of its own: the voices play a note `OFF` then `HOPFF` (stop the track); the conductor's phrase there has `RMX00` (sends the tracks to its left back to step 0, as seen on the M8) and `HOPFF`.

## 3. Pitfalls

- Global commands (`TSP`, `VMV`, `TPO`, `DJC`) in a table or phrase act on the whole song, the player's tracks included.
- A table restarts with each note of its instrument; an aux table (`TBX`) runs until `TBX00` or another `TBX`.
- `RND` randomizes the command BEFORE it in its column (above it, not beside it: seen on the M8), `RNL` the one to its LEFT: put them right after what they change.
- Randomness that should repeat each loop: `SED XX` seeds it (see effects).
- Check what a random range covers: `RNL06` moves only the low digit by up to 6, `RNLF0` only the high one.
