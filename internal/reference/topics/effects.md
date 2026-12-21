# M8 effect (FX) commands

Source: Operation Manual [p. 69-75] (cited as [p. N], printed page numbers), plus official changelog 6.5.2 C to 6.6.5 and earlier entries where noted. Items marked UNVERIFIED are not stated by the manual.

## 0. Basics

- Phrase and Table each have 3 FX columns. A cell = 3-letter command + 2 hex digits (`XX`, or two nibbles `X` `Y`) [p. 14, 24].
- The commands offered depend on the type of the instrument on that row (`I` column / current instrument) [p. 14]. Sequencer commands (section 1) and mixer commands (section 2) are global; instrument commands (section 3) are specific to the instrument type.
- Pick a command: put the cursor on an FX command cell, hold [EDIT] and press [UP] or [DOWN] to open the Effect Command Help view; use any direction key to choose, a description of the highlighted command is shown at the top; release [EDIT] to insert it [p. 48]. [EDIT]+[LEFT/RIGHT] also steps through the command list (changelog 4.x/5.x).
- Fast path for instrument parameters: in the Instrument or Modulation view put the cursor on a parameter and press [SHIFT]+[LEFT] (to Phrase) or [SHIFT]+[RIGHT] (to Table): the next FX you insert defaults to that parameter's command [p. 17, 19, 75]. Pressing [EDIT] on a parameter in those views also captures its FX command (3.0.0 changelog). In Mixer and Effect Settings views, tapping [EDIT] on a parameter captures its FX command the same way (6.6.1 changelog) (6.6+ changelog).
- Edit the value: [EDIT]+[LEFT/RIGHT] small steps, [EDIT]+[UP/DOWN] large steps. [EDIT]+[OPTION] clears the cell. Phrase and Table share the "last edited" FX value for inserting [p. 7] (3.0.0 changelog).
- Relative vs absolute [p. 69]: "Offset" commands add the value to the instrument's current value: 01-7F add, 80-FF subtract (FF = -1). Repeating a relative command accumulates. All relative changes reset to the instrument's stored values when a note is triggered with `RET` or when the `I` column holds an instrument number. "Set" commands are absolute.
- Phrase `I` empty + FX only: FX apply to the sounding note without re-triggering [p. 14].

## 1. Lookup table

Legend: P = phrase, T = table. `XX` = one byte; `X`,`Y` = nibbles. The P/T column lists where the manual or changelog says the command works; the FX columns of a table are "identical to the phrase screen, however some commands have a different behavior" [p. 24], so a command not marked T may still be accepted: if the Effect Help view does not offer it, it is not valid there.

### 1.1 Sequencer commands [p. 69-72]

| Cmd      | Name               | Value                                                                                                                       | Effect (short)                                                                                                           | P/T                                   |
| -------- | ------------------ | --------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ | ------------------------------------- |
| `ARP XY` | Arpeggio           | X,Y = semitone intervals                                                                                                    | fast 3-note arpeggio: base, +X, +Y (scale-aware)                                                                         | P,T                                   |
| `ARC XY` | Arpeggio config    | X = ARP mode, Y = speed in ticks                                                                                            | configures ARP (changelog: tick rate, direction, octaves)                                                                | P,T                                   |
| `CHA XY` | Chance             | P: X = chance for items LEFT, Y = chance for items RIGHT, 0 never to F always. T: `XX` 00-FF for everything left            | probabilistic trigger                                                                                                    | P,T                                   |
| `DEL XX` | Delay              | ticks                                                                                                                       | P: delay the whole row by XX ticks. T: delay the table playhead by XX ticks                                              | P,T                                   |
| `GRV XX` | Groove             | groove number                                                                                                               | set groove for current track, held until changed                                                                         | P (T per 4.x changelog)               |
| `GGR XX` | Global groove      | groove number                                                                                                               | set groove for all tracks                                                                                                | P,T                                   |
| `HOP XY` | Hop                | P: row Y. T: X = repeat count, Y = row                                                                                      | P: jump to row Y of the NEXT phrase; `HOPFF` stops this track. T: jump to row Y, X times                                 | P,T                                   |
| `INS XX` | Instrument         | instrument number                                                                                                           | set/change instrument as an FX                                                                                           | P,T                                   |
| `KIL XX` | Kill note          | ticks                                                                                                                       | stop the playing instrument after XX ticks                                                                               | P,T                                   |
| `OFF XX` | Note off           | ticks                                                                                                                       | like KIL but triggers the ADSR release stage if an ADSR mod exists                                                       | P,T                                   |
| `RND XY` | Random             | X = left digit range, Y = right digit range, 0 none to F full                                                               | randomizes the previously active FX command                                                                              | P,T                                   |
| `RNL XY` | Random left        | as RND                                                                                                                      | randomizes the FX command to the left; in the first FX column: note and instrument (phrase) or note and velocity (table) | P,T                                   |
| `RET XY` | Retrig             | Y>0: Y = ticks between retrigs, X = volume change (0-7 decrease, 8-F increase) per retrig. Y=0: single retrig after X ticks | retrigger current row (rolls, stutter)                                                                                   | P,T                                   |
| `REP XX` | Repeat             | step amount per row                                                                                                         | repeat the last FX command incrementing by XX each step, keeps running until a new command or `REP00`                    | P,T                                   |
| `RTO XX` | Repeat to          | min/max value                                                                                                               | stop point for `REP`                                                                                                     | P,T                                   |
| `RMX XY` | Remix              | X = which tracks (to the left), Y = phrase position                                                                         | set play-head of tracks to the left of this track                                                                        | P                                     |
| `NTH XY` | Nth trigger        | see on-screen help                                                                                                          | conditional on loop count; skips everything left (X) or right (Y) of the command (table: everything left, `XX`)          | P,T                                   |
| `PSL XX` | Pitch slide        | ticks                                                                                                                       | portamento on the playing instrument                                                                                     | P,T                                   |
| `PBN XX` | Pitch bend         | 00-7F up, 80-FF down                                                                                                        | continuous pitch slide by amount                                                                                         | P,T                                   |
| `PVB XY` | Vibrato            | X speed, Y depth                                                                                                            | vibrato                                                                                                                  | P,T                                   |
| `PVX XY` | Extreme vibrato    | X speed, Y depth                                                                                                            | PVB with higher, more extreme rate and depth                                                                             | P,T                                   |
| `SCA XY` | Track scale        | X = key, Y = scale number                                                                                                   | scale and key signature for this track                                                                                   | P                                     |
| `SCG XY` | Global scale       | X = key, Y = scale number                                                                                                   | scale and key for the song                                                                                               | P                                     |
| `SNG XX` | Song hop           | relative song rows                                                                                                          | set this track's song position relative to the current one; ignored if not playable                                      | P only (not in tables, 4.x changelog) |
| `SED XX` | Random seed        | seed                                                                                                                        | set the random seed for this track, resets random values to a known state                                                | P,T                                   |
| `TBL XX` | Table              | table number                                                                                                                | set the table for the current instrument                                                                                 | P                                     |
| `THO XX` | Table hop          | row 0X                                                                                                                      | hop to table row X; inside a table it hops the columns on its row                                                        | P,T                                   |
| `TIC XX` | Table tick         | see table                                                                                                                   | set table tick rate for the current instrument; in a table each FX column can get its own rate                           | P,T                                   |
| `TBX XX` | Aux table          | table number, 00 = stop                                                                                                     | play table XX in parallel with the instrument's table; a `TIC` on the same row sets its tick rate                        | P                                     |
| `TPO XX` | Tempo              | BPM (hex)                                                                                                                   | set song tempo                                                                                                           | P,T                                   |
| `TSP XX` | Global transpose   | semitones                                                                                                                   | absolute: TSP00 resets it; the project TRANSPOSE doesn't show it (fw 6.6.5)                                              | P,T                                   |
| `NXT XX` | Next-track trigger | instrument number                                                                                                           | play instrument XX with the current note and velocity on the track to the right; not on track 8                          | P,T                                   |
| `MTT XX` | Micro-time         | signed sub-ticks (1/8 tick)                                                                                                 | shift the row's timing; negative does not work on phrase row 0; no action in tables                                      | P                                     |

### 1.2 Mixer and effects commands [p. 73-74]

| Cmd                                                  | Value                                            | Sets                                                                                                                                          |
| ---------------------------------------------------- | ------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `EQM XX` / `EQI XX`                                  | EQ slot                                          | main-mix EQ bank / current instrument's EQ bank                                                                                               |
| `VMV XX`                                             | volume                                           | main song volume (as in Mixer)                                                                                                                |
| `XMT XX`                                             |                                                  | ModFX type and phase position                                                                                                                 |
| `XMM XX` / `XMF XX` / `XMW XX` / `XMR XX`            |                                                  | ModFX mod depth / mod frequency / stereo width / reverb send                                                                                  |
| `XDT XY`                                             | X = left time, Y = right time (large increments) | Delay time                                                                                                                                    |
| `XDF XX` / `XDW XX` / `XDR XX`                       |                                                  | Delay feedback / stereo width / reverb send                                                                                                   |
| `XRS XX` / `XRD XX` / `XRM XX` / `XRF XX` / `XRW XX` |                                                  | Reverb size / decay / mod depth / mod frequency / width                                                                                       |
| `XRZ XX`                                             | >00 = freeze on, 00 = off                        | Reverb freeze                                                                                                                                 |
| `VMX XX` / `VDE XX` / `VRE XX`                       |                                                  | ModFX / Delay / Reverb return volume (Mixer view)                                                                                             |
| `VT1`..`VT8 XX`                                      |                                                  | Track 1-8 volume (Mixer view)                                                                                                                 |
| `DJC XX` / `DJR XX` / `DJT XX`                       |                                                  | DJ filter cutoff / resonance / type (DJC: 80 = off, <80 low-pass side, >80 high-pass, [p. 30])                                                |
| `IVO IMX IDE IRV XX`                                 |                                                  | analog input: volume, ModFX, Delay, Reverb send (manual prints "IRE" in the description text, "IRV" in the heading: check the on-device help) |
| `IV2 IM2 ID2 IR2 XX`                                 |                                                  | same for the right channel in dual-mono input mode                                                                                            |
| `USB XX`                                             |                                                  | USB input volume                                                                                                                              |

### 1.3 Instrument commands [p. 75]

Almost every instrument parameter has its own FX command. The list is instrument-type specific and is shown in the Effect Command Help view with the instrument in use [p. 75]. Common ones:

| Cmd                                        | Meaning                                              |
| ------------------------------------------ | ---------------------------------------------------- |
| `VOL XX`                                   | offset the instrument volume                         |
| `PIT XX`                                   | offset the note pitch in semitones                   |
| `FIN XX`                                   | offset the note pitch, -1 to +1 semitone (fine tune) |
| `EA[1-2] XX`                               | envelope amount offset                               |
| `AT[1-2] XX` / `HO[1-2] XX` / `DE[1-2] XX` | envelope attack / hold / decay time offset           |
| `ET[1-2] XX`                               | envelope retrigger (any value >00 retriggers)        |
| `LA[1-2] XX` / `LF[1-2] XX`                | LFO amount / frequency offset                        |
| `LT[1-2] XX`                               | LFO retrigger; XX = phase offset (start position)    |

The manual lists `[1-2]`; the instrument has 4 modulation slots, and changelog entries mention `LT[1-4]` and `DE[1-4]` (trig envelope decay): the suffix is the modulator slot number. Which prefix belongs to which modulator TYPE (AHD/ADSR/DRUM/TRIG/LFO) is not tabulated in the manual: read it in the help view or by using the SHIFT+LEFT trick from the Modulation view.

Other instrument commands named only in the changelog (semantics: confirm in the help view):

- `SLI` Sampler: cue a slice marker from the file; `STA` sample start offset; `PLY` sampler play (continues playback after the end) (2.x, 3.x changelog).
- `SNC` Wavsynth oscillator phase (6.0.0 changelog). `OSC` Wavsynth oscillator (2.x changelog).
- `ERR` randomizes pitch and other parameters by an amount; Wavsynth, Macrosynth, Sampler, FM Synth (6.0.0 changelog).
- `CHD` chord and `ADD` add-note (MIDI Out and External Instrument; `CHD` also affects Hypersynth chords) [p. 28] (changelog); chord/add notes use scale intervals (changelog 3.x). MIDI CC commands exist for MIDI Out/External CC slots [p. 62, 64]. MIDI OUT also has `PIT` and `VOL` (VOL is sent as CC7) (changelog 3.1.0).
- Macrosynth has a command for striking/triggering specific shapes such as PLUCKED and KICK (changelog 3.x: "Shapes 1C to 23").
- FM Synth has an exact phase-set command (changelog 3.x).

## 2. Command details and idioms

### Notes, timing, triggers

- `DEL XX` (phrase): the entire row (note + its FX) is delayed by XX ticks; independent of other note events; works with `CHA` and `RND` (changelog). With default groove 6 ticks = one step, so `DEL03` = half a step (off-beat 32nd/eighth shuffle), `DEL00` still plays the row.
- `KIL XX` vs `OFF XX`: both stop the note after XX ticks. `OFF` additionally triggers the ADSR release stage; a plain note-off in the note column does so as well [p. 20, 72]. KIL also stops the instrument's table (changelog 2.x).
- `RET XY` rolls: `RET 03` style (Y=3 ticks, X=0), crescendo roll uses X in 8-F, decrescendo X in 1-7 (exact step size per X not documented). With Y = 0, `RET X0` is a single re-trigger X ticks later [p. 70]. A note or OFF stops an active RET (6.6.3 changelog).
- `MTT XX`: sub-tick (1/8 tick) nudges; use for humanisation or laid-back feel [p. 72].
- `NXT XX`: the way to build chords across tracks: put `NXT` with instrument XX on track N and the same note plays with instrument XX on track N+1 [p. 72]. Does not work on track 8. Stem render and table interactions: changelog 6.0.x.
- `INS XX`: change the instrument from an FX column (also usable in tables to fire another instrument) [p. 70].

### Phrase shaping and flow

- `HOP` in a phrase on step k with value `0Y` (X unspecified): ends the phrase when it reaches step k and jumps to row Y of the NEXT phrase in the song. The HOP step itself takes no time: the phrase plays steps 0 to k-1 (seen on fw 6.6.5: `HOP00` on step 3 played steps 0, 1 and 2, never 3). A table row whose `HOP` hops, or whose `THO` moves the column, takes no time either; once a counted table `HOP` has hopped its X times, its row lasts a row and what is on it plays (seen on fw 6.6.5). Use `HOP00` on step 12 (hex `0C`) for a 12-step (3/4) phrase; use `HOPFF` to stop the track [p. 70].
- `SNG XX`: relative song-row jump for this track [p. 71]. Seen on fw 6.6.5: `SNG 04` on a phrase's last step hops 4 rows forward, and a hop to an empty row is ignored. Backwards jumps: encoding not stated (UNVERIFIED, likely 80-FF).
- `RMX XY`: remix other tracks' phrase positions (X = track selector, Y = target step); see help text [p. 71]. Seen on fw 6.6.5: `RMX00` sends the tracks to its left back to step 0.
- `NTH XY`: play something only every n-th loop; read the on-screen help while editing [p. 71].
- `CHA XY`: example `CHA1F` = note almost never (~10%), all other FX always [p. 69]. Put `CHA` in column 2 or 3 to gate what is to its left or right.
- `RND` randomizes the PREVIOUS command; `RNL` the command to its LEFT; digits: 0 = none, F = full range [p. 70]. Combine with `SED XX` to make the randomness repeat identically each loop.

### Pitch

- `PSL XX` slide in ticks (portamento, in ticks). `PBN XX` continuous bend rate. `PVB/PVX XY` vibrato speed X depth Y [p. 71].
- `ARP XY` + `ARC XY`: arpeggio uses scale intervals. `ARC`: X = mode, Y = speed in ticks; the list of modes is not in the manual (changelog: sets tick rate, direction, number of octaves) [p. 69]. Example: `ARP37` on C-4 = C-4, D#4, G-4 (minor triad) Semitone arithmetic for the active chromatic scale: `ARP37` minor triad, `ARP47` major triad, `ARP57` sus4, with a non-chromatic scale the intervals are quantised to the scale [p. 28].
- `PIT XX`, `FIN XX`: relative offsets (`PIT0C` up an octave; `PITF4` = -12). `TSP XX` transposes the whole song.

### Repeat / automation

- `REP XX`: repeats the previous command in the same column every step, adding XX each time (relative step; e.g. `REP02`). It persists across rows without being retyped and into the next phrase (shown as `^^` next to the FX lane label) [p. 70]. Stop with `REP00` or a new command. `RTO XX` sets the value at which REP stops (min or max) [p. 71].
- `EA/AT/DE/LF...` + `REP`: smooth automation of modulator params.
- `TIC`, `TBL`, `TBX`, `THO`: see tables.md.
- Global automation: `TPO` tempo, `VMV` main volume, `DJC/DJR/DJT` filter, `XDT/XDF/XRD/XRZ...` effect morph, `VT1-8` track faders: all usable as FX in phrase or table (global commands in a table are even rendered into stems, changelog 3.x).

## 3. Instrument-specific FX

The command set follows the instrument type: Wavsynth, Macrosynth, Sampler, FM Synth, Hypersynth, MIDI Out, External. Open the help view on a row whose `I` column holds that instrument (help text needs an instrument on the row: changelog "Help messages on command effects did not work if there was no instrument on current row"). The manual itself does not tabulate per-instrument commands.

## 4. Cautions for the implementer

- A command that is relative keeps accumulating if put on every row; use `REP00`, a note with `I`, or `RET` to reset.
- Do not assume a command's two digits are one number: `ARP`, `CHA`, `HOP`(table), `RET`, `RND`, `RNL`, `NTH`, `RMX`, `SCA`, `SCG`, `XDT`, `PVB`, `PVX`, `ARC` take two nibbles.
- `SNG` does not work in tables; `MTT` has no action in tables [p. 72, changelog].
- `TBX` runs a second table alongside; `TIC` on the same row retimes the aux table [p. 72]. Seen on fw 6.6.5: it runs on a track that plays no note too, and a `TIC` anywhere in the aux table, even on a row its loop never reaches, sets its speed.
