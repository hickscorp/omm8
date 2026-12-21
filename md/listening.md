# Listening to the M8

A design for letting the agent hear what the M8 plays. The agent can't listen,
but it can read a summary of the audio: levels, clipping, silences and the
spectrum over time, each tied to the song position. It would then know when a
track goes silent unexpectedly, when the mix clips, or when a sound is dull or
harsh, and could fix the cause in the song.

Built: `m8_listen`, and the rolling buffer of `omm8 serve --audio` (see [Status](#status)).

## Developer helpers

- [tools/dev/record_m8.sh](../tools/dev/record_m8.sh) records the M8's USB
  audio input from the host's PipeWire with `parecord` (44.1 kHz, 24-bit,
  stereo).
- [tools/dev/audiostats](../tools/dev/audiostats/main.go) measures a
  recording as `m8_listen` does, with `internal/audio`, decoded with ffmpeg.

They need `parecord` and ffmpeg. Agents use `m8_listen` instead.

## Fit with the design

Listening is one more observer. It presses nothing and never takes a turn on
the cursor, so it can run while the player plays. Its results go into the
snapshot, like what the screen observer reads
([sharing-the-m8.md](sharing-the-m8.md)).

## Capture

`bin/omm8` is static and pure Go (no cgo), and releases are Linux only.

| Option                                                           | What it is                                | Verdict                                                                                                                                                                                                                         |
| ---------------------------------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [jfreymuth/pulse](https://github.com/jfreymuth/pulse)            | Pure Go client of the PulseAudio protocol | **The main path.** PipeWire serves this protocol (`pipewire-pulse`), so omm8 records alongside a DAW or the player's monitoring, with no subprocess. Records streams; v0.1.3, August 2026.                                      |
| Raw ALSA (`/dev/snd/pcmC<n>D0c`)                                 | ioctls through `golang.org/x/sys/unix`    | A fallback for machines without PipeWire or PulseAudio, as [internal/midi](../internal/midi/midi.go) opens raw MIDI. An ALSA hardware device usually takes one client: if PipeWire holds the M8's input, the open fails (busy). |
| [yobert/alsa](https://github.com/yobert/alsa)                    | Pure Go ALSA, with capture                | Would save writing the ioctls, but unchanged since January 2023.                                                                                                                                                                |
| `pw-record` or `parecord` as a subprocess                        | What `record_m8.sh` does                  | Works, but adds a runtime dependency that the library makes unnecessary.                                                                                                                                                        |
| [gen2brain/malgo](https://github.com/gen2brain/malgo), PortAudio | Bindings to C audio libraries             | **No:** they need cgo.                                                                                                                                                                                                          |

Start with `pulse` alone, and say plainly when no PipeWire or PulseAudio
server answers. That covers practically every Linux desktop an M8 is plugged
into. Add the raw ALSA fallback only if someone needs it.

The audio device's name (`Dirtywave M8`), its format and channel count depend
on the model, so they belong in `internal/profile`.

## Analysis

Per window of 50 to 100 ms, computed while the audio streams in, per channel:

- **Clipping:** samples at or near full scale, and runs of consecutive
  full-scale samples. Digital clipping is exact to detect. The USB level
  follows the mixer's `MIX` volume ([protocol-notes.md](protocol-notes.md)),
  so "too loud" and "too quiet" are relative to that setting, and an answer
  should say what `MIX` was.
- **Silences:** stretches below a threshold (around −60 dBFS) with a start, an
  end and a length. A minimum length keeps rests between notes out.
- **Spectrum:** energy in 8 to 10 named bands (sub, bass, low mid, mid, high
  mid, presence, air), the centroid, the loudest frequency, and maybe a rough
  pitch. Named bands read better for an agent than a raw FFT.
- **Stereo:** balance and correlation, which catch a dead channel or phase
  cancellation.

The FFT is omm8's own (`internal/audio/fft.go`). `gonum.org/v1/gonum/dsp/fourier`
is pure Go and faster, but it's a large dependency for something we already
have; add it only if we need its windows or filters. The rest is arithmetic.

## The song position

The snapshot already knows where playback is. Stamping each window with the
song row, chain and phrase step turns "silent at 12.3 s" into "silent on song
row 04, phrase 1A, steps 8 to F", which the agent can act on. The alignment is
about as precise as the screen polling (tens of milliseconds), which is enough
at the step level.

## Tools

- **`m8_listen {seconds, start_playback?, song_row?, recent?, silence_db?, silence_min_s?, force?}`** records a bounded window and
  returns a compact summary: peak and RMS dBFS, clipping events, silent spans,
  band energies over time, each with its song position. A summary, never
  samples, so it fits in the agent's context.
- **A rolling buffer** that runs in the background, so `m8_state` can mention
  "clipped 3 times in the last 10 s", and a question about what just happened
  has an answer.

## Tests

Synthetic clips (sines, silence, square waves at full scale, a lone peak, one
dead channel, opposite phases, mono) go through the analysis offline, generated
in the tests (`internal/audio`). `m8_listen` runs on the virtual M8 with a fake
recording (`internal/mcpserver`). Real clips of the M8 can go in `testdata/`,
next to the recordings, once one is worth keeping.

## Status

Built: capture through `pulse` (`internal/audio`, the device in
`profile.Hardware.Audio`), the analysis, and `m8_listen` with the position
stamps and `start_playback`.

- **Coexistence:** omm8 and `parecord` recorded the M8's input at the same
  time, both complete.
- **On the device:** a WAVSYNTH phrase written for the test at song row F0,
  played with `start_playback`, read -9 dBFS RMS, centred (correlation 1),
  loudest in the bass, and the playback stopped afterwards. What it taught:
  - A pulse wave is off centre: its DC leaked into the lowest bins and was the
    "loudest frequency" (5 Hz). The loudest frequency and the centroid now
    start at the first band's 20 Hz.
  - A track playing off the screen's rows has no play marker, only its note
    in the track display. A single "song row" is given only when every
    sounding track shows it; otherwise the rows are listed, with the tracks
    off screen.
  - The first timelines read "stopped" for a second of playback: the
    recording counted the editor's way to the song row. It now counts from
    the PLAY press. Measured with a probe, the observer recorded playback 55
    to 70 ms after PLAY, and each move of the song view's and the phrase
    view's markers within about 130 ms: a position is a tenth of a second
    behind the audio.
  - Clipping could not be provoked without raising the mixer: an instrument
    at AMP FF stays at -7.9 dBFS through its LIM (CLIP) and MIX E0. The
    synthetic tests cover it.
- **On a real song:** 20 s of the GEN_FLUTEALCHEMY demo (MIX E0) read peak
  -3.8/-3.2 dBFS, RMS -16, no clipping, correlation 0.57, and a low C entering
  at 15 s (the bass band up 13 dB, the loudest frequency 65 Hz, the centroid
  from 1300 to 840 Hz). `m8_state` under `serve --audio` summed up the last
  10 s alike.
- **Overlapping listens:** each `m8_listen` opens its own stream, so several
  can record at once. With `start_playback`, a song already playing is never
  restarted, and the playback a listen started stops only when the last
  overlapping listen ends (`listeners` in `listen.go`).
- **The host's input level:** the host's volume and mute of the M8's input
  apply before omm8 hears it. `m8_listen` and `m8_state`'s `audio` say so
  when it isn't at 100% (with the offset in dB) or is muted.
- **Choices:** a clip is a run of 3 samples at -0.01 dBFS or above on one
  rail. With `start_playback`, the seconds count from just before PLAY. In a
  view that shows no position, a window gets the last position seen and its
  age (no estimate from the tempo).

The rolling buffer is opt-in, `omm8 serve --audio`, since a stream kept open
stops the M8's input from suspending. It keeps the last minute measured and
the screen's positions; `m8_state` sums up the last 10 s under `audio`, and
`m8_listen recent=true` answers from it at once. Windows are stamped from when
their frames arrived, so the audio's clock never drifts from the screen's. When
no frames arrive for 3 s (the M8 unplugged), it records again every 5 s, and
`audio` says why it isn't recording.

Left:

- A rough pitch per segment. An agent studying the demo asked whether a
  table's TSP moved the whole chord: the loudest frequency (5.4 Hz bins, one
  peak a second) can't tell a small transpose. A pitch tracker on the
  strongest partials would.
- The raw ALSA fallback, if someone needs it.
