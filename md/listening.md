# Listening to the M8

A design for letting the agent hear what the M8 plays. The agent can't listen,
but it can read a summary of the audio: levels, clipping, silences and the
spectrum over time, each tied to the song position. It would then know when a
track goes silent unexpectedly, when the mix clips, or when a sound is dull or
harsh, and could fix the cause in the song.

Nothing here is built yet.

## What exists

- [tools/dev/record_m8.sh](../tools/dev/record_m8.sh) records the M8's USB
  audio input from the host's PipeWire with `parecord` (44.1 kHz, 24-bit,
  stereo).
- [tools/dev/audiostats](../tools/dev/audiostats/main.go) prints, second by
  second, the RMS level (dBFS), the spectral centroid and the loudest
  frequency, decoded with ffmpeg. It has a pure-Go FFT of about 30 lines.

Both are developer helpers: they need `parecord` and ffmpeg, and agents can't
reach them through MCP.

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

Move the FFT from `audiostats` into `internal/`. `gonum.org/v1/gonum/dsp/fourier`
is pure Go and faster, but it's a large dependency for something we already
have; add it only if we need its windows or filters. The rest is arithmetic.

## The song position

The snapshot already knows where playback is. Stamping each window with the
song row, chain and phrase step turns "silent at 12.3 s" into "silent on song
row 04, phrase 1A, steps 8 to F", which the agent can act on. The alignment is
about as precise as the screen polling (tens of milliseconds), which is enough
at the step level.

## Tools

- **`m8_listen {seconds, start_playback?}`** records a bounded window and
  returns a compact summary: peak and RMS dBFS, clipping events, silent spans,
  band energies over time, each with its song position. A summary, never
  samples, so it fits in the agent's context.
- **A rolling buffer** that runs in the background, so `m8_state` can mention
  "clipped 3 times in the last 10 s", and a question about what just happened
  has an answer.

## Tests

Synthetic clips (sines, silence, square waves at full scale, one dead channel)
go through the analysis offline, read with a small WAV reader or
`go-audio/wav`. Real clips of the M8 go in `testdata/`, next to the recordings.

## First step

Record the M8's input through `pulse` while something else (a DAW or
`pw-record`) holds it too, to confirm they coexist.

## Effort

About two days: capture through `pulse` in a few hours, the analysis and the
silence and clipping detection in a day, the position stamps, the tool and the
tests in the rest.
