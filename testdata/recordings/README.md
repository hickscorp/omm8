# Recordings

Real sessions with an M8, one folder per hardware model. Each `.bin` is an omm8 recording (format `OMM8REC1`, see `internal/recording`): every byte between omm8 and the M8 over USB serial, with when it passed and in which direction. That is the M8's display stream, and the buttons and handshake omm8 sent. There is no audio.

They let omm8 be tested without a device, and they are how a new model gets described: record it with `--record` on `omm8 press`, `serve` or `bridge`, then write its profile ([md/architecture.md](../../md/architecture.md#profiles)).

## model02 (M8 Model:02, large font)

| Recording                     | Firmware | What happens                                                                                                                                                                             |
| ----------------------------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `build-song-to-table.bin`     | 6.2.0    | From the song view down to the table view, building a song.                                                                                                                              |
| `first.bin`                   | 6.2.0    | The first connection: handshake and the song view.                                                                                                                                       |
| `views2.bin`                  | 6.2.0    | Moving between views.                                                                                                                                                                    |
| `dialog.bin`                  | 6.6.5    | The project view and a confirmation prompt.                                                                                                                                              |
| `physical-press.bin`          | 6.6.5    | Buttons pressed on the device itself, which omm8 doesn't see.                                                                                                                            |
| `editor1.bin`                 | 6.6.5    | The editor writing phrases.                                                                                                                                                              |
| `editor2.bin`                 | 6.6.5    | The editor writing phrases.                                                                                                                                                              |
| `table80-from-song.bin`       | 6.6.5    | `m8_read` of table 80 (`GEN_FLUTEALCHEMY`), from the song view.                                                                                                                          |
| `table80-from-instrument.bin` | 6.6.5    | The same from the instrument view (`m8_goto` first).                                                                                                                                     |
| `table80-while-playing.bin`   | 6.6.5    | The same while the song plays, then `m8_stop`.                                                                                                                                           |
| `table-steps-to-81.bin`       | 6.6.5    | By hand: the table view's number from 00 to 81, by 16 then by one.                                                                                                                       |
| `table-81-to-instrument.bin`  | 6.6.5    | By hand: shift+left from table 81 shows instrument 70, made current on the way.                                                                                                          |
| `table-steps-to-ff.bin`       | 6.6.5    | By hand: from table 70 up to FF, where it stops.                                                                                                                                         |
| `table-steps-to-00.bin`       | 6.6.5    | By hand: from table FF down to 00, where it stops.                                                                                                                                       |
| `effect-picker-1.bin`         | 6.6.5    | The effect picker (EDIT held on an FX column), on the sequencer effects: ARP.                                                                                                            |
| `effect-picker-2.bin`         | 6.6.5    | The effect picker on the mixer and effect commands: VT1.                                                                                                                                 |
| `effect-picker-3.bin`         | 6.6.5    | The same on IMX.                                                                                                                                                                         |
| `effect-picker-4.bin`         | 6.6.5    | IMX picked into a phrase, then its value stepped to 60.                                                                                                                                  |
| `effect-picker-5.bin`         | 6.6.5    | The picker opened on IMX 60 in a phrase, moved to XMT.                                                                                                                                   |
| `effect-picker-6.bin`         | 6.6.5    | The picker's cursor through both sections, from XMT down to OTI and up to ARP.                                                                                                           |
| `effects-and-scale.bin`       | 6.6.5    | The effect settings below the mixer, and scale 02 above the groove view: the cursor through both, nothing edited.                                                                        |
| `instrument-pool.bin`         | 6.6.5    | The instrument pool above the modulators: its columns and rows, nothing edited.                                                                                                          |
| `eq-editors.bin`              | 6.6.5    | The mix EQ from the mixer, then the MODFX, delay and reverb input EQs from the effect settings, opened with EDIT and read.                                                               |
| `midi-mappings.bin`           | 6.6.5    | A CC mapped to instrument 00's CUTOFF (`ASSIGNED MIDIMAP`), live mode, then the MIDI MAPPING list: its V stepped, a mapping deleted.                                                     |
| `scale-offset.bin`            | 6.6.5    | Scale 0E (IN-SEN) above the groove view: C's OFFSET stepped to -01 with edit+left (the sign left of the cursor), then back. Cut from a longer session: its first second, then the scale. |
| `project-over-mappings.bin`   | 6.6.5    | Back from the MIDI MAPPING list to the project view (`m8_midi_mappings`), ending where `LIVE QUANTIZ` reads `00CHA` above the list. Cut from a longer session.                           |
| `eq-gain-sign.bin`            | 6.6.5    | The mix EQ: LOW GAIN stepped below zero (its sign left of the cursor), down to -40.00 and back. Cut from a longer session: its first second, a screen clear, then the EQ.                |

## Golden files

`X.golden.json` is what omm8 reads from `X.bin`, at each frame where it reads the screen: the text, cursor, accent and parsed View, and the final render. The `raster` and `view` tests check that the code still reads the same (`internal/golden`). After a deliberate change to how the screen is read, check what the tests report, then rewrite them:

```sh
make golden
```

A new recording gets its golden file the same way.
