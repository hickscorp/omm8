# M8 modulation (instrument modulation view)

Source: Operation Manual [p. 18-21, 75] (printed page numbers) and changelog. Items marked UNVERIFIED are not stated by the manual. The manual does not list the DEST (destination) names or numeric ranges: read them on the device (help text at the bottom of the screen shows units while editing a value [p. 20]).

## 1. Where and what

- Instrument Modulation view = one step above the Instrument view: [SHIFT]+[UP] from Instrument [p. 18]. Back: [SHIFT]+[DOWN]. Each instrument has 4 modulation slots `MOD1`..`MOD4` [p. 18]. (Inherited from 3.0.0: envelopes and LFOs were replaced by these 4 configurable slots; the type of a slot is chosen by its `MOD[1-4]` field.)
- Each slot is one of [p. 18]:

| Type          | What                                                                           |
| ------------- | ------------------------------------------------------------------------------ |
| AHD ENVELOPE  | Attack-Hold-Decay, tempo based                                                 |
| ADSR ENVELOPE | Attack-Decay-Sustain-Release (bipolar, from 3.0.0 changelog)                   |
| DRUM ENVELOPE | sharp peak then swelling hold, for percussion                                  |
| LFO           | tempo-synced low frequency oscillator (static shape, can free-run or one-shot) |
| TRIG ENVELOPE | AHD, bipolar, triggered by another track or instrument                         |
| TRACKING      | maps note or velocity to a parameter                                           |

- Common fields: `MOD[1-4]` (type), `DEST` (destination parameter), `SRC` (source, when available) [p. 18].
- Shortcuts in this view [p. 19]: [OPTION]+[LEFT/RIGHT] previous/next instrument; [OPTION]+[UP/DOWN] +/-16 instruments; [EDIT]+arrows edit; [EDIT]+[OPTION] default; [SHIFT]+[OPTION] copy the slot, [SHIFT]+[EDIT] paste the slot; [EDIT]+[PLAY] preview; [SHIFT]+[LEFT] / [SHIFT]+[RIGHT] go to Phrase / Table and make the highlighted parameter the default FX command.

## 2. Type details

All time-based values are in ticks, so they scale with song tempo [p. 20]. The help text while editing a parameter explains the value.

### AHD envelope [p. 20]

`ATK` time to reach `AMT`; `HOLD` time to wait after the attack; `DEC` time to fall back to zero; `AMT` amount. Use for plucks, filter blips, pitch zaps, one-shot sweeps.

### ADSR envelope [p. 20]

`ATK`, `DEC` (to sustain level), `SUS` (level held while the note plays), `REL` (time to zero), `AMT`. The release stage starts only when the phrase has a note-off (`---` cleared with [OPTION]+[EDIT]), the `OFF` FX, or a MIDI note release. `KIL` is the other stop command (manual: stops the instrument after the given ticks; it is only `OFF` that is documented to trigger release). 6.6.0: retriggering the same instrument resumes the attack from the current envelope level (6.6+ changelog). 6.6.3: ARP no longer stops on OFF when using ADSR (6.6+ changelog).

### DRUM envelope [p. 20]

`PEAK` shapes the initial transient: it modifies two things, duck amount and peak time (read the help text); `BODY` time to hold the modulation before decay; `DEC` decay to zero. Ignores note-off messages (changelog 3.x fix).

### LFO [p. 20-21]

- `OSC` shape: TRI, SIN, RAMP DN, RAMP UP, EXP DN, EXP UP, SQU DN, SQU UP, RANDOM, DRUNK; the same 10 repeated with a `T` suffix = tick-rate variants where the frequency range runs much faster (in ticks).
- `TRIG` behaviour: `FREE` loops, not reset by new notes; `RETRIG` loops and resets on each new instrument trigger; `HOLD` holds the last value instead of repeating; `ONCE` plays once and resets to the start value.
- `FREQ`: cycle rate in steps (16th notes), or in ticks for the T shapes. `AMT` amount.
- FX: `LA` amount, `LF` frequency, `LT` retrigger with phase offset XX [p. 75].

### TRIG envelope [p. 21]

Like AHD but bipolar (positive or negative amount). `SRC` = an instrument number `00`-`7F`, or `80`-`87` = all instruments on track 1-8. It fires when the source instrument/track triggers a note. Use to duck a pad by the kick (SRC = kick instrument, negative AMT on pad volume = sidechain pump). Changelog 6.6.3: fixes so trig envelopes no longer reset on new notes of the destination instrument, no missed triggers depending on track order, and no stale values (6.6+ changelog).

### TRACKING [p. 21]

`SRC`: `NOTE`, `VELOCITY`, or `VELOCITY TAKEOVER` (disables velocity affecting the instrument volume). `LVAL` = value at the lowest source value, `HVAL` = at the highest; they may be reversed to invert the mapping. Use for keyboard-tracked filter cutoff (NOTE > CUTOFF) or velocity to brightness (VELOCITY > CUTOFF).

## 3. Modulating modulators [p. 18]

Setting `DEST` to `MOD AMT`, `MOD RATE` or `MOD BOTH` makes a slot affect its neighbour: Mod 1 affects Mod 2, 2 affects 3, 3 affects 4, 4 affects 1 (ring).

- `MOD AMT`: scaling factor 0-100% of the neighbour's amount.
- `MOD RATE`: multiplication factor of the neighbour's time-related parameters.
- `MOD BOTH`: both.
  Example: LFO in slot 1 with DEST MOD AMT drives the amount of the envelope in slot 2 (swelling filter pings); slot 2 sends to CUTOFF.

## 4. How modulators combine

- Each slot has its own DEST. How several slots on the SAME destination add or multiply is not stated in the manual (UNVERIFIED; check by ear or on the screen's meters).
- Envelope/LFO amounts are bipolar for ADSR and TRIG (can push a parameter down), per the manual's "bipolar" wording [p. 21; 3.0.0 changelog].
- The 4-slot parameters also exist as FX commands to offset them from the phrase or table: `EA`/`AT`/`HO`/`DE`/`ET` for envelopes, `LA`/`LF`/`LT` for LFOs (suffix = slot number) [p. 75]. Use `ET` (>00) to retrigger an envelope and `LT` to retrigger an LFO with a phase offset. Relative semantics: see effects.md section 0.
- Retrigger on notes: envelopes and `RETRIG` LFOs restart when a new note triggers the instrument; a phrase note without an `I` value changes pitch without re-triggering [p. 14] (so envelopes are not restarted, UNVERIFIED for all modulator types).
- External instruments and MIDI Out can use modulators to drive CCs (3.0.0 changelog); for FM Synth, `MOD1-4` values feed operator slots (instruments.md).

## 5. Recipes (suggestions, not from the manual)

1. Plucky filter: mod1 = AHD, DEST = CUTOFF, ATK 00, HOLD 00, DEC small, AMT high; keep CUTOFF low in the instrument page.
2. Pad swell: mod1 = ADSR DEST = volume/amp, ATK long, SUS high, REL long.
3. Pitch zap for kick/tom: mod1 = AHD DEST = PITCH, DEC very short, AMT positive (alternative: a table N column, see tables.md).
4. Auto-wobble: mod2 = LFO, OSC SIN or TRI, TRIG RETRIG, FREQ 04 or 08, DEST = CUTOFF.
5. Keyboard tracking: mod3 = TRACKING SRC NOTE DEST CUTOFF so higher notes are brighter.
6. Sidechain pump: on the pad: mod4 = TRIG ENV SRC = kick instrument number (or `80+track`), negative AMT, DEST = volume.
7. Morphing mods: LFO (mod1) DEST MOD RATE modulates the speed of the AHD in mod2.
