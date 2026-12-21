---
name: m8-conductor
description: Make a song on the Dirtywave M8 direct itself as it plays, through the omm8 MCP tools (the m8 server) - a conductor track that fades the song in and out, transposes it and starts aux tables on a timeline, and tables that vary notes, volume and octaves by chance. Use when the user wants a song that evolves or plays differently each time, generative music, an arrangement over minutes without anyone at the M8, a fade-out or an ending at a given time, or to know where a song's randomness is. To write the notes themselves, use m8-compose.
---

# Conduct the song on the M8

The M8 can vary a song on its own: random and chance commands in tables,
aux tables that run beside the notes, and a **conductor** track that plays
no note and only gives orders on a timeline (one bar a step). You set it
up once; the song then directs itself.

Read `../m8-compose/references/m8.md` and
`m8_docs('generative')` (the patterns, with their rows) once.

**Play ahead.** A timeline written once directs minutes of music while you
think: prefer one conductor over many small edits. Live moves around it go
in one background `m8_batch` covering the next 8-16 bars (see `m8-perform`).

## 1. Map what is there

1. `m8_read` the song with `generative: true`: its loops and hops, chance,
   random commands, aux tables and who starts them, tracks that play no
   note, grooves, commands on the whole song.
2. `m8_project`: the tempo (times are worked out from it).
3. Tell the user in a few lines what already varies, and ask what they
   want: how long the piece runs, what should change over it (a build, a
   fade, a key lift, an ending), how much chance (a little life, or a song
   that is never the same twice).

## 2. Tables that vary

- **On an instrument** (every note it plays): `m8_table_recipe` with
  `recipe` and `instrument`. `vibrato` (a wavering pitch), `drift` (a
  command re-rolled again and again), `gate` (volume cut by chance),
  `octave` (a jump by chance). Without a recipe it lists them, with their
  settings.
- **An aux table** (started by `TBX`, beside the notes): `m8_table_recipe`
  or `m8_set_table` with `table: "auto"`, which picks a free table of
  80-FF and answers its number.

Each answer says what the table does (speed, loops, chances). Read it, and
tell the user in one line.

## 3. The conductor

`m8_conductor` writes the timeline as a chain on an empty song cell of a
track that plays no note:

- `track` and `song_row`: a track with nothing on that row, on the row the
  song starts from.
- `groove`: an unused groove number (never 00, every track's).
- `events`, at a `bar` (from 1) or a `time` (`"1:30"`): `tbx` (start an aux
  table, `"00"` stops it), `volume`, `fade` (`from`, `to`, over `bars` or
  `over`), `transpose` (semitones, the whole song), `fx` (any command,
  such as `SNG04`), `stop` (end the conductor).
- `bars`: where the timeline starts again. With `replace: true` it rewrites
  the conductor it wrote before.

To end the piece: a `fade` to `00`, then `stop`. `stop` ends only the
conductor's own track: the others play on, silent, until the song is
stopped. Say so when the user asks for an ending.

`volume`, `fade` and `transpose` change the whole song, the user's parts
too: say so before writing them.

It answers the timeline bar by bar with its times: read it back to the user
as a short plan ("0:00 in, 1:30 pad table starts, 3:00 up a tone, 4:00
fades out over 8 bars").

## 4. Check by ear

`m8_play` from the conductor's row, then `m8_listen` at the moments that
matter (a fade, a transpose, a table start): the levels and bands should
move as planned. `m8_state` shows whether the conductor track plays
(`unplayed` lists it until it does). Some of these patterns are new on the
M8: if one doesn't do what its answer said, tell the user what you heard
and what you expected.

To undo: the receipts' `before` values; `m8_conductor` with `replace` for
another timeline; `m8_set_song` to empty the conductor's cell.
