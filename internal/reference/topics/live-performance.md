# Performing live on the M8

Source: Operation Manual [p. 4, 7, 9-15, 26, 30-31, 38-39, 69-75] (printed page numbers) + changelog. Statements that are suggestions rather than manual facts are marked "(suggestion)". UNVERIFIED = not stated by the manual.

## 1. The performance model

- 8 mono tracks, each with an independent play position through its own column of chains [p. 5, 10]. The song view is the arrangement; live mode turns it into a cue grid.
- Live mode: "allows playing, cueing, or stopping each track independently and from anywhere in the song structure". Toggle with [SHIFT]+[LEFT] in Song view [p. 10]. Loading a song no longer exits live mode (4.0.0 changelog).
- Cueing: with the cursor on a chain cell, [PLAY] cues that chain on that track. The sequencer waits for the currently playing chain to finish and then switches (default). The waiting rule is set in Project view `LIVE QUANTIZE` [p. 10, 38]. Its list of options is not in the manual (read it on screen). Each track's own chain length is respected before the queued chain starts (changelog 0.9.x).
- Stop a track: [SHIFT]+[PLAY] on a cued or playing track in live mode [p. 11].
- Cue a whole song row at once: [LEFT]+[PLAY] with the cursor on the row [p. 11]; 6.6.0: press [LEFT] twice on track 1 to select the whole row, then [PLAY] cues the row (6.6+ changelog).
- Row bookmarks: [OPTION]+[OPTION]+[OPTION] on a chain creates/removes a bookmark; in row-select mode [OPT]+[LEFT/RIGHT] or [EDIT]+[LEFT/RIGHT] cycles bookmark colours/options, [OPT]+[EDIT] clears (6.6+ changelog). Use them to label "intro / drop / break" rows.
- Silent tracks: use a chain made of empty phrases (`00` or `FE`) to keep a track aligned while silent [p. 10]. Chains that contain no notes are greyed in the song view.
- Spare rows: the song has 256 rows; unused rows below the arrangement can hold experiments ("isolating" a new arrangement without breaking the existing song) [p. 10]. Live mode lets you cue a chain from there.
- Song position queue: when a song is loaded while playing, the new song starts after the playing chain ends: Queued Song Loading, "useful for switching songs in a live setting" [p. 9]. Samples are pre-loaded on queued load (3.x changelog).

## 2. Muting and soloing (safe, non-destructive)

Works in every main view [p. 11, 13, 15, 17, 25, 27, 29, 31, 33, 35, 37, 39]:

- Mute current track: hold [OPTION], then [SHIFT]. Release [OPTION] first to latch the mute (it stays when you let go). Releasing [SHIFT] first = momentary mute.
- Solo current track: [OPTION]+[PLAY] (release [OPTION] first to latch).
- Solo all tracks to the left or right of the cursor (song view): [OPTION]+[LEFT or RIGHT] [p. 11].
- Clear all mutes and solos: [OPTION]+[SHIFT]+[PLAY].
- The mute/solo state shows as coloured `M`/`S` in the right info area (3.0.0 changelog). Muted tracks may leak the first notes after boot: fixed in 6.6.2 (6.6+ changelog).
  Use mutes to build/strip layers (suggestion): drums on, then bass, then lead, in 4- or 8-bar intervals.

## 3. Jamming with phrases and chains

- Phrase view: [PLAY] starts/stops the phrase (it is expected to loop, UNVERIFIED); edit notes while it plays [p. 15]. Chain view: [PLAY] starts/stops the chain at the cursor [p. 13]. [SHIFT]+[PLAY] in those views continues the song at the chain position [p. 13, 15].
- Navigate neighbours without leaving the view: [OPTION]+[UP/DOWN] phrases (in Phrase view) or chains (in Chain view), [OPTION]+[LEFT/RIGHT] tracks [p. 13-14].
- Shared phrases: the mark after the phrase number (`PHRASE 00*` in the manual, `PHRASE 00^` on firmware 6.6.5) means the phrase is used elsewhere; edits change every use [p. 14]. Before changing a phrase in a live arrangement, clone it ([SHIFT]+[OPTION, then EDIT] in Chain view) to get a private copy; to vary a whole chain, deep-clone it from the Song view ([SHIFT]+[OPTION, then double-tap EDIT]) [p. 11]. Edit the clone and cue it.
- New material workflow (suggestion): create a new empty chain on a spare row ([EDIT]+[EDIT] in Song view), open it, create a new empty phrase ([EDIT]+[EDIT]), write notes, then cue the chain on its track in live mode: it arrives at the next quantize point while the current chain finishes.
- Instruments: clone before modifying ([SHIFT]+[OPTION, then EDIT] on `I`, or [SHIFT]+[OPTION]/[SHIFT]+[EDIT] in Instrument view) so existing phrases keep their sound [p. 14, 17].
- Transposition and groove changes in Project view apply when [EDIT] is released: usable live [p. 38] (Project `TRANSPOSE`, `GROOVE`, `SCALE`; `TSP`, `GGR`, `SCG` FX are the sequenced equivalents [p. 70-72]).
- Tempo: Project `TEMPO` (tap with [EDIT]), or `TPO XX` FX [p. 38, 72].

## 4. Expressive moves that do not touch the arrangement

| Move                          | How                                                                                                                                                                                                                                                    |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Filter sweep on the whole mix | Mixer `DJF` (80 = off, lower = low-pass, higher = high-pass); or `DJC` FX; resonance `DJR`; type `DJT` [p. 30, 73]                                                                                                                                     |
| Impact / build                | Mixer `OTT` (00-80 adds multiband compression; above 80 fades the main mix) [p. 30]                                                                                                                                                                    |
| Track level                   | Mixer track volume or `VT1`-`VT8` FX [p. 73]                                                                                                                                                                                                           |
| Send levels                   | `VMX`, `VDE`, `VRE`, or Mixer `MX`/`DE`/`RE`; instrument `MFX`/`DEL`/`REV`                                                                                                                                                                             |
| Effect morphs                 | Effect Settings view or `XDF` (delay feedback), `XDT`, `XRD`, `XRS`, `XRZ` (reverb freeze), `XMM`... [p. 36-37, 73-74]                                                                                                                                 |
| Snapshot                      | [SHIFT]+[OPTION] in Mixer or Project saves the entire song state in memory; [SHIFT]+[EDIT] recalls it [p. 31, 39]. The player's, not an agent's: recall replaces the whole song, the player's edits since included, and a new snapshot replaces theirs |
| Parameter morph               | Edit instrument parameters in the Instrument view while the track plays: effect is immediate; reset with [EDIT]+[OPTION]                                                                                                                               |
| MIDI/touch mapping            | up to 128 mappings (CC or touchscreen) of any instrument or mixer parameter, stored in the song [p. 43]                                                                                                                                                |
| Output level                  | Mixer `OUTPUT VOL`; headphone-safe maximum `F0` recalled at power-up [p. 4]                                                                                                                                                                            |

## 5. Safe-change checklist for an AI performer (suggestions)

1. Never delete or overwrite a chain/phrase/instrument that is currently playing; clone, edit the copy, then cue/swap it in. Remember `[EDIT]+[OPTION]` deletes (cuts) and also sets the next "default insert" value.
2. Keep every active track's chain length a multiple of the others (all 16-step phrases, equal phrase counts) so cues land on shared downbeats [p. 10].
3. Use the song view cue (live mode) rather than editing the Song cells of a playing track; edits to the playing structure can change what plays next.
4. Prefer FX-column and mixer moves (section 4) for energy changes between sections; they are reversible and need no structural edits.
5. Prepare "empty" chains (e.g. `FE`) and a reset path: [OPTION]+[SHIFT]+[PLAY] clears mutes and solos; [SHIFT]+[PLAY] stops a track; [PLAY] stops everything (the Play key always stops a running sequence, 4.0.0 changelog).
6. Never take or recall a song snapshot ([SHIFT]+[OPTION], [SHIFT]+[EDIT] in Mixer or Project): recall replaces the whole song, the player's edits since included, and a new snapshot replaces theirs. Undo an edit with its receipts' `before` values.
7. Save the project (Project view `SAVE`) at section boundaries; the previous version is backed up automatically in `Backup/[song name]` (6.2.0 changelog).
8. Watch the CPU: "CPU TOO BUSY" means the SD card cannot stream samples fast enough; avoid octave-up sample playback and stereo/32-bit samples [p. 4].
9. To switch songs mid-performance, load while playing: the new song starts after the playing chain ends (Queued Song Loading) [p. 9].

## 6. Known interactions to remember

- Phrase `HOP` / `HOPFF` can change song flow in live mode (HOPFF stops the track) [p. 70]; `SNG` hops a track's song position (not in tables) [p. 71]; `RMX` repositions other tracks' playheads [p. 71].
- A track cued while other tracks are not playing, or a chain without phrases, could play the next song row (fixed in 4.x/5.x, changelog); give every cued chain at least one phrase.
- Song-position pointer: MIDI SPP sends 0 in live mode (changelog 5.0.0).
- Selection playback loops (changelog mentions "selection loop mode") are not described in the manual (UNVERIFIED; avoid relying on them).
