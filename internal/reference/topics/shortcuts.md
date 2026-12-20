# M8 key shortcuts

Source: Operation Manual [p. 7, 10-47, 56-57, 68] (printed page numbers; p. 68 is the quick-reference card) + changelog (6.6+ items marked). Buttons: 4 directions (UP/DOWN/LEFT/RIGHT), [SHIFT], [PLAY], [OPTION], [EDIT] (8 buttons). Notation [p. 2]: `A+B` = hold A and press B; `A, then B` = press and release A, then press B; `A+B, then C` = while holding A press and release B then press C.

## 1. Global (all views) [p. 7, 68]

| Action                                                         | Keys                                                                             |
| -------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Move cursor                                                    | [DIRECTION]                                                                      |
| Navigate between views                                         | [SHIFT]+[DIRECTION]                                                              |
| Edit value, fine (small step)                                  | [EDIT]+[LEFT or RIGHT]                                                           |
| Edit value, coarse (large step)                                | [EDIT]+[UP or DOWN]                                                              |
| Start editing / insert on empty cell / YES                     | [EDIT] (empty cell: inserts last edited or deleted value)                        |
| NO / exit sub-view                                             | [OPTION]                                                                         |
| Clear / cut value (set to default on parameters; cut in grids) | [EDIT]+[OPTION]                                                                  |
| Insert note-off                                                | [OPTION]+[EDIT] on an empty note cell `---` [p. 14]                              |
| Play / stop all tracks from song cursor, any view              | [SHIFT]+[PLAY] [p. 7]                                                            |
| Play / stop from the current view                              | [PLAY] (see per view)                                                            |
| Mute current track                                             | [OPTION]+[SHIFT] (release [OPTION] first to latch the mute)                      |
| Solo current track                                             | [OPTION]+[PLAY] (release [OPTION] first to latch the solo)                       |
| Clear all mutes and solos                                      | [OPTION]+[SHIFT]+[PLAY]                                                          |
| Touchscreen: edit slider value / map axis                      | [EDIT]+touch / [OPTION]+touch (Instrument, Mixer, Effects, EQ views) [p. 17, 31] |
| MIDI CC map                                                    | [OPTION]+incoming CC (Mixer, EQ, Effects, Project tempo/transpose) [p. 31, 39]   |

"[SHIFT] by itself has no function" [p. 7]. Mute/solo work in every main view; their state is shown by `M`/`S` in the right info area (3.0.0 changelog).

## 2. Selection mode (grid views: song, chain, phrase, table, groove) [p. 7]

| Action                                                  | Keys                                                                                                                                          |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Enter selection mode                                    | [SHIFT]+[OPTION] (tap [OPTION] to cycle through selection modes [p. 68])                                                                      |
| Extend selection                                        | [DIRECTION]                                                                                                                                   |
| Copy selection and exit                                 | [OPTION]                                                                                                                                      |
| Cut selection into copy buffer                          | [EDIT]+[OPTION]                                                                                                                               |
| Paste                                                   | [SHIFT]+[EDIT] (also acts as UNDO right after a fill/paste/instrument paste [p. 14, 17])                                                      |
| Move / shift selected block up/down                     | [EDIT]+[UP or DOWN] (song: move the chains; phrase/table: shift contents, "nudge" [p. 11, 15, 25])                                            |
| Interpolate a range (single column selected)            | [SHIFT]+[EDIT] (phrase [p. 15]; groove; table card [p. 68]; table text says [EDIT] [p. 25])                                                   |
| Render selection to new instrument (song view, stopped) | [EDIT]+[EDIT] while in selection mode [p. 11, 48]                                                                                             |
| Song row select (6.6.0 changelog)                       | press [LEFT] twice on track 1 to select the whole row; [PLAY] cues the row; [EDIT]+[UP/DOWN] moves the row and its bookmarks (6.6+ changelog) |

Seen on a Model:02 with firmware 6.6.5, in the song view: [OPTION] copies and leaves, with the cursor on the row below the selection; [EDIT]+[OPTION] empties the cells and nothing moves up; [SHIFT]+[EDIT] pastes by **inserting**: the chains from the cursor down move down by the pasted height, in the pasted tracks only, and the cursor ends below the pasted rows. A second paste inserts again: it is not an undo there. The copy buffer survives across sessions and holds what was last copied, possibly by the player. A paste near the end pushes the last rows past FF, where they are lost. omm8's `m8_song_rows` inserts copies or empty rows with these keys and checks the result. [OPTION]+[UP/DOWN] scrolls the page by 16 rows and the cursor keeps its place on screen.

## 3. Song view [p. 10-11]

| Action                                               | Keys                                                                                |
| ---------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Cursor                                               | [DIRECTION]; [OPTION]+[UP/DOWN] jump 16 rows                                        |
| Play / stop all tracks                               | [PLAY]                                                                              |
| Live mode on/off                                     | [SHIFT]+[LEFT] [p. 10]                                                              |
| Cue the selected row (while playing)                 | [LEFT]+[PLAY]                                                                       |
| Stop a cued or playing track (live mode)             | [SHIFT]+[PLAY]                                                                      |
| Solo all tracks to the left / right of the cursor    | [OPTION]+[LEFT] / [OPTION]+[RIGHT]                                                  |
| Insert chain in empty cell                           | [EDIT] (uses last edited/deleted chain number)                                      |
| Change chain number                                  | [EDIT]+[DIRECTION]                                                                  |
| Create new unused empty chain                        | [EDIT]+[EDIT] (double tap)                                                          |
| Delete / cut chain                                   | [EDIT]+[OPTION]                                                                     |
| Clone chain (new chain number, same phrases)         | [SHIFT]+[OPTION, then EDIT]                                                         |
| Deep clone (new chain AND new copies of its phrases) | [SHIFT]+[OPTION, then double-tap EDIT]                                              |
| Clone also the instruments used (6.6.1 changelog)    | a third [EDIT] tap in the same gesture: "SELECT+EDIT a third time" (6.6+ changelog) |
| Bookmark a chain                                     | [OPTION]+[OPTION]+[OPTION] (create/remove)                                          |
| Show current track time (stopped)                    | hold [OPTION]                                                                       |
| Reorder tracks                                       | [UP]+[UP] on song ROW 00, then [EDIT]+[LEFT/RIGHT] moves the track; [DOWN] exits    |
| Selection                                            | see section 2                                                                       |

## 4. Chain view [p. 12-13]

| Action                                         | Keys                                                |
| ---------------------------------------------- | --------------------------------------------------- |
| Next / previous chain in the song (same track) | [OPTION]+[UP/DOWN]                                  |
| Next / previous track                          | [OPTION]+[LEFT/RIGHT]                               |
| Play / stop this chain                         | [PLAY]                                              |
| Continue song at cursor                        | [SHIFT]+[PLAY]                                      |
| Insert phrase                                  | [EDIT] on `--` (inserts last edited/deleted phrase) |
| Change phrase number                           | [EDIT]+[DIRECTION]                                  |
| New unused empty phrase                        | [EDIT]+[EDIT]                                       |
| Delete phrase row                              | [EDIT]+[OPTION]                                     |
| Clone phrase to a new number                   | [SHIFT]+[OPTION, then EDIT]                         |
| Edit TSP column                                | same editing keys (columns `PH` and `TSP`)          |

## 5. Phrase view [p. 14-15]

| Action                                                                                  | Keys                                                                        |
| --------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| Next/previous phrase in the chain                                                       | [OPTION]+[UP/DOWN] (when not in selection mode)                             |
| Next/previous track                                                                     | [OPTION]+[LEFT/RIGHT]                                                       |
| Play / stop phrase                                                                      | [PLAY]                                                                      |
| Continue song at chain position                                                         | [SHIFT]+[PLAY]                                                              |
| Insert on empty cell                                                                    | [EDIT] (last edited/deleted value)                                          |
| Edit value                                                                              | [EDIT]+[LEFT/RIGHT] small, [EDIT]+[UP/DOWN] large (note: semitone / octave) |
| FX command picker                                                                       | [EDIT]+[UP/DOWN] on an FX command column                                    |
| New unused instrument (I column) or new table/groove (value of `TBL`,`TBX`,`GRV`,`GGR`) | [EDIT]+[EDIT]                                                               |
| Clone instrument / table / groove into a new number                                     | [SHIFT]+[OPTION, then EDIT]                                                 |
| Instrument pool (jump)                                                                  | [EDIT]+[DOWN] on instrument `00` [p. 22]                                    |
| Clear cell / insert note-off on empty note                                              | [EDIT]+[OPTION] / [OPTION]+[EDIT] on `---`                                  |
| Selection mode                                                                          | [SHIFT]+[OPTION]; cut/copy/paste as section 2                               |
| Randomize notes up/down (note column selected)                                          | [OPTION]+[UP/DOWN] in selection mode                                        |
| Cycle note-fill spacing modes                                                           | [OPTION]+[LEFT] in selection mode (note column)                             |
| Random note + instrument trigger fill                                                   | [OPTION]+[RIGHT] in selection mode (note column)                            |
| Random velocity fill                                                                    | select the `V` column (6.x changelog) then the same fill keys               |
| Undo a fill                                                                             | exit selection mode and paste: [SHIFT]+[EDIT] [p. 15]                       |
| Nudge rows within a selection                                                           | [EDIT]+[UP/DOWN] in selection mode (multi-row, multi-column) [p. 15]        |

## 6. Instrument and Modulation views [p. 17, 19]

| Action                                                               | Keys                                                                                   |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| Previous / next instrument                                           | [OPTION]+[LEFT/RIGHT]; +/-16: [OPTION]+[UP/DOWN]                                       |
| Go to Phrase / Table and set default FX to the highlighted parameter | [SHIFT]+[LEFT] / [SHIFT]+[RIGHT]                                                       |
| Modulation view                                                      | [SHIFT]+[UP] from Instrument [p. 18]                                                   |
| Preview instrument                                                   | [EDIT]+[PLAY]                                                                          |
| Play phrase                                                          | [PLAY]; [SHIFT]+[PLAY] continue song at chain position                                 |
| Edit                                                                 | [EDIT]+arrows; default: [EDIT]+[OPTION]                                                |
| Copy / paste instrument (modulation: the slot)                       | [SHIFT]+[OPTION] / [SHIFT]+[EDIT] (paste can be undone by pasting again per card/text) |
| FM Synth operator copy/paste                                         | cursor in OP region: [SHIFT]+[OPTION] / [SHIFT]+[EDIT] [p. 58]                         |
| Hypersynth chord copy/paste                                          | same on a chord value [p. 60]                                                          |
| EQ editor                                                            | [EDIT] or [SHIFT]+[RIGHT] on the `EQ` row [p. 16]                                      |
| Touchscreen                                                          | [EDIT]+touch edits; [OPTION]+touch maps [p. 17]                                        |

## 7. Instrument Pool [p. 22-23]

[DIRECTION] cursor; [OPTION]+[LEFT/RIGHT] first/last page; [OPTION]+[UP/DOWN] +/-8 instruments; [SHIFT]+[LEFT] to Phrase with that instrument as the default note-insert instrument; [SHIFT]+[RIGHT] to Instrument view; [PLAY] preview (stopped) or stop; [EDIT]+[UP/DOWN] on the name column reorders, on mixer columns edits; [EDIT]+[OPTION] default / clears the instrument on the name column; [SHIFT]+[OPTION] / [SHIFT]+[EDIT] copy/paste value or instrument; [EDIT] on an empty slot loads an instrument or sample.

## 8. Table view [p. 25]

[OPTION]+[LEFT/RIGHT] previous/next table; [OPTION]+[UP/DOWN] +/-16 tables; [PLAY] play phrase; [SHIFT]+[PLAY] continue song; [EDIT] on empty cell inserts; [EDIT]+[UP/DOWN] large step or FX picker or shift selected block; [EDIT]+[LEFT/RIGHT] small; [EDIT]+[OPTION] delete; selection mode [SHIFT]+[OPTION]; paste [SHIFT]+[EDIT]; clone a `TBL/TBX/GRV/GGR` value to a new number [SHIFT]+[OPTION, then EDIT]; interpolate in selection mode with a single column: [SHIFT]+[EDIT] [p. 68] (the text on p. 25 says [EDIT]).

## 9. Groove, Scale, Mixer, others

| View                                                                                      | Keys                                                                                                                                                                                                                                                                                                                     |
| ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Groove [p. 27]                                                                            | [OPTION]+[LEFT/RIGHT] previous/next groove, [OPTION]+[UP/DOWN] +/-16. [EDIT]+[UP/DOWN] edits the selected value and the value above or beneath it (the manual's swing example: editing row 0 alters rows 0 and 1 together [p. 26]); [EDIT]+[LEFT/RIGHT] small; selection mode + [SHIFT]+[EDIT] interpolates, else pastes |
| Scale [p. 29]                                                                             | [OPTION]+[LEFT/RIGHT] previous/next scale, [OPTION]+[UP/DOWN] first/last scale; [EDIT]+arrows edit; [EDIT]+[OPTION] default                                                                                                                                                                                              |
| Mixer [p. 31]                                                                             | [PLAY] and [SHIFT]+[PLAY] play/stop all; [EDIT]+arrows; [EDIT]+[OPTION] default; [SHIFT]+[OPTION] create song snapshot; [SHIFT]+[EDIT] recall; [EDIT] or [SHIFT]+[RIGHT] on EQ/MIX/LIM/DJF/OTT enters sub-view                                                                                                           |
| EQ Editor [p. 33]                                                                         | [OPTION] exit; [EDIT]+[EDIT] mutes/unmutes the EQ; [SHIFT]+[OPTION] / [SHIFT]+[EDIT] copy/paste EQ bank                                                                                                                                                                                                                  |
| Scope / Effect Settings / Project / Theme / Render / Time Stats / MIDI Mapping / Settings | [EDIT]+arrows to edit, [EDIT]+[OPTION] reset/delete, [OPTION] exit sub-views; Project: [SHIFT]+[OPTION] snapshot, [SHIFT]+[EDIT] recall [p. 39]                                                                                                                                                                          |
| Project tempo                                                                             | press [EDIT] rhythmically on TEMPO for tap tempo [p. 38]                                                                                                                                                                                                                                                                 |
| File browser [p. 9]                                                                       | [EDIT] enter/load; `/..` = up; [LEFT]/[RIGHT] top/bottom of list; [OPTION]+[UP/DOWN] skip 8; [PLAY] preview song/sample/instrument; [SHIFT]+[OPTION] sort by name; [OPTION] exit; [OPTION]+[EDIT] delete file                                                                                                            |
| Sample editor [p. 56-57]                                                                  | [EDIT]+[UP/DOWN] large, [EDIT]+[LEFT/RIGHT] small (zoomed), [OPTION]+[UP/DOWN] 4 beat steps, [OPTION]+[LEFT/RIGHT] single beat steps (tempo based), [OPTION] exit, [PLAY]+[EDIT] lazy chop                                                                                                                               |
| Effect Command Help [p. 48]                                                               | hold [EDIT] and press [UP/DOWN] on an FX cell; direction keys choose; release [EDIT] inserts                                                                                                                                                                                                                             |
| Shift-Left from Song                                                                      | live mode toggle (not a view change)                                                                                                                                                                                                                                                                                     |

## 10. Quick-reference card (page 68) as printed

Navigation: move cursor = directions; screen navigation = SHIFT + direction. Editing: fine = EDIT + LEFT/RIGHT; coarse = EDIT + UP/DOWN; cut (or set to default) = EDIT+OPTION; YES = EDIT; NO/exit sub-views = OPTION. Play: all tracks outside song view = SHIFT+PLAY; mute = OPTION+SHIFT (latch by releasing OPTION first); solo = OPTION+PLAY (latch by releasing OPTION first); clear mutes/solos = OPTION+SHIFT+PLAY. Song view: cue row while playing = LEFT+PLAY; create chain = double-tap EDIT; clone chain = SHIFT+OPTION then EDIT; clone chain and phrases = SHIFT+OPTION then double-tap EDIT; solo tracks left/right = OPTION+LEFT/RIGHT; jump 16 rows = OPTION+UP/DOWN; move selection = (in selection mode) EDIT+UP/DOWN; render selection = (selection mode) double-tap EDIT. Chain view: create phrase = double-tap EDIT; clone phrase = SHIFT+OPTION then EDIT; jump to track = OPTION+LEFT/RIGHT; jump to chain = OPTION+UP/DOWN. Phrase view: create instrument = double-tap EDIT on the instrument column; clone instrument = SHIFT+OPTION then EDIT; jump track = OPTION+LEFT/RIGHT; jump phrase = OPTION+UP/DOWN; interpolate (single column selected) = SHIFT+EDIT; nudge (inside selection) = EDIT+UP/DOWN; note fill (selection, note column) = OPTION+LEFT fill modes, OPTION+RIGHT random fill, OPTION+UP/DOWN random pitch. Selection: enter = SHIFT+OPTION (tap OPTION to cycle modes); copy and exit = OPTION; paste = SHIFT+EDIT. Instrument view: preview = EDIT+PLAY; copy/paste = SHIFT+OPTION / SHIFT+EDIT; jump instrument = OPTION+LEFT/RIGHT; touchscreen EDIT+touch edits, OPTION+touch maps. Table view: interpolate = SHIFT+EDIT in selection mode; jump table = OPTION+LEFT/RIGHT. Mixer: snapshot create = SHIFT+OPTION, recall = SHIFT+EDIT. File browser: sort = SHIFT+OPTION, delete = OPTION+EDIT.

## 11. Ambiguities for implementers

- Manual's Phrase shortcut lists [OPTION]+[UP/DOWN] twice (navigate phrases vs randomize note up/down): in selection mode with the note column selected it randomizes, otherwise navigates [p. 15].
- Interpolation key: card and phrase text say [SHIFT]+[EDIT]; the Table text says [EDIT] in selection mode (p. 25). Try [SHIFT]+[EDIT].
- "Paste can undo": immediately after a fill or paste, pasting again restores [p. 14, 15, 17].
- "Cut value (cut or set to default)": the same key combo clears grid cells and resets parameters.
- [PLAY] semantics differ by view (section 5 of overview.md); [SHIFT]+[PLAY] plays from the song cursor even when in another view, but stops a track in live mode.
