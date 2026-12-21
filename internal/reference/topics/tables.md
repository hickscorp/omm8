# M8 tables

Source: Operation Manual [p. 24-25, 69-72] (printed page numbers) plus changelog. UNVERIFIED = not stated in the manual: check on the device screen. The cookbook programs in section 7 are suggestions built from the documented semantics, not manual examples.

## 1. What a table is

"Tables are little sequencers that play alongside instruments": arpeggios, volume slides, multi-stage envelopes and effects [p. 24].

- 16 rows. Columns: `N` (note transpose), `V` (volume), `FX1`, `FX2`, `FX3` [p. 24].
- Every instrument has its OWN dedicated table; in addition 128 tables are freely assignable with the `TBL` FX command [p. 24]. Spec: 256 tables [p. 91]. The manual doesn't state how the numbers relate; the device shows it (below). The Table view always shows the table whose number is in its title; step through with [OPTION]+[LEFT/RIGHT] (and +/-16 with [UP/DOWN]) [p. 25].
- Unlike a phrase (global tempo and groove), a table runs at its own speed: the instrument's `TABLE TIC` setting or the `TIC` FX [p. 16, 24].
- By default, when the play position reaches the bottom row it loops back to the top and continues "for as long as the instrument is played" [p. 24].
- Auxiliary table: `TBX XX` plays table XX on the track IN PARALLEL with the instrument's table; `TBX00` stops it; a `TIC` on the same row sets its speed [p. 72]. Use it to layer e.g. a vibrato or gate table over an arpeggio table.
- Tables 00-7F are the instruments' own tables (table 05 is instrument 05's). Tables 80-FF belong to no instrument: `TBX` plays them, and having no `TABLE TIC` they run at the speed of a `TIC` in the table, such as `TIC60` on row F (seen on the M8, firmware 6.6.5). omm8 reads and writes them by number: `m8_read` with what=table, `m8_set_table` with `table`; `table: "auto"` picks an empty one that no `TBX` or `TBL` omm8 has seen plays.

## 2. Columns

| Column  | Meaning                                                                                                                                                                                                                                                                                                   |
| ------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `N`     | transpose in semitones, applied to the instrument for the duration of that step, relative to the phrase note [p. 24]. Hex. Negative encoding not stated (UNVERIFIED; likely 80-FF = negative like relative FX)                                                                                            |
| `V`     | volume, MULTIPLIED with the phrase `V` [p. 24]. Range not stated (assume 00-7F like the phrase; UNVERIFIED)                                                                                                                                                                                               |
| `FX1-3` | same commands as in the phrase screen but "some commands have a different behavior" [p. 24] (section 5). Each FX column can run at its own speed via `TIC` in that column [p. 24, 72]; `N` and `V` follow FX1, and a column without a `TIC` does not follow another's (seen on fw 6.6.5): put one in each |

Edit conventions (same as phrase [p. 25]): [EDIT] on an empty cell inserts the last edited/deleted value; [EDIT]+[LEFT/RIGHT] small steps, [EDIT]+[UP/DOWN] large steps (on an FX column: opens the Effect Help view); [EDIT]+[OPTION] deletes; [SHIFT]+[OPTION] selection mode, [OPTION] copy, [SHIFT]+[EDIT] paste; with one column selected, [SHIFT]+[EDIT] interpolates the range (e.g. a smooth volume ramp). Cut/copy/paste works between Phrase and Table (6.2.0 changelog).

## 3. Speed and tick modes [p. 24]

Ticks: with the default groove (24 PPQN) a phrase step = 6 ticks; one tick = 1/24 of a beat [p. 26]. At 120 BPM a tick is about 20.8 ms. Table speed is in ticks per row, not tied to the groove steps (UNVERIFIED how it behaves if a groove PPQN is changed).

| TIC value | Meaning                                                                                                                                |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `00`      | the table advances one row each time the instrument is TRIGGERED (per-note stepping)                                                   |
| `01`-`FB` | number of ticks per row (`01` default = fastest regular mode; `06` = one 16th per row at default groove; `0C` = an 8th; `18` = a beat) |
| `FC`      | octave map: the playing octave selects the row                                                                                         |
| `FD`      | velocity map: velocity selects the row                                                                                                 |
| `FE`      | note map: the note selects the row (use `HOP00` on row `0C` to limit to 12 notes per octave)                                           |
| `FF`      | the table advances at 200 Hz (5 ms per row), independent of tempo                                                                      |

- Set: Instrument view `TABLE TIC`, or `TIC XX` FX in phrase (for the current instrument) or in the table (independent rate per FX column; a `TIC` on the LAST row of the table applies to all rows) [p. 24, 72].
- Tempo-independent micro tables (pitch zaps, buzz) use `FF`; musical arpeggios use `01`-`0C`.
- TIC values `FC`-`FE` are lookup tables: the row is picked by octave/velocity/note when the note triggers, not by time. They do not retrigger when only volume is changed (6.6.0 changelog) (6.6+ changelog).

## 4. Flow control inside a table

- `HOP XY` in a table: jump to row Y, X times; each FX column has its own play position, and `HOP` only affects its own column [p. 70, 72]. A row whose `HOP` hops, or whose `THO` moves the column, takes no time: the column goes on at once, so the row is no row of the loop, and a transpose or volume on it never sounds (seen on fw 6.6.5: `HOP00` in each column on row 2 at `TIC18` played rows 0 and 1 only). Once a counted `HOP` has hopped its X times, its row is an ordinary row: it lasts a row, and what is on it plays (seen on fw 6.6.5: at `TIC0C`, volume `00` with `HOP10` on row 1, between rows of volume `7F`, made a row of silence after two rows of sound; `HOP00` there made none); then the count starts again (UNVERIFIED). A hop whose target equals its own row pauses the table there (changelog 2.x: "Tables can now pause with HOP command fx when it matches the row it's on"). `HOP00` on row 0C is the manual's own example of truncating a table [p. 24] (so `X`=0 = repeat without count limit; UNVERIFIED).
- `THO XX` in a table: jump to row 0X on the columns on its row (N, V, FX) [p. 72]: those in step with it when it plays, all of them when they keep in step (seen on fw 6.6.5: with FX1 looping on row 0 by `HOP00`, a `THO05` in FX2 on row 3 moved FX2 and FX3 only, and a column put out of step by a `HOP` was not moved by another column's `THO`). Simplest way to shorten a table that must keep its columns in sync: put `THO00` on the row after the last one, never on a row with notes or volumes (the THO row takes no time).
- `HOPFF` stops the track in a phrase; in tables HOP counters reset when a hop happens (changelog).
- `CHA XX` in a table: probability for everything LEFT of it on that row (00 never to FF always) [p. 69]. In a table `CHA` does not apply to HOP (changelog 1.x).
- `NTH XX` in a table: skips everything LEFT of it depending on how often the table has looped (read the help text) [p. 71].
- `DEL XX` in a table: delays the table play head by XX ticks [p. 69]. `MTT` has no action in tables [p. 72]. `SNG` does not work in tables (changelog 4.x).
- `KIL` stops the instrument's table (changelog 2.x). `RET` in a table does not reset the table position (changelog 1.x).
- `INS XX` in a table plays another instrument; works in FX2/FX3 even at TICFF (6.6.4 changelog) (6.6+ changelog). Also `NXT`.
- `REP` + `RTO` automate a command value row after row: `REP XX` adds XX to the last command each step, continues until stopped by `REP00` or a new command; `RTO XX` sets the stopping value [p. 70-71].
- `RND/RNL/SED`: random values; `RNL` in the first FX column randomizes the note and velocity of the table row [p. 70]. 6.6.3 F: RTO could change an unrelated effect setting (fixed) (6.6+ changelog); 6.6.3: envelope decay commands could be skipped at TICFF (fixed) (6.6+ changelog).
- Global commands in a table (`TPO`, `DJC`, `VT1-8`, `XDT`...) are valid; manual: columns are "identical" to the phrase's [p. 24].

## 5. How tables interact with phrase notes and FX

- A note triggers the instrument; its table plays from the top (UNVERIFIED for every case, but this is how tables are described: "play alongside instruments" [p. 24]) at the speed `TABLE TIC`/`TIC`. Table `N` is added to the phrase note (and the chain/project/scale transposes apply on top when the instrument's `TRANSP.` is ON) [p. 16, 24]. Phrase `V` multiplies table `V` [p. 24].
- A phrase step with a NEW note but an empty `I` column does not retrigger the instrument [p. 14]; whether the table restarts then is UNVERIFIED. Changelog: table notes after OFF/KILL no longer retrigger the instrument (6.6.2 A) (6.6+ changelog).
- `TBL XX` (phrase): set the table of the current instrument; the table "plays at the speed the instrument is set to" (changelog 2.x). The value cell: [EDIT] twice = new unused table; [SHIFT]+[OPTION, then EDIT] = clone the table into a new number [p. 15].
- `TIC XX` (phrase): change speed without editing the instrument.
- `THO XX` (phrase): start the table at row X.
- `TBX XX` (phrase): second, parallel table; with `THO` on the same row it can start at a position (changelog 2.x); `TIC` on the same row retimes it [p. 72].
- Phrase `ARP` and table `N` arpeggios can coexist: table `FC/FD/FE` modes disable the ARP command's pitch (changelog).
- Table FX alter the instrument with the same relative/absolute rules as phrase FX [p. 69].

## 6. Set one up from scratch on the device

(Use the text of the screen to confirm every step.)

1. In Phrase view, put a note on a step with an instrument in `I` (the instrument whose own table you want) and play it ([PLAY]).
2. Go to the Instrument view: [SHIFT]+[RIGHT] from Phrase. Set `TABLE TIC` ([EDIT]+arrows): `01`-`0C` for musical speeds, `00` for per-hit stepping, `FF` for 200 Hz.
3. Open the Table view: [SHIFT]+[RIGHT] again (from Instrument/Modulation views [SHIFT]+[RIGHT] goes to Table [p. 17]). The title shows the table number (the instrument's own table).
4. Fill rows: move to the `N` column row 00, press [EDIT] (inserts last-used value), adjust with [EDIT]+[LEFT/RIGHT] (+/-1) or [EDIT]+[UP/DOWN] (large step). Repeat for the other rows. Clear a cell with [EDIT]+[OPTION].
5. FX columns: [EDIT]+[UP/DOWN] on an FX cell opens the Effect Help view; choose the command with direction keys; release [EDIT] to insert; then [EDIT]+[LEFT/RIGHT] edits the value [p. 48].
6. Parameter automation shortcut: in the Instrument view highlight the parameter (e.g. `CUTOFF`) and press [SHIFT]+[RIGHT] to land in the Table view with that parameter's command pre-selected as the default FX [p. 17].
7. Press [PLAY]/[EDIT]+[PLAY] to hear it; adjust.
8. To share one table among instruments or to apply it from a phrase: in a phrase FX cell choose `TBL`, press [EDIT] twice on its value for a NEW unused table, then go to Table view and navigate to that number ([OPTION]+[LEFT/RIGHT]) to fill it. Clone with [SHIFT]+[OPTION, then EDIT] on the `TBL` value.
9. Shorten with `THO`/`HOP` (section 4) or fill all 16 rows with a repeating pattern.

## 7. Cookbook

Rows are 00-0F hex. Blank = empty `--`. Assume default groove and tempo; `TIC` values in hex. These are suggestions, not manual examples. Where the manual does not state a behaviour it is marked UNVERIFIED.

### 7.1 Minor-chord arpeggio (N column)

Instrument `TABLE TIC` = `03` (a 32nd-note-ish flutter; use `06` for 16ths, `02` for fast shimmer). Pattern root, +3, +7, +12 repeating 4 times over all 16 rows (no hop needed):

| Row | N   |     | Row | N   |     | Row | N   |     | Row | N   |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 00  | 00  |     | 04  | 00  |     | 08  | 00  |     | 0C  | 00  |
| 01  | 03  |     | 05  | 03  |     | 09  | 03  |     | 0D  | 03  |
| 02  | 07  |     | 06  | 07  |     | 0A  | 07  |     | 0E  | 07  |
| 03  | 0C  |     | 07  | 0C  |     | 0B  | 0C  |     | 0F  | 0C  |

Major: replace `03` by `04`. Dominant 7th: 00 04 07 0A. Sus4: 00 05 07 0C. 3-note short loop with `THO`: rows 00=00, 01=04, 02=07, row 03 FX1 = `THO00` (back to the top; the THO row takes no time, so the loop is 3 rows). If the instrument has `TRANSP.` ON and a scale is active, the intervals are not scale-quantised by table N (only `ARP` is scale aware; UNVERIFIED for N). The `ARP37`-style phrase command is the cheaper alternative for a 3-note arp [p. 69].

### 7.2 Octave bounce

`TABLE TIC` `06` (one bounce per 16th) or `03`. N: rows 00,02,04,...,0E = `00`; rows 01,03,...,0F = `0C`. For a 2-octave sweep use 00 0C 18 0C. Good on a WavSynth bass at C-3/C-4 (its C-1 and C-2 are under 20 Hz).

### 7.3 Drum roll / retrigger

The simplest roll is `RET` on a single row in FX1 (works in a phrase or table; `RET` does not reset the table position, changelog 1.x):

- Table: row 00 FX1 = `RET 13`: retrigger every 3 ticks (Y=3) with volume DEcreasing each time (X=1, range 0-7 = decrease). Crescendo roll: `RET 83` (X=8-F = increase) [p. 70].
- Single stutter: `RET 30`: Y=0 so "single retrig", X=3 ticks wait [p. 70].
- Accelerating roll (UNVERIFIED that a new RET value replaces the old one): TIC `06`; row 00 FX1 `RET 06`; row 04 `RET 04`; row 08 `RET 03`; row 0C `RET 02`.
- Per-hit variation without RET: `TABLE TIC` = `00`, V column rows 00-0F = `7F 50 70 40` repeated 4 times: the loudness cycles every hit (accent pattern). Combine with N `00 00 00 0C` for a pitch accent.
- Alternatively put the roll in the phrase: `RET` on the step, `OFF`/note to stop (a note or OFF stops RET, 6.6.3).

### 7.4 Pitch envelope kick / tom zap

Phrase note low: C-3 or C-4 on a WavSynth (its C-1 and C-2 are under 20 Hz); on other engines, check the pitch with `m8_listen`. `TABLE TIC` `01`:

| Row | N   | FX1     |
| --- | --- | ------- |
| 00  | 18  |         |
| 01  | 10  |         |
| 02  | 0A  |         |
| 03  | 06  |         |
| 04  | 03  |         |
| 05  | 01  |         |
| 06  | 00  | `HOP06` |

(24 semitones above the note at the first tick, settling to 0; row 06 `HOP06` pauses on row 6 so the zap does not repeat, per the changelog "HOP matching its own row pauses"; UNVERIFIED value digit semantics. If you skip the hop, the table loops every 16 ticks, about 333 ms at 120 BPM: fine for short kicks). For a tempo-independent zap use `TIC FF` (5 ms per row, whole table 80 ms) with rows `18 14 10 0C 08 05 03 01 00`. Do not drive SAMPLES an octave or more up: SD streaming limit [p. 4].
Alternative: AHD envelope on PITCH in the modulation view (modulation.md recipe 3).

### 7.5 Volume gate / trance gate / volume slide

For a held pad or drone: `TABLE TIC` `06` (one gate step per 16th). V column, 16 rows:

| Row | V   | Row | V   | Row | V   | Row | V   |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 00  | 7F  | 04  | 7F  | 08  | 7F  | 0C  | 7F  |
| 01  | 00  | 05  | 00  | 09  | 00  | 0D  | 00  |
| 02  | 7F  | 06  | 7F  | 0A  | 7F  | 0E  | 7F  |
| 03  | 00  | 07  | 7F  | 0B  | 00  | 0F  | 7F  |

(rows 07 and 0F differ for a syncopated feel). Faster gate: `TIC 03`. Table V multiplies the phrase V, so keep the phrase V at 7F or lower for a quieter gate [p. 24]. The table restarts at the note: re-trigger the pad each bar to keep the gate aligned (otherwise it just free-runs from the last trigger; UNVERIFIED).
Volume slide (decay): V rows 00-08 = `7F 70 60 50 40 30 20 10 00`; to hold silence after the fall, hop on the last row (`HOP08` on row 08). Fast ramp by interpolation: set row 00 = 7F, row 0F = 00, select the V column rows 00-0F ([SHIFT]+[OPTION]), then interpolate: the card says hold [SHIFT]+[EDIT] in selection mode [p. 68]; the Table shortcut list says [EDIT] in selection mode with a single column [p. 25]. Try [SHIFT]+[EDIT] first.

### 7.6 Delayed vibrato

`TABLE TIC` `06`:

| Row   | FX1      |
| ----- | -------- |
| 00-01 | (empty)  |
| 02    | `PVB 46` |

`PVB XY`: X speed, Y depth [p. 71]: start with `PVB 46` and adjust. `PVX XY` = extreme version. The table loops every 16 rows but re-applies the same vibrato each loop, which is harmless. Vibrato is set per instrument note; stop with `PVB00` (UNVERIFIED) on another row or with a new note. Do NOT build vibrato from `FIN` rows: `FIN` is relative and accumulates [p. 69].

### 7.7 Filter sweep

(a) Global DJ filter sweep (documented commands [p. 73]): `TABLE TIC` `06`; FX1 rows 00-06 = `DJC 80`, `DJC 70`, `DJC 60`, `DJC 50`, `DJC 40`, `DJC 30`, `DJC 20` (`80` = off, lower = low-pass closes) [p. 30]. Place it on a dedicated "automation" instrument or use `TBX`.
(b) Instrument filter: in the Instrument view highlight `CUTOFF`, [SHIFT]+[RIGHT] to land in the Table view with that FX pre-selected [p. 17]. Row 00 FX1 = `<cutoff> 20` (start), row 01 FX1 = `REP 08` (+8 each step), row 0A FX1 = `RTO E0` (stop at E0) [p. 70-71]. If the cutoff command is relative the 20 is added to the instrument value (UNVERIFIED which).
(c) Easiest: an AHD/LFO modulator on CUTOFF (modulation.md); use a table only when the sweep must be sequenced.

### 7.8 Random variation (more in the generative topic)

- Probabilistic octave: `TABLE TIC` `00` (one row per trigger). Rows even (00,02,..0E): N `00`; rows odd (01,03,..0F): N `0C` and FX1 `CHA 80` (50% chance, applies to the cell to its left [p. 69]). Result: every second hit has a 50% chance of jumping an octave.
- Random pitch/velocity: `TABLE TIC` `00`, row 00 FX1 = `RNL 40`: in the first FX column RNL randomizes the note and velocity of the row [p. 70]; X and Y set the ranges (0 none, F full); which digit is note vs velocity is not stated (UNVERIFIED: try `RNL 40` then `RNL 04`).
- Repeating random: `SED XX` in the phrase fixes the seed so the same random sequence repeats each loop [p. 71].
- Conditional: `NTH` (see on-screen help) to fire an element only every n-th loop [p. 71].
- Random command value: put a command (e.g. `PIT 00`) in FX1 and `RNL 0F` beside it in FX2 (RNL re-rolls the command to its left), or `RND 0F` in FX1 on a row below it (RND re-rolls the nearest command above it in its own column) [p. 70]. See generative (2.3) for a table that loops on the RND row, re-rolling again and again.

### 7.9 Layering with TBX

Phrase step: FX1 `TBL 12` (arp table, TIC set there) and FX2 `TBX 34` (vibrato or gate table) so two tables play in parallel on the same track; `TBX00` stops the aux table [p. 72].

## 8. Pitfalls

- Because a table loops, unused rows act as "empty = no change" at the end of the loop; the pattern restarts every 16 rows (or at the hop). Account for this when designing a 3- or 5-note pattern.
- `KIL` stops the instrument's table (changelog 2.x); `OFF` triggers the ADSR release [p. 72].
- Changing `TIC` away from `00` once required restarting the track (old changelog 3.x), now fixed.
- Relative FX in tables accumulate: use `REP00`, new note trigger with `I`, or `RET` to reset [p. 69].
- Table notes after OFF/KILL no longer retrigger; a new note without `I` after OFF/KILL no longer replays the last instrument (6.6.2 A changelog) (6.6+ changelog): re-enter the `I` value to retrigger.
