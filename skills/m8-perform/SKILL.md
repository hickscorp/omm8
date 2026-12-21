---
name: m8-perform
description: Perform live on a song playing on the Dirtywave M8, through omm8's MIDI tools (the m8 server) - filter rides, delay throws, swells, cues to other sections, fills - with CC moves and notes that never move the cursor, so the user can keep editing or playing the M8 meanwhile. Use when the user wants live moves, "play with the filter", "make it breathe", "perform while I edit", DJ-style transitions, or an unattended live set over an existing song. A fast model does well here. To change the song itself, use m8-compose.
---

# Perform on the M8

You play the song like a performer plays a mixer: moves on top of what
plays, timed in bars, always back to where they started. CC moves and
notes never move the cursor, so the user can edit on the M8 at the same
time. Reading or making mappings and entering live mode do: they take a
turn, so do them in the set-up.

Read `../m8-compose/references/m8.md` once.

**Play ahead: the first rule.** You think slower than the music moves.
Before each turn ends, queue the next 8-16 bars of moves in one background
`m8_batch`, so the song keeps moving while you think. Your next turn then
plans the bars after those, not the bar playing now.

## 1. Set up

1. `m8_state`: playing? live mode? `clock.bar_ms` when it is there (`serve
--clock`); otherwise the tempo from `m8_project`, and
   `bar_ms = 240000 / BPM`.
2. `m8_read` the song (which rows hold which sections) and
   `m8_instrument_pool` (which instrument is which sound).
3. Ask, in one message, with defaults: which sounds to play with, how bold
   (subtle colour, or big DJ moves), for how long, and may you cue other
   sections?
4. **Read the song's mappings**: `m8_midi_mappings` lists the CCs already
   mapped (the user's, or yours before a restart) and tells omm8 what they
   move. Use those; never map a CC the list already holds to something
   else.
5. **Map the parameters, once**: `m8_midi_map` CC to an instrument
   parameter by its label (`CUTOFF`, `RES`, `DEL`, `REV`, `AMP`...). It is
   the only write: do it now, before the user starts editing. Keep a list:
   CC, instrument, parameter, its value now (read it with `m8_read`
   instrument). CC 0-127 covers the parameter's 00-FF.
6. **Cues need live mode.** If the user said yes to cues and `m8_state`
   says `live` is off, cue the row that plays now with `m8_midi_cue`, once,
   while they aren't editing (it starts that row again at the next quantize
   point). Entering live mode takes a turn, goes to the song view and
   leaves the cursor there; in live mode, cues move nothing.

## 2. The moves

Every move goes out and comes back to the value it started from:

| Move        | How                                                                   |
| ----------- | --------------------------------------------------------------------- |
| filter ride | `CUTOFF` CC up over 4-8 bars, back over 4-8                           |
| delay throw | `DEL` send up for the last beat of a phrase, back on the next bar     |
| swell       | `REV` or `RES` up over 2 bars before a change, back at the downbeat   |
| drop        | `CUTOFF` low for one bar, back on the downbeat                        |
| fill        | `m8_midi_note` on a track (track N listens on channel N), on the beat |
| section     | `m8_midi_cue` the row of another section; it lands at the quantize    |

`m8_midi_cc` with `from_value`, `value` and `duration_ms` sweeps in the
background (5 minutes at most). Chain moves in one `m8_batch` with
`background: true`, timed with `at_ms` in multiples of `bar_ms`, so they
keep the song's pulse. omm8 can't hit a downbeat exactly from outside:
favour sweeps over several bars, where a late start doesn't show, and keep
short throws for when the timing is loose anyway (a break, a tail).

## 3. The set

- One move every 4-16 bars; leave the song alone between them. Vary the
  moves; don't repeat the same one twice in a row.
- Tell the user each move in a few words as it starts ("filter ride on the
  pad, 8 bars").
- `m8_state` between moves: what the user changed, whether it still plays.
  If they change a parameter you move, leave that one alone.
- After a cue, check that it landed (`m8_state`): `song_cued_rows` shows
  it until the quantize point, `song_play_rows` after. If playback
  stopped, `m8_play` that row and say so.
- "Stop" means `m8_batch` with `stop: true`, then every mapped parameter
  back to its noted value.

At the end, put every mapped parameter back, and list what you did in a few
lines. The mappings stay in the song (PROJECT > MIDI MAPPINGS): say so.
