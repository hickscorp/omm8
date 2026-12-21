# M8 overview: data model, values, views, playback

Source: official Dirtywave M8 Operation Manual v2026-04-21 (firmware 6.5.2), cited as [p. N] using the PRINTED page numbers of the manual (the Table of Contents numbering). Items from the official changelog for 6.5.2 C to 6.6.5 are marked "(6.6+ changelog)". Items marked UNVERIFIED are not stated by the manual: verify on the device screen before relying on them.

Device in use: M8 Model:02, firmware 6.6.5.

## 1. Data model

```
SONG (256 rows x 8 tracks)  ->  CHAIN (up to 16 rows: PH + TSP)  ->  PHRASE (16 steps: N V I FX1 FX2 FX3)
INSTRUMENT (128 slots; each has settings, 4 modulators, 1 own table, optional EQ slot)
TABLE (16 rows: N V FX1 FX2 FX3), GROOVE (16 rows of ticks), SCALE (16 slots), MIXER / EQ / 3 send effects
```

| Object                 | Size / limit                                                                                                             | Notes                                                                                                                                                 |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| Tracks                 | 8, functionally identical, each MONOPHONIC (one note at a time) [p. 5]                                                   | Each track has its own independent play position [p. 5]                                                                                               |
| Song                   | up to 256 rows of chains [p. 10]                                                                                         | Cell = chain number or `--` (empty). A track plays down its column; at the first empty cell it loops back to the top of its list [p. 10]              |
| Chain                  | 1 to 16 rows, up to 256 steps [p. 12]                                                                                    | Columns `PH` (phrase number) and `TSP` (note transpose in semitones, optional). First empty `PH` = end of chain, song moves to the next chain [p. 12] |
| Phrase                 | 16 steps [p. 14]                                                                                                         | Columns `N` note, `V` volume, `I` instrument, 3 x FX (command + value). Default step = a 16th note [p. 14]                                            |
| Chains / phrases count | "255 Patterns/Phrases & chains" [p. 91]                                                                                  | Numbers are hex (00 to FE). `00` or `FE` is conventionally used as an empty "silent" chain/phrase [p. 10]                                             |
| Instruments            | 128 per song (00 to 7F) [p. 16]                                                                                          | Each: settings + 4 modulation slots + a table. Type `NONE` = unused slot [p. 16]                                                                      |
| Tables                 | 256 total in the spec [p. 91]: each instrument has its own, plus 128 freely assignable with the `TBL` FX command [p. 24] | Tables 00-7F are the instruments' (table 05 is instrument 05's); 80-FF belong to no instrument and play beside a track with `TBX` (seen on the M8)    |
| Grooves                | Groove 00 is the default for all 8 tracks [p. 26]; 16-row grooves                                                        | Per-track via `GRV`, all tracks via `GGR` [p. 70]                                                                                                     |
| Scales                 | up to 16 per project (00 to 0F); 00 is the default scale [p. 28]                                                         | Per-track via `SCA`, global via `SCG` [p. 71]                                                                                                         |
| EQ banks               | 128 instrument EQ banks + main mix EQ + ModFX/Delay/Reverb EQs [p. 32]                                                   | Assign with the `EQ` instrument setting or `EQI` / `EQM` FX [p. 73]                                                                                   |
| MIDI mappings          | up to 128 per song [p. 43]                                                                                               |                                                                                                                                                       |
| Send effects           | 3: ModFX (chorus/phaser/flanger; 6.6+ also COMB (6.6+ changelog)), Delay, Reverb [p. 36]                                 | Fed by instrument `MFX`, `DEL`, `REV` levels [p. 36]                                                                                                  |

Shared phrase marker: the manual shows `PHRASE 00*`, firmware 6.6.5 shows `PHRASE 00^` (seen on the M8). It means the phrase is used elsewhere in the chain or song, so editing it changes every use [p. 14]. To edit one use independently, clone it first (see shortcuts.md).

Empty-cell semantics:

- `--` in song/chain/instrument/FX cells = empty. `---` in the phrase note column = no note.
- Pressing EDIT on an empty cell inserts a value equal to the last edited or deleted value of that kind [p. 7]. This means a cut/deleted value becomes the next default insert.
- A note-off is inserted by pressing [OPTION]+[EDIT] on an already-empty note cell `---` [p. 14].
- Leaving the phrase `I` column empty lets notes change without re-triggering the instrument [p. 14] (the new note is applied to the sounding instrument; table/envelopes are not restarted).
- Relative FX values are reset to instrument values when a note is triggered with `RET` or with an instrument number in `I` [p. 69].

## 2. Hexadecimal and value conventions [p. 8]

- Digits 0-9 A-F. 00-FF = 0-255. `40` = 64, `7F` = 127, `80` = 128, `FF` = 255. Help text at the bottom of the screen shows the decimal equivalent while editing [p. 8].
- Counts of 16: first digit = phrase/row group (e.g. `24` = "second phrase, row four" in the manual's example) [p. 8].
- Two-digit FX values often hold two independent nibbles `XY` (e.g. `ARP37` = intervals +3 and +7) [p. 8].
- Phrase volume `V`: 00 (silence) to 7F (max) [p. 14]. The manual says "default of 64" without saying hex or decimal (UNVERIFIED; 64 hex = 100 decimal would be plausible).
- Relative vs absolute FX [p. 69]: relative values 01-7F ADD to the current parameter value, 80-FF SUBTRACT (FF = -1, FE = -2 ... 80 = -128). Relative edits accumulate if repeated, and reset on the next note trigger via `RET` or an instrument number in `I`. Absolute commands set the parameter exactly. Command descriptions saying "Offset" are relative; "Set" are absolute (manual wording, [p. 69-75]).
- Signed values elsewhere (chain `TSP`, table `N`, the project's TRANSPOSE) use the same 80-FF = negative convention: FF is -1, F4 an octave down (seen on the M8 with the `TSP` command; omm8 writes the others the same way).
- Filter/other params: mostly 00-FF with `80` as centre where bipolar (e.g. DJ filter 80 = off [p. 30], sampler DETUNE 80 = centre [p. 55], macrosynth SAW COMB COLOR 80 = no feedback [p. 77]).
- Tempo: BPM; `TPO XX` takes a hex value, help text translates to decimal [p. 72]. Tap tempo: press [EDIT] rhythmically on TEMPO [p. 38].

## 3. Notes

- Phrase note column `N` spans 11 octaves = the full 128-note MIDI range [p. 14]. Format as shown in the manual: `C-4`, `D#4`, `G-4` (note letter, `-` or `#`, octave digit) [p. 69].
- Edit: [EDIT]+[LEFT/RIGHT] = +/-1 semitone, [EDIT]+[UP/DOWN] = +/-1 octave [p. 14].
- Mapping to MIDI numbers: manual says 128 MIDI notes over 11 octaves, so octave 0 = MIDI 0 to 11, ..., octave 10 = MIDI 120-127, with the manual elsewhere citing "C-1" as the lowest sampler slice octave [p. 54] and "notes above C-4" as the sample pitch-limit reference [p. 67]. Whether the lowest note is displayed `C-0` or `C-1` is not settled by the manual (changelog implies C-0 exists: "would trigger note C-0 instead of the last played note", firmware 0.9.x entry). Read the on-screen note after entering it.
- Notes are quantised to scales where applicable: project transpose, chain transpose, note entry, `ARP`, `PIT`, FMSynth `PIT` modifier, MIDI OUT `CHD`/`ADD` [p. 28]. Transposition only applies to instruments with `TRANSP.` ON [p. 16].
- Chain `TSP`, project `TRANSPOSE`, `TSP XX` FX and scales all transpose instruments with TRANSP. enabled. Disable `TRANSP.` on drums/percussive instruments so they do not move [p. 16].

## 4. Views and the view map

Navigate with [SHIFT]+[DIRECTION]; a mini-map is in the bottom right of the screen [p. 6]. The layout diagram on p. 6 is an image that the text extraction lost. Adjacencies below are those stated in the text; the mini-map on the real screen is authoritative.

```
Row of main views:   SONG -> CHAIN -> PHRASE -> INSTRUMENT -> TABLE      (SHIFT+RIGHT moves right)
Above SONG:          PROJECT   [p. 9: "Project ... above the Song view"]
Above PHRASE:        GROOVE    [p. 26]
Above INSTRUMENT:    INSTRUMENT MODULATION, above that INSTRUMENT POOL [p. 18, 22]
Below SONG:          MIXER (SHIFT+DOWN) [p. 4]; below MIXER: EFFECT SETTINGS [p. 36]
Above GROOVE:        SCALE (S above G in the mini-map: SHIFT+UP from the groove view; seen on the M8)
```

Not stated in the text but confirmed by shortcut descriptions:

- Instrument view: [SHIFT]+[LEFT] goes to PHRASE, [SHIFT]+[RIGHT] goes to TABLE, and sets the default FX command of the next FX insertion to the highlighted instrument parameter [p. 17]. Same from the Modulation view [p. 19].
- Instrument Pool: [SHIFT]+[RIGHT] = Instrument view; [SHIFT]+[LEFT] = Phrase view with the default note-insert instrument set to the highlighted instrument [p. 22-23]. Also opened from Project (INST. POOL) and by [EDIT]+[DOWN] on instrument `00` in a phrase `I` cell [p. 22].
- Mixer: [SHIFT]+[RIGHT] or [EDIT] on EQ opens the EQ Editor; on MIX/LIM/DJF/OTT opens Limiter & Mix Scope view [p. 30, 34]. [OPTION] exits those sub-views back to Mixer [p. 33].
- Project view hosts: MIDI SETTINGS, MIDI MAPPINGS, TIME STATS, RENDER, BUNDLE, INST. POOL, SETTINGS (System Settings), USB_DRIVE, LOAD/SAVE/NEW [p. 38]. System Settings hosts Theme [p. 40, 42].
- Effect Command Help view: [EDIT]+[UP/DOWN] on any FX command cell in phrase or table [p. 48].
- Song view: [SHIFT]+[LEFT] toggles live mode (so song is the left edge of the main row) [p. 10].

| View                                                                    | Title shown (approx.) | Purpose                                                                       |
| ----------------------------------------------------------------------- | --------------------- | ----------------------------------------------------------------------------- |
| Song                                                                    | SONG                  | 8 columns x 256 rows of chain numbers; live mode [p. 10]                      |
| Chain                                                                   | CHAIN                 | up to 16 phrase rows with TSP [p. 12]                                         |
| Phrase                                                                  | PHRASE                | 16 steps N/V/I/FX x3 [p. 14]                                                  |
| Instrument                                                              |                       | TYPE, LOAD/SAVE, NAME, TRANSP., TABLE TIC, EQ, then engine parameters [p. 16] |
| Instrument Modulation                                                   |                       | 4 modulator slots [p. 18]                                                     |
| Instrument Pool                                                         |                       | list of all 128 instruments with mixer columns [p. 22]                        |
| Table                                                                   | TABLE                 | 16-row mini-sequencer [p. 24]                                                 |
| Groove                                                                  | GROOVE                | ticks per step [p. 26]                                                        |
| Scale                                                                   | SCALE                 | 12-note enable + detune per scale, key [p. 28]                                |
| Mixer                                                                   |                       | track/effect/input volumes, DJ filter, OTT, limiter, EQ [p. 30]               |
| EQ Editor, Limiter & Mix Scope, Effect Settings                         |                       | [p. 32-37]                                                                    |
| Project                                                                 |                       | tempo, transpose, groove, scale, live quantize, load/save, render [p. 38]     |
| System Settings, Theme, MIDI Mapping, MIDI Settings, Time Stats, Render |                       | [p. 40-47]                                                                    |

Which phrase/chain/table/instrument a view shows when you arrive from another view is not described in the manual. Seen on the M8 (firmware 6.6.5), and relied on by omm8: Chain shows the chain under the song cursor; Phrase the phrase under the chain cursor; Instrument the instrument in the `I` cell under the phrase cursor (when that cell is empty, UNVERIFIED); Table the current instrument's table; the scale editor the project's scale; the instrument pool the instrument the instrument view showed. [OPTION]+arrows then step through neighbours: in Chain, [OPTION]+[UP/DOWN] = previous/next chain in the song column, [OPTION]+[LEFT/RIGHT] = previous/next track [p. 13]; in Phrase, [OPTION]+[UP/DOWN] = previous/next phrase in the chain, [OPTION]+[LEFT/RIGHT] = previous/next track [p. 14]; Instrument/Table/Groove/Scale views: [OPTION]+[LEFT/RIGHT] = previous/next item, [OPTION]+[UP/DOWN] = +/-16 (Scale: first/last scale) [p. 17, 25, 27, 29].

## 5. Playback model [p. 7, 10-15]

- [PLAY] in Song view: plays/stops ALL tracks from the cursor row. In Chain view: plays the chain at the cursor. In Phrase view: plays the phrase. In Instrument/Table/Groove/Scale views: starts/stops playing the phrase. In Mixer/Project/Effect Settings/EQ/Scope: plays/stops all tracks [p. 11-46]. The Play button always stops if anything is running (4.0.0 changelog, "Improved").
- [SHIFT]+[PLAY]: plays all tracks from the current song cursor position regardless of view [p. 7]; in Chain/Phrase/Instrument/Table/Groove/Scale views "Continue song at chain position" [p. 13-27]. In Song view live mode it stops a cued/playing track [p. 11].
- Each track steps through its song column independently. If chains have different lengths the track positions drift apart. Keep chain lengths equal, or use a chain of empty phrases (`00` or `FE`) to keep a silent track aligned [p. 10].
- An empty chain cell `--` ends the track's list and loops that track to its top; per an old changelog entry (0.9.x) a chain containing no phrases is treated like `--` (UNVERIFIED for current firmware).
- Ticks and groove: default groove is 24 PPQN: 6 ticks per phrase step (96 ticks per 16 steps). Groove rows hold ticks per step; a row `00` skips the step; an empty row `--` loops the groove [p. 26]. See tables.md for the table tick rate.
- Editing while a phrase plays: the manual does not describe latency; edits to a playing phrase are expected to be heard when the playhead next reaches the edited step (UNVERIFIED).
- Project TRANSPOSE, GROOVE and SCALE changes take effect when the EDIT key is released [p. 38], designed for live use.
- LIVE QUANTIZE (Project) sets when a cued chain starts. Default: wait until the currently playing chain finishes [p. 10]. The list of options is not in the manual.
- Queued Song Loading: loading a song while one plays starts the new song after the playing song reaches the end of a chain [p. 9].
- Song snapshots: [SHIFT]+[OPTION] in Mixer or Project creates a snapshot of the entire song for later recall; [SHIFT]+[EDIT] recalls it [p. 31, 39]. They are the player's: recall replaces the whole song, their edits since included.

## 6. Mixer and effects (summary) [p. 30-37]

- Mixer: 8 track volumes; ModFX/Delay/Reverb returns (`MX`, `DE`, `RE`); analog `INPUT` and `USB` monitor + send; OUTPUT VOL ([SHIFT]+[DOWN] from Song, edit with [EDIT]+arrows; levels above `F0` are loud and `F0` is the maximum recalled at power-up) [p. 4]. Chain: tracks, inputs, effects -> OTT -> main EQ -> limiter -> DJ filter -> main song volume [p. 30].
- DJ filter `DJF`: `80` = off; below 80 low-pass (or band-stop), above 80 high-pass; type via scope view `TYPE` [p. 30, 34].
- OTT: 00 to 80 mixes in multiband compression in parallel; above 80 fades out the main mix [p. 30].
- Limiter `LIM` active above 00; `ATK`, `REL` (00 = AUTO) [p. 30, 34].
- Send effects: ModFX (INPUT EQ, MOD DEPTH, MOD FREQ, WIDTH, REVERB SEND), Delay (INPUT EQ, TIME L:R first digit beats, second fraction of a beat e.g. `40` = 4 beats, FEEDBACK, WIDTH, REVERB SEND), Reverb (INPUT EQ, SIZE, DECAY, SHIMMER, MOD DEPTH, MOD FREQ, WIDTH) [p. 36-37]. All sequencable via `X..` FX commands (effects.md).
- A track's mixer volume also scales its effect send levels [p. 30]. Per-instrument `DRY`, `MFX`, `DEL`, `REV` set the instrument's dry level and sends [p. 51].

## 7. Saving and files [p. 38-39]

- Project view: `NAME`, `LOAD`, `SAVE`, `NEW`, `BUNDLE`, `RENDER`, `CLEAR UNUSED` (frees chains, phrases, instruments, EQs and tables not used in the song) [p. 38]. Project files hold all song data, MIDI mappings and MIDI settings. Output/speaker volume and theme are stored internally, not in the project. Samples are NOT in the project file: moving/deleting samples breaks loading; `BUNDLE` creates a folder in `/Bundles` with project, samples and instruments [p. 39].
- When a song is overwritten the previous version is kept in `[path]/Backup/[song name]` (6.2.0 changelog).
- Instruments: `SAVE` / `LOAD` presets from the Instrument view (instrument files use the `.m8i` extension, see "/System/Metronome.m8i" [p. 40]). Scales and themes have their own save/load [p. 28, 42].
- Render exports 16-bit 44.1 kHz stereo wav (or 32-bit) to `/Renders` [p. 47].
- The SD card is read live for samples; a "CPU TOO BUSY" message means SD read overload [p. 4].
- Firmware update from the SD card via System Settings works on 6.6 and up (6.6+ changelog).

## 8. Limits to remember

8 mono tracks; one note per track. 128 instruments. 16 steps per phrase, 16 rows per chain, 16 rows per table. 3 FX columns in phrase and table. 4 modulators per instrument. 12 FM algorithms. 44 Macrosynth shapes. 9 Wavsynth base shapes + 61 wave tables [p. 50, 52, 58].
