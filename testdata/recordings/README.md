# Recordings

Real sessions with an M8, one folder per hardware model. Each `.bin` is an omm8 recording (format `OMM8REC1`, see `internal/recording`): every byte between omm8 and the M8 over USB serial, with when it passed and in which direction. That is the M8's display stream, and the buttons and handshake omm8 sent. There is no audio.

They let omm8 be tested without a device, and they are how a new model gets described: record it with `--record` on any `omm8` command, then write its profile ([md/architecture.md](../../md/architecture.md#profiles)).

## model02 (M8 Model:02, large font)

| Recording                 | Firmware | What happens                                                  |
| ------------------------- | -------- | ------------------------------------------------------------- |
| `build-song-to-table.bin` | 6.2.0    | From the song view down to the table view, building a song.   |
| `first.bin`               | 6.2.0    | The first connection: handshake and the song view.            |
| `views2.bin`              | 6.2.0    | Moving between views.                                         |
| `dialog.bin`              | 6.6.5    | The project view and a confirmation prompt.                   |
| `physical-press.bin`      | 6.6.5    | Buttons pressed on the device itself, which omm8 doesn't see. |
| `editor1.bin`             | 6.6.5    | The editor writing phrases.                                   |
| `editor2.bin`             | 6.6.5    | The editor writing phrases.                                   |

## Golden files

`X.golden.json` is what omm8 reads from `X.bin`, at each frame where it reads the screen: the text, cursor, accent and parsed View, and the final render. The `raster` and `view` tests check that the code still reads the same (`internal/golden`). After a deliberate change to how the screen is read, check what the tests report, then rewrite them:

```sh
make golden
```

A new recording gets its golden file the same way.
