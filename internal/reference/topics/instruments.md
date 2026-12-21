# M8 instruments

Source: Operation Manual [p. 16-23, 50-65, 76-80] (printed page numbers), changelog 6.5.2 C to 6.6.5 (marked "(6.6+ changelog)") and earlier changelog where noted. The manual gives parameter NAMES and meanings but almost never numeric ranges: unless said otherwise values are hex 00-FF with edit by [EDIT]+arrows. Recipes in section 10 are starting points suggested here, NOT from the manual; tune by ear.

## 1. General

- 128 instruments per song; each = type + parameters + 4 modulator slots + a table + optional EQ slot [p. 16, 18, 24].
- `TYPE` options: NONE (unused slot), WAVSYNTH, MACROSYN, SAMPLER, FM SYNTH, HYPERSYNTH, MIDI OUT, EXTERNAL [p. 16]. 7 usable types.
- General settings [p. 16]:
  - `TYPE`, `LOAD`/`SAVE` (instrument preset on the SD card), `NAME`.
  - `TRANSP.` ON/OFF: whether scale, chain TSP and project transpose affect this instrument. Turn OFF for drums/FX.
  - `TABLE TIC`: default table speed; `01` = one tick per row, `02` = two ticks, etc.; special modes TIC00, FC, FD, FE, FF (see tables.md) [p. 16, 24]. Overridden by the `TIC` FX.
  - `EQ`: EQ bank number (128 banks); [EDIT] or [SHIFT]+[RIGHT] on it opens the EQ Editor [p. 16, 32].
- Instrument view shortcuts: [OPTION]+[LEFT/RIGHT] previous/next instrument, [OPTION]+[UP/DOWN] +/-16; [EDIT]+[PLAY] preview; [SHIFT]+[OPTION] copy, [SHIFT]+[EDIT] paste (undoable) [p. 17]. [EDIT]+[OPTION] resets a value to default.
- Create a new instrument slot from a phrase: on the `I` column press [EDIT] twice (new unused instrument), or [SHIFT]+[OPTION, then EDIT] to clone the current one [p. 14]. [EDIT]+[DOWN] on instrument `00` opens the Instrument Pool [p. 22]. Setting TYPE on a NONE slot makes it a real instrument.
- Instrument Pool (list view): per-instrument mixer columns, load by [EDIT] on an empty slot, reorder with [EDIT]+[UP/DOWN] on the name column, [EDIT]+[OPTION] on the name clears the instrument, [PLAY] previews [p. 22-23].

### 1.1 Shared blocks (every synth type has them, with the exceptions noted)

Multi-mode filter (Wavsynth, Macrosynth, Sampler, FM, Hypersynth, External) [p. 51]:

- `FILTER`: LOW-PASS, HIGH-PASS, BAND-PASS, BAND-STOP, `LP>HP` (low-pass with RES controlling the cutoff of a 1-pole high-pass), ZDF low-pass, ZDF high-pass. Wavsynth additionally has `WAV LP`, `WAV HP`, `WAV BP`, `WAV BS` that apply the filter inside the waveform.
- `CUTOFF`: filter cutoff frequency. `RES`: resonance.

Amplifier (same set) [p. 51]:

- `AMP`: amplifies the signal; anything over max is handled by `LIM`.
- `LIM`: CLIP (hard clip), SIN (through a sine function), FOLD (folded back), WRAP (vertical wrap), POST (hard clip after the filter), POST:AD (soft clip after the filter), POST:W1-W3 (post-filter folding distortions) (W3 added in 6.0.0 changelog).

Mixer block [p. 51]: `DRY` dry level to the track, `MFX` ModFX send, `DEL` delay send, `REV` reverb send. (A pan parameter and a volume parameter exist on the device but are not listed in this manual; use the FX help view or read the screen.)

## 2. WAVSYNTH [p. 50-51]

Wave-table synth and noise generator. An 8-bit sample buffer generated in real time from one of 9 basic shapes, which can be repeated, skewed, mirrored, filtered, overdriven; plus 61 built-in wave tables of 64 waveforms each, scanned with `SCAN` (0.9.x-6.x changelog: wave tables replaced the old "overflow" shapes in 4.0.0).

| Param                                             | Meaning                                                                                                                                                                                                                                                            |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `SHAPE`                                           | PULSE 12%, 25%, 50%, 75% (4 pulse widths), SAW, TRIANGLE, SINE, NOISE PITCHED (LFSR, tonal), NOISE (LFSR), then `WT` wave tables. Index of wave tables 09-45 by name (section 2.1)                                                                                 |
| `SIZE`                                            | horizontal size of the waveform (number of samples); also smoothness of PWM                                                                                                                                                                                        |
| `MULT`                                            | multiplies the waveform by repeating the shape; can sound like hard sync                                                                                                                                                                                           |
| `WARP`                                            | pushes the shape to one side of the table                                                                                                                                                                                                                          |
| `SCAN`                                            | on shapes 0-8: mirrors the waveform at the position (0 to 200%); for PWM set shape PULSE 50% and move SCAN (the manual says "MIRROR": renamed SCAN in 4.0.0). On wave tables: scans through the 64 waveforms. Triangle shape interacts with SCAN (6.2.0 changelog) |
| FILTER, CUTOFF, RES, AMP, LIM, DRY, MFX, DEL, REV | shared blocks above                                                                                                                                                                                                                                                |

### 2.1 Wavetable index [p. 82-89]

Each wave table = 64 waveforms. Numbers are hex; shown as `NN:GROUP:NAME`.

- OSC group: 09 CRUSH, 0A FOLDING, 0B FREQ, 0C FUZZY, 0D GHOST, 0E GRAPHIC, 0F LFOPLAY, 10 LIQUID, 11 MORPHING, 12 MYSTIC, 13 STICKY, 14 TIDAL, 15 TIDY, 16 TUBE, 17 UMBRELLA, 18 UNWIND, 19 VIRAL, 1A WAVES.
- BNK group: 1B DRIP, 1C FROGGY, 1D INSONIC, 1E RADIUS, 1F SCRATCH, 20 SMOOTH, 21 WOBBLE.
- HRM group: 22 ASYMMTRY, 23 BLEEN, 24 FRACTAL, 25 GENTLE, 26 HARMONIC, 27 HYPNOTIC, 28 ITERATIV, 29 MICROWAV, 2A PLAITS01, 2B PLAITS02, 2C RISEFALL, 2D TONAL, 2E TWINE.
- EFX group: 2F ALIEN, 30 CYBERNET, 31 DISORDR, 32 FORMANT, 33 HYPER, 34 JAGGED, 35 MIXED, 36 MULTIPLY, 37 NOWHERE, 38 PINBALL, 39 RINGS, 3A SHIMMER, 3B SPECTRAL, 3C SPOOKY, 3D TRANSFRM, 3E TWISTED, 3F VOCAL, 40 WASHED, 41 WONDER, 42 WOWEE, 43 ZAP.
- VOX group: 44 BRAIDS, 45 VOXSYNTH.
  The same wave tables are available as operator shapes in the FM Synth (5.0.0 changelog). Wavsynth FX: `SNC` oscillator phase (6.0.0 changelog).

## 3. MACROSYNTH [p. 52-53, 76-80]

44 engines ("SHAPES") ported from Mutable Instruments Braids: analog-style, 2-op FM, physical modelling, percussion. `TIMBRE` and `COLOR` have a different meaning per shape.

Params [p. 52]: `SHAPE`, `TIMBRE`, `COLOR`, `DEGRADE` (sample-rate reduction), `REDUX` (bit reduction), then FILTER, CUTOFF, RES, AMP, LIM, DRY, MFX, DEL, REV. FX: a command to strike shapes like PLUCKED/KICK exists (3.x changelog); `ERR` randomize (6.0.0 changelog).

Models (appendix [p. 76-80]), TIMBRE / COLOR meanings (`80` is the neutral centre where stated):

| Model                                | TIMBRE                                    | COLOR                                                                                                 |
| ------------------------------------ | ----------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| CSAW                                 | notch width                               | notch depth and polarity (phasing)                                                                    |
| MORPH                                | sweeps triangle>saw>square>pulse          | tonal character (1-pole filter + waveshaper)                                                          |
| SAW SQUARE                           | dephasing amount / pulse width            | saw to square morph                                                                                   |
| SINE TRIANGLE                        | wavefolder strength                       | sine/triangle balance into the folder                                                                 |
| BUZZ                                 | sine to Dirac comb                        | detune between two blended waveshapes                                                                 |
| SQUARE SUB / SAW SUB                 | width modulation                          | sub oscillator -1 or -2 octaves                                                                       |
| SQUARE SYNC / SAW SYNC               | synced frequency                          | mix                                                                                                   |
| TRIPLE SAW / SQUARE / TRIANGLE / SIN | relative freq of osc 2                    | relative freq of osc 3 (both snap to octaves/fifths)                                                  |
| TRIPLE RING                          | freq of sine 2                            | freq of sine 3                                                                                        |
| SAW SWARM                            | detuning of 7 saws                        | high-pass                                                                                             |
| SAW COMB                             | comb transposition                        | feedback: 80 none, >80 positive, <80 negative                                                         |
| TOY                                  | clock-rate alteration                     | glitches / short-circuits                                                                             |
| DIGITAL FILTER LP / PK / BP / HP     | filter cutoff                             | waveshape saw>square>triangle                                                                         |
| VOSIM                                | formant 1 frequency                       | formant 2 frequency                                                                                   |
| VOWEL, VOWEL FOF                     | vowel a-e-i-o-u                           | formant shift (age/gender)                                                                            |
| HARMONICS                            | centre frequency of harmonic distribution | amplitude distribution of 12 harmonics                                                                |
| FM, FEEDBACK FM, CHAOTIC FEEDBACK FM | modulation amount                         | modulator/carrier frequency interval                                                                  |
| PLUCKED                              | damping                                   | plucking position                                                                                     |
| BOWED                                | friction                                  | bowing position (needs gate/trigger)                                                                  |
| BLOWN / FLUTED                       | air pressure                              | geometry of the instrument                                                                            |
| STRUCK BELL                          | damping                                   | inharmonicity                                                                                         |
| STRUCK DRUM                          | damping                                   | brightness                                                                                            |
| KICK (808)                           | decay time                                | tone/brightness; note pitch = tuning                                                                  |
| CYMBAL                               | cutoff of band-pass                       | balance square-sum vs noise                                                                           |
| SNARE (808)                          | tone (two resonator modes)                | snappy (noise amount)                                                                                 |
| WAVETABLES                           | sweeps the wavetable                      | selects one of 20 wavetables                                                                          |
| WAVE MAP                             | X scan of 16x16 grid                      | Y scan                                                                                                |
| WAV LINE                             | moves through waves                       | interpolation: 00 none, 40 between samples only, 80 always, >80 between waves with reduced resolution |
| WAV PARAPHONIC                       | morph through 16 waves                    | chord structure among 4 voices (00 = unison with detune, thick chorus)                                |
| FILTERED NOISE                       | filter resonance (pitch = cutoff)         | LP/HP crossfade                                                                                       |
| TWIN PEAKS NOISE                     | Q of two band-passes                      | spacing of the two peaks                                                                              |
| CLOCKED NOISE                        | periodicity                               | quantisation 2 to 32 levels                                                                           |
| GRANULAR CLOUD / PARTICLE NOISE      | grain density/overlap                     | grain-frequency randomness                                                                            |
| DIGITAL MOD                          | bit rate                                  | 8-bit data modulated via QPSK                                                                         |

The manual says 44 shapes while this list has more families than that; names are those printed in the appendix; the shape index order on the device is not documented here.
Changelog: PLUCKED could ring on after OFF/INS (fixed 6.6.2-6.6.5) (6.6+ changelog).

## 4. SAMPLER [p. 54-57]

Plays 1 or 2 channel PCM `.wav` (8/16/24/32-bit; compressed formats fail; path under 128 characters) [p. 67]. Streams from SD; pitch ceiling depends on bit depth and mono/stereo: notes above C-4 can be limited, so use 16-bit mono where possible [p. 54, 67]. "CPU TOO BUSY" = SD read overload [p. 4].

| Param                               | Meaning                                                                                                                                                                                                                            |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `SAMPLE` + `LOAD` / `REC.` / `EDIT` | load a wav, record, or open the Sample Editor                                                                                                                                                                                      |
| `SLICE`                             | cut the sample into equal slices mapped from the lowest octave (C-1), or `01 FILE` to use slice markers stored in the wav [p. 54, 57]                                                                                              |
| `PLAY`                              | FWD, REV (no loop); FWDLOOP, REVLOOP; FWD PP, REV PP (ping-pong); OSC, OSC REV, OSC PP (oscillator modes: ignore START, do not restart on retrigger); REPITCH/BPM (pitch follows song tempo; use STEPS/BPM to set original length) |
| `START`, `LOOP ST.`, `LEN`          | start (ignored in OSC modes), loop start, length                                                                                                                                                                                   |
| `DETUNE`                            | 80 = centre; first digit semitones, second 1/16 semitone                                                                                                                                                                           |
| `DEGRADE`                           | sample-rate reduction; any value above 00 disables interpolation                                                                                                                                                                   |
| FILTER...REV                        | shared blocks                                                                                                                                                                                                                      |

Sampler FX (changelog): `SLI` cue a slice, `STA` start offset, `PLY`, `PIT` (works with slices), `ERR`.

Sample Editor [p. 56-57]: open via `REC.`/`EDIT`; exit with [OPTION]. Record with `START` (or power button), `SRC` (L&R, MIC (Model:02), USB, INL, INR, U-L, U-R, ALL, TR1-8 for External Instruments), `VOL`, `ARM` threshold, `PLAY` (start the song at a row while recording). Actions: `SELECT`, `LOOP REGION`, `SLICE MARKER` (up to 128), `PROCESS` (CROP, DELETE, DUPLICATE, NORMALIZE, SILENCE, REVERSE, INVERT, FADE IN/OUT, XFADE LOOP, SQUISH(OTT), MONO MIX/LEFT/RIGHT, DOWNSAMPLE, 16-BIT/8-BIT, SLICE:AUTO, SLICE:SILENC, SLICE:0-128), `NAME`, `SAVE`/`OVERWRITE`. Lazy chop: while playing, [PLAY]+[EDIT] on a slice position adds a marker.
"Selection to Sample" from the Song view makes a new sampler instrument from selected song material (QUICK RENDER, REALTIME, EXTERNAL ONLY) [p. 48].

## 5. FM SYNTH [p. 58-59]

4 operators (A, B, C, D), 12 algorithms. Params [p. 58]:

- `ALGO` 00-0B, as the M8 labels them (firmware 6.6.5): 00 A>B>C>D; 01 [A+B]>C>D; 02 [A>B+C]>D; 03 [A>B+A>C]>D; 04 [A+B+C]>D; 05 [A>B>C]+D; 06 [A>B>C]+[A>B>D]; 07 [A>B]+[C>D]; 08 [A>B]+[A>C]+[A>D]; 09 [A>B]+[A>C]+D; 0A [A>B]+C+D; 0B A+B+C+D (additive). In an A>B notation the left operator modulates the right; D is the final carrier in 00-04.
- Operator `A`/`B`/`C`/`D` shape: SIN, SW2, SW3, SW4, SW5, SW6, SAW, SQU, PUL, IMP, TRI, NOISE (12 base shapes; wavetable shapes "W" onward use the Wavsynth wave tables) [p. 59, 5.0.0 changelog].
- `RATIO`: frequency ratio to the played note (2.00 = octave up, 0.50 = octave down). `LEV/FB`: operator level and feedback.
- `MOD` slots (2 per operator): assign modulator 1-4 (`MOD1-4` values) to `LEV`, `RAT` (adds 0.00-16.00), `PIT` (semitones), `FBK` (0 to set feedback). Copy/paste an operator with [SHIFT]+[OPTION], [SHIFT]+[EDIT] while the cursor is in that OP region [p. 58].
- FILTER, CUTOFF, RES, AMP, LIM, DRY, MFX, DEL, REV.
- 6.6.3 B: CLICK oscillator did not retrigger with the last algorithm (fixed) (6.6+ changelog).
- Practical: modulators (operators on the left) with higher LEV and non-integer RATIO give inharmonic/bell tones; carrier-only (algorithm 0B) = additive.

## 6. HYPERSYNTH [p. 60-61]

6-note chord synth: each interval = two detuned saw waves; plus a square sub-oscillator. 16 chord banks of up to 6 intervals.

| Param                  | Meaning                                                                                                                                       |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `SCALE`                | song scale to use, or `00` = song/track scale settings                                                                                        |
| `CHORD`                | chord bank (16) and its 6 intervals; copy/paste with [SHIFT]+[OPTION] / [SHIFT]+[EDIT]; [EDIT]+[UP/DOWN] can jump an octave (3.1.0 changelog) |
| `SHIFT`                | cross-fade between intervals 1-3 and 4-6                                                                                                      |
| `SWARM`                | detune of the oscillators relative to their interval                                                                                          |
| `WIDTH`                | stereo width, 00 mono to FF full                                                                                                              |
| `SUBOSC`               | mix of sub-oscillator: below 80 two octaves below the root, above 80 one octave below                                                         |
| `SHAPE` (new in 6.6.0) | SAW, SOFT SAW, DARK SAW, SQUARE SOFT, TRIANGLE, SINE, SINE 3X, SINE FB, SINE FOLD, SINE RING, SINE HALF, SINE ORGAN (6.6+ changelog)          |
| FILTER...REV           | shared blocks                                                                                                                                 |

One track note = whole chord (the cheapest way to play chords on a mono track). The `CHD` FX changes the chord (changelog); `SUBOSC` sub interpolation improved in 6.6.0 (6.6+ changelog).

## 7. MIDI OUT [p. 64]

Controls external gear over TRS MIDI (type A) or USB MIDI.

- `PORT`: MIDI and USB, MIDI only, USB only, or INTERNAL (for Track MIDI Input or global CCs from MIDI Settings).
- `CHANNEL` 1-16; `BANK:PG` optional bank select and program change (also as an FX).
- `CC[A-J] CC:VAL`: up to 10 user CC numbers with optional default values, sent with the note-on after program change (6.6.3 C changelog: now only sent on song start, instrument change, or when the CC value changes) (6.6+ changelog).
- Has modulation (envelopes/LFO to CCs) (3.0.0 changelog), `PIT`, `VOL` (CC7), `CHD` and `ADD` commands (uses scale intervals).
- Track MIDI Input (M8 as sound module): in MIDI Settings each track has `CHAN`, `INST#`, `PG CHANGE`, and `MODE` MONO / LEGATO / POLY [p. 45].

## 8. EXTERNAL INSTRUMENT [p. 62-63]

MIDI out plus audio in: notes/MIDI FX go out, audio returns through the instrument's filter and amp. Audio goes to the instrument's playing track; mute input volumes in the Mixer to avoid doubling [p. 62].

- `INPUT`: line-in (stereo, left, right), USB (stereo, left, right) or both. `PORT`, `CHANNEL`, `BANK:PG`, `CC[A-D] CC:VAL` (4 CCs).
- Filter, amp, mixer blocks as other synths. Cannot be rendered offline; record via the Sample Editor with source TR[n] [p. 62].

## 9. Modulation, tables and EQ per instrument

Each instrument has 4 modulator slots (modulation.md), its own table (tables.md) and an EQ bank. Most parameters have a matching FX command; check the FX help view [p. 75].

## 10. Chords on a monophonic M8

Each track plays one note at a time [p. 5]. Options, from cheapest:

1. HYPERSYNTH: one note = up to 6-note chord from the chord bank (CHORD param), with scale tracking (SCALE).
2. MACROSYNTH WAV PARAPHONIC: 4-voice chords selected by COLOR [p. 79].
3. ARP command (`ARP XY` + `ARC`): 3-note fast arpeggio from one note [p. 69].
4. Table arpeggio: N column with chord tones at a fast `TIC` (see tables.md); note: Table note-modes can disable ARP pitch (changelog).
5. Several tracks, same instrument or different: one phrase per track, or `NXT XX` to echo the note to the track on the right with instrument XX (can be chained across tracks, not from track 8) [p. 72].
6. MIDI OUT / External: `CHD` and `ADD` FX for chords on external gear [p. 28].
   Scales (Scale view [p. 28]) let chord intervals follow the key (set key/scale with `SCA`/`SCG`).

## 11. Starting-point recipes (suggestions, not from the manual)

Names of destinations come from the modulator DEST list on the device; look for the parameter name given. "mod1" = first modulator slot (modulation.md).

- Sub bass (Wavsynth): SHAPE SAW or PULSE 50%; FILTER LOW-PASS, CUTOFF ~30-50, RES ~20; mod1 AHD to CUTOFF with short DEC (ATK 00); TRANSP. ON; notes C-3 to C-4 (about 33-65 Hz: a WavSynth sounds two octaves below its note names, so C-1 and C-2 are under 20 Hz).
- Wide pad (Hypersynth): chord bank with a minor/major 7th voicing; SWARM ~0C (28 is out of tune), WIDTH FF, SUBOSC ~90; FILTER LOW-PASS CUTOFF ~70; mod1 ADSR to volume with long ATK/REL; REV send ~60.
- Pluck (Macrosynth): SHAPE PLUCKED, TIMBRE ~50 (damping), COLOR ~80; or Wavsynth SAW with AHD on CUTOFF and a short volume AHD.
- Kick: Macrosynth KICK (TIMBRE = decay, COLOR = tone, note = tune) at C-3 (loudest at about 38 Hz, measured on the M8; at C-1 and C-2 it measured 22 Hz or lower, below what most speakers play); or any synth with a table pitch drop (tables.md cookbook 3); TRANSP. OFF.
- Snare / hat: Macrosynth SNARE (COLOR = snappy) / CYMBAL with short AHD on volume; TRANSP. OFF.
- Bell/keys (FM Synth): ALGO 00 or 01; B RATIO 3.50 with LEV about half, carrier D RATIO 1.00; modulator slot to B LEV with an AHD envelope.
- Sample one-shot drums: Sampler, `SLICE` of a loop, PLAY FWD, notes from C-1 pick slices; `DETUNE` and `START` for variants.
- Bass drone / chiptune lead: Wavsynth PULSE 25% with `SCAN` modulated by a slow LFO for PWM.
