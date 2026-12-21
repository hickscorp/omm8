# Backlog

What the review before 0.4.0 found and left for later: larger changes that are safer after a release, and faults that only the M8 can confirm. The rest of what is left is in [architecture.md](architecture.md#left-to-do).

## Design

- **One mechanism for the parameter screens.** The mixer, effect settings, scale and EQs are all cells placed by the profile, yet `SetMixer` checks names its own way beside `checkNames`, `ReadMixer` settles with `Observe` where the others use `placedValues`, and `GotoEffects` has its own retry loop beside `hopTo`. Five steppers (`adjust`, `cycle`, `cycleTo`, `stepNumberTo`, `setTempo`) differ in how they detect the player and put values back, and the tools normalise names three ways. Start small: `SetMixer` calls `checkNames`, `GotoEffects` and `OpenScale` call `hopTo`, one label normaliser in `mcpserver`, one placed reader. Leave the steppers for last. The list views (`readList`, for the pool and the mappings) already share one reader.
- **Device facts still outside the profile.** Settle times are literals in `mcpserver` (`m8_screen`, `m8_state`, `m8_press`, `m8_keyjazz`, `m8_redraw`, connecting) and `cmd/omm8`; `golden` keeps its own `Quiet` beside `Waits.Observe`. The pool's columns and cell format sit in `editor` and `model`, the scale's keys in `editor`, the track display's pattern in `view`; songs of 256 rows and chains and phrases of 16 steps are literals, apart from `GridRows`, which is rows on screen. The virtual M8's newer screens (effects, EQ, scale, project, mixer, file browsers) place their rows by literals. Add named waits to `profile.Waits`, move the rest into the layout, and first compare each of the virtual M8's screens with a settled golden frame of the same kind.

- **The web UI draws the M8's characters with a desktop font.** The M8's own font draws `<` and `>` as small triangles (the play head, `T▸120`, `◂▸` after the tempo) and its letters are narrower, so the web UI looks close but not the same. Drawing the characters from the M8's bitmap font, as m8c does, would match it pixel for pixel; check the font's license first.

## Tests

- **Slow tests.** Twelve tests take 12 to 29 s each, nearly all of it real-time waiting (`editor` about 45 s, `mcpserver` 26 s). The test rigs could shorten the profile's waits against the virtual M8, keeping one test at the real timings.
- **The file browsers have no real recording.** `m8_load` and `m8_save` are tested against the virtual M8's guess of the browsers: sorted directories, the cursor starting on the first entry, the `SAVE TO` line scrolling with the list, loads landing on the song view at once. Record a load and a save walk on a scratch song (a long directory, the overwrite prompt, an edited song), add golden frames and align `vm8/files.go`. Clone and the character picker need a recording too. Both need the user's go-ahead, since they load and save songs.

## To check on the M8

Each is plausible from the code and was not reproduced. One look at the device settles it.

- **Save's directory walk after scrolling.** `saveHere` reads the directory from the `SAVE TO` line. After going up from a directory far down a long list, that line may be off screen, and an empty path compares equal to the root. On the virtual M8, saving to `/SONGS/D23` then `/SONGS/D00` failed. Fix: go to the top of the list before reading the directory, and take a missing line as unknown.
- **A double tap that offers a number used before.** `createTap` accepts only an empty, unmarked chain or phrase. If the M8's double tap offers an unused chain that kept its content, every create fails with "a missed double tap inserts the last number used", which is untrue and names no way out.
- **Writes against a view still drawing.** `SetChain`, `SetPhrase` and `SetTable` diff against the view navigation returned, with 15 ms of quiet; recordings show a view's text arriving up to 112 ms after its title while playing. With `exact=true` a row not yet drawn would be skipped. Fix: require all 16 rows read before diffing or judging a view empty.
- **The observer's "drawn while read" check.** `ObserveNow` compares two counts taken back to back, so it never sees a screen still drawing; a half-drawn instrument value can be recorded as the player's change. Fix: an age from `Hardware.Waits` instead of the count check.
- **Scale offsets and TUNE.** `OFFSET` is placed at column 7, two wide, right after a blank column; offsets run from -24.00 to +24.00 and no recording shows a negative one, so its sign may be dropped. `TUNE` reads `440.` with its dot. Record a note's offset stepped below 00 on an unused scale, then place both from that frame.
- **A generative song that stops by itself.** GEN_FLUTEALCHEMY stopped on its own in 6 of 10 plays during the review, after 1 to 34 s, with nothing sent by omm8. The copy on the M8 had been played and tested on, so first restore the original from `DEMOS/` on the SD card (with the user's go-ahead: it loads a song). Then, on a copy, remove one command at a time (the `RNL` beside `HOP01`, the `RND` after the table's `HOP`, `TBX81`) to find what ends playback, and warn of it in `generative.md` and the generative map.
- **Tables and the conductor.** Whether a `HOP` row is played as a row (explanations, `effects.md` and `m8_conductor` assume it is; the manual's example says it isn't), what timing the `gate` and `octave` recipes' columns follow with `TIC` in FX1 only, and whether a `THO` in one column moves the others. Play a `HOP` table at `TIC60`, a 20-bar conductor and the two recipes in a new song.

- **No tool deletes a MIDI mapping.** `m8_press edit+option` in MIDI MAPPING is refused (the guard allows deletes on the song, live, chain, phrase, table and groove views only), so an agent that mapped a CC can't take the mapping away. Mapping a CC again adds a second row, and one CC then moves both destinations. A declarative `m8_midi_map` with `delete`, checking the row it deletes, would close this.
- **`m8_effects` once failed with `cursor not found (EFFECT SETTINGS, cursor row 17 'EQ')`.** The retry worked and six more tries did not reproduce it: `moveTo` reads the screen without a retry while the view may still have no cursor. Seen once on the device pass of 2026-12-21.

## A known gap, worse than written

- **File browsers don't mark the model stale.** Any title in capitals parses as a view kind, so `LOAD PROJECT` and `SELECT SAVE DIRECTORY` never read as unknown, and a song cell stays fresh after them. omm8's own load marks the model stale, and a song loaded by hand passes the `LOSE CHANGES` prompt, but a browser without a prompt would leave old cells fresh. Fix: mark stale on a kind with no layout title while omm8 isn't acting.
