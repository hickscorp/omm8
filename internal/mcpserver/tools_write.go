package mcpserver

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/editor"
	"omm8/internal/model"
	"omm8/internal/songflow"
	"omm8/internal/turns"
)

// The declarative writes: each states the result, takes turns with the
// user and answers with receipts.

// PhraseStep is a phrase step as agents give it.
type PhraseStep struct {
	Row        string  `json:"row" jsonschema:"Step 0-F (hex)"`
	Note       *string `json:"note,omitempty" jsonschema:"'C-4', 'D#5' (C4, D#-4 and flats such as Eb4 are read too), 'OFF' (note-off), '' to clear; omit to keep"`
	Volume     *string `json:"volume,omitempty" jsonschema:"Hex 00-7F, '' to clear; omit to keep (a note written on an empty step gets the last volume used, as on the M8: pass '' to leave it empty)"`
	Instrument *string `json:"instrument,omitempty" jsonschema:"Hex instrument number, '' to clear; omit to keep (a note written on an empty step gets the last instrument used, as on the M8: pass '' for a note that plays the track's current instrument)"`
	FX1        *string `json:"fx1,omitempty" jsonschema:"Effect like 'ARP37' (command + hex value), '' to clear"`
	FX2        *string `json:"fx2,omitempty" jsonschema:"Effect in slot 2, like fx1"`
	FX3        *string `json:"fx3,omitempty" jsonschema:"Effect in slot 3, like fx1"`
}

// TableStep is a table row as agents give it.
type TableStep struct {
	Row       string  `json:"row" jsonschema:"Table row 0-F (hex)"`
	Transpose *string `json:"transpose,omitempty" jsonschema:"Hex semitones added to the note (00 = none)"`
	Volume    *string `json:"volume,omitempty" jsonschema:"Hex volume 00-7F (multiplies the phrase volume)"`
	FX1       *string `json:"fx1,omitempty" jsonschema:"Effect like 'THO00' or 'PVB44', '' to clear"`
	FX2       *string `json:"fx2,omitempty" jsonschema:"Effect in slot 2"`
	FX3       *string `json:"fx3,omitempty" jsonschema:"Effect in slot 3"`
}

// SongCell is a song cell as agents give it.
type SongCell struct {
	Row   string `json:"row" jsonschema:"Song row 00-FF (hex)"`
	Track int    `json:"track" jsonschema:"Track 1-8"`
	Chain string `json:"chain" jsonschema:"Chain number (hex), '' to empty the cell"`
}

// ChainStep is a chain row as agents give it.
type ChainStep struct {
	Row       string  `json:"row" jsonschema:"Chain row 0-F (hex), or a range such as 0-B: every row of it gets the same phrase and transpose"`
	Phrase    *string `json:"phrase,omitempty" jsonschema:"Phrase number (hex), '' to clear; omit to keep"`
	Transpose *string `json:"transpose,omitempty" jsonschema:"Hex semitones for this phrase; omit to keep"`
}

// fx reads effect slots: nil keeps, "" clears, "ARP37" sets.
func fx(slots ...*string) ([]*editor.FX, error) {
	out := make([]*editor.FX, len(slots))
	given := false
	for i, f := range slots {
		if f == nil {
			continue
		}
		given = true
		v := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(*f), " ", ""))
		if v == "" {
			out[i] = &editor.FX{Command: "", Value: "00"}
			continue
		}
		if len(v) != 5 {
			return nil, fmt.Errorf("effect %s must be a 3-letter command and 2 hex digits, like ARP37", quote(*f))
		}
		out[i] = &editor.FX{Command: v[:3], Value: v[3:]}
	}
	if !given {
		return nil, nil
	}
	return out, nil
}

// steps turns phrase steps into the editor's, by row. A bad value ends the
// guarded action.
func steps(in []PhraseStep) map[int]editor.Step {
	out := map[int]editor.Step{}
	for _, s := range in {
		f, err := fx(s.FX1, s.FX2, s.FX3)
		if err != nil {
			panic(badArg{err})
		}
		r := must(rowArg(s.Row, "row"))
		if _, dup := out[r]; dup {
			panic(badArg{fmt.Errorf("row %X is given twice", r)})
		}
		out[r] = editor.Step{Note: s.Note, Volume: s.Volume, Instrument: s.Instrument, FX: f}
	}
	return out
}

// addWriteTools adds m8_write_phrase, m8_write_chain, m8_goto, m8_instrument, m8_mixer,
// m8_project, m8_save, m8_load, m8_set_song, m8_song_rows, m8_set_chain,
// m8_set_phrase and m8_set_table.
func (s *Server) addWriteTools(ts toolset) {
	type writePhraseIn struct {
		Track       int          `json:"track" jsonschema:"Track 1-8"`
		SongRow     string       `json:"song_row" jsonschema:"Song row 00-FF (hex)"`
		ChainRow    string       `json:"chain_row" jsonschema:"Chain row 0-F (hex)"`
		Steps       []PhraseStep `json:"steps"`
		AllowShared bool         `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool         `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_write_phrase", `Write steps into the phrase played on track (1-8) at song_row (00-FF),
chain_row (0-F). An empty song cell or chain row gets a new chain or
phrase (unused numbers).
- Only the given fields of the given steps change.
- While the song plays, a new chain is built out of the way and put in
  its song cell once written, so the track never plays it empty.
- An empty song cell above song_row on this track is its loop point:
  playback started above it doesn't reach this chain unless SNG, HOPFF
  or a cue changes that.
- A chain ends at its first empty row: a phrase at chain_row 2 of a new
  chain doesn't play until rows 0 and 1 hold phrases (the answer says so).
- A chain shorter than the others of its song row makes its track drift:
  write its other rows before the song reaches them.
- A phrase used in several places is refused unless allow_shared=true.
- Answers ok and the receipts; FAILED or STOPPED with the screen
  otherwise. A chain built out of the way (the song playing) is then
  taken out of the song again (when the user stepped in, the answer says
  where it was left); one created in its song cell stays there.`,
		func(ctx context.Context, in writePhraseIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				songRow, track, chainRow := must(hexArg(in.SongRow, "song_row")), must(trackArg(in.Track)), must(rowArg(in.ChainRow, "chain_row"))
				if _, err := ed.WritePhraseAt(songRow, track, chainRow, steps(in.Steps), in.AllowShared); err != nil {
					return nil, err
				}
				return s.withSongGap(s.chainGap(songRow, track, chainRow), songRow), nil
			}))
		})

	type chainPhrase struct {
		ChainRow string       `json:"chain_row" jsonschema:"Chain row 0-F (hex)"`
		Steps    []PhraseStep `json:"steps"`
	}
	type writeChainIn struct {
		Track       int           `json:"track" jsonschema:"Track 1-8"`
		SongRow     string        `json:"song_row" jsonschema:"Song row 00-FF (hex)"`
		Phrases     []chainPhrase `json:"phrases" jsonschema:"The phrases, one per chain row: rows 0, 1, 2... for a chain that plays them in turn"`
		AllowShared bool          `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool          `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_write_chain", `Write a whole chain in one call: the steps of several phrases, one per
chain row, in the chain on track (1-8) at song_row (00-FF). As
m8_write_phrase for each, in one turn: an empty song cell or chain row
gets a new chain or phrase, and only the given fields change.
- The chain plays its rows in turn and ends at its first empty row: give
  rows 0, 1, 2... (a phrase of rests for a silent bar).
- While the song plays, a new chain is built out of the way with all its
  phrases, then put in its song cell: its track never plays it short.
- A phrase used in several places is refused unless allow_shared=true.
- Answers as m8_write_phrase.`,
		func(ctx context.Context, in writeChainIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				songRow, track := must(hexArg(in.SongRow, "song_row")), must(trackArg(in.Track))
				phrases := map[int]map[int]editor.Step{}
				last := 0
				for _, p := range in.Phrases {
					r := must(rowArg(p.ChainRow, "chain_row"))
					if _, twice := phrases[r]; twice {
						return nil, fmt.Errorf("chain row %X given twice", r)
					}
					phrases[r], last = steps(p.Steps), max(last, r)
				}
				if _, err := ed.WriteChainAt(songRow, track, phrases, in.AllowShared); err != nil {
					return nil, err
				}
				return s.withSongGap(s.chainGap(songRow, track, last), songRow), nil
			}))
		})

	type gotoIn struct {
		View     string  `json:"view" jsonschema:"song, chain, phrase, instrument or table"`
		SongRow  *string `json:"song_row,omitempty" jsonschema:"Song row 00-FF (hex)"`
		Track    *int    `json:"track,omitempty" jsonschema:"Track 1-8"`
		ChainRow *string `json:"chain_row,omitempty" jsonschema:"Chain row 0-F (hex), for a phrase"`
		Force    bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_goto", `Show a view: song, chain, phrase, instrument or table, and leave the M8
there (the user's cursor isn't put back). With song_row + track (+
chain_row for a phrase), first moves the song cursor there and opens the
chain (and phrase) in that cell. Never creates anything: an empty cell is
an error (m8_write_phrase creates).`,
		func(ctx context.Context, in gotoIn) (*mcp.CallToolResult, error) {
			// Half a position is refused: going to the view alone would
			// answer ok somewhere else. Arguments are checked before the
			// turn: a wrong one presses nothing.
			switch {
			case (in.SongRow == nil) != (in.Track == nil):
				return failed("song_row and track go together"), nil
			case in.ChainRow != nil && (in.View != "phrase" || in.SongRow == nil):
				return failed("chain_row names a phrase, with song_row and track: view 'phrase' only"), nil
			}
			var row, track int
			var chainRow *int
			if in.SongRow != nil {
				var err error
				if row, err = hexArg(*in.SongRow, "song_row"); err != nil {
					return failed("%v", err), nil
				}
				if track, err = trackArg(*in.Track); err != nil {
					return failed("%v", err), nil
				}
				if chainRow, err = phraseChainRow(in.View, in.ChainRow); err != nil {
					return failed("%v", err), nil
				}
			}
			opt := turns.Options{Force: in.Force, Restore: new(bool), ShowScreen: true}
			return s.edit(ctx, opt, func(ed *editor.Editor) (any, error) {
				switch {
				case in.SongRow != nil && in.View == "song":
					// Moving the song cursor creates nothing, even on an
					// empty cell.
					_, err := ed.OpenSongCell(row, track, false)
					return nil, err
				case in.SongRow != nil:
					_, err := ed.OpenExisting(row, track, chainRow)
					if err != nil || in.View == "phrase" {
						return nil, err
					}
				}
				_, err := ed.GotoView(in.View)
				return nil, err
			})
		})

	type instrumentIn struct {
		Number string            `json:"number" jsonschema:"Instrument 00-7F (hex)"`
		Type   *string           `json:"type,omitempty" jsonschema:"WAVSYNTH, MACROSYN, SAMPLER, FMSYNTH, HYPERSYN, MIDIOUT, EXTERNAL"`
		Params map[string]string `json:"params,omitempty" jsonschema:"Parameters by on-screen label, such as {\"CUTOFF\": \"60\"}"`
		Mods   map[string]string `json:"mods,omitempty" jsonschema:"Modulator parameters, such as {\"MOD1\": \"AHD ENV\", \"MOD1 DEST\": \"VOLUME\", \"MOD1 DEC\": \"C0\"}"`
		Force  bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_instrument", `Set up instrument number (00-7F): its type, parameters and modulators.
Answers ok, the receipts, and every parameter as it now is (modulators
under "mods").
- type: WAVSYNTH, MACROSYN, SAMPLER, FMSYNTH, HYPERSYN, MIDIOUT,
  EXTERNAL; it decides which parameters exist. The M8 asks LOSE CHANGES
  TO INSTRUMENT? before changing an edited instrument's type: omm8
  answers OK only for an instrument it set up from NONE since it
  connected and the user hasn't touched; otherwise the call fails,
  changing nothing.
- params: by on-screen label, such as {"CUTOFF": "60", "RES": "40"}. Hex
  values are set exactly. Named values (ON/OFF, types) are stepped to
  until shown; spaces and punctuation don't count (LOW-PASS matches
  01LOWPASS). A parameter of several cells takes them all, as shown:
  CHORD "01 00 03 07 0A 00 00", LEV/FB "80/00 60/10 80/00 40/00". NAME
  is refused, and an FM synth's RATIO unless as it shows (leave it out).
- mods: by modulator and label, as m8_read shows them: "MOD1" (AHD ENV,
  ADSR ENV, DRUM ENV, LFO, TRIG ENV, TRACKING), "MOD1 DEST", "MOD1 AMT",
  "MOD1 ATK"...
- Every label is checked before the first press (a modulator's, once its
  new type is set). A named value not in its list fails the call, and
  the parameters it had set are put back (a changed type stays).
- The M8 opens instruments only from a phrase: on a new project, write
  one with m8_write_phrase first.`,
		func(ctx context.Context, in instrumentIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				n := must(s.instrumentArg(in.Number, "number"))
				if _, err := ed.SetInstrument(n, or(in.Type, ""), in.Params, in.Mods); err != nil {
					return nil, err
				}
				return ed.ReadInstrument(n)
			}))
		})

	type mixerIn struct {
		Params map[string]string `json:"params,omitempty" jsonschema:"Levels by name, hex 00-FF, such as {\"MIX\": \"E0\", \"TRACK 3\": \"A0\"}; none only reads"`
		Force  bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_mixer", `Set mixer levels by name (hex 00-FF), then answer every level as it now
is; without params, only read them.
- OUTPUT VOL: the level of the output in use (above F0 is loud), under
  the name the M8 shows: OUTPUT VOL with a headset in the headphone jack,
  SPEAKER VOL without. They are two levels; either name sets the one
  shown. MIX: the song's mix.
- TRACK 1 to TRACK 8: the track volumes.
- MX, DE, RE: the chorus (ModFX), delay and reverb returns.
- INPUT, USB: the audio inputs; their sends INPUT MX, INPUT DE, INPUT
  RE, USB MX, USB DE, USB RE.
- LIM: limiter. DJF: DJ filter (80 off, lower low-pass, higher
  high-pass). OTT: parallel compression (00-80 mixes it in).
Names and values are checked before the first press. To move levels in
time with the song, use mixer effects in a phrase (VMV, VT1-VT8, DJC...:
m8_docs effects). The effect settings (delay time, reverb size...) are
m8_effects.`,
		func(ctx context.Context, in mixerIn) (*mcp.CallToolResult, error) {
			params := map[string]string{}
			for l, v := range in.Params {
				name := strings.ToUpper(strings.TrimSpace(l))
				if _, dup := params[name]; dup {
					return failed("%s is given twice", name), nil
				}
				params[name] = v
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if len(params) > 0 {
					if _, err := ed.SetMixer(params); err != nil {
						return nil, err
					}
				}
				return ed.ReadMixer()
			})
		})

	type effectsIn struct {
		Params map[string]string `json:"params,omitempty" jsonschema:"Settings by block and label, such as {\"DELAY FEEDBACK\": \"A0\", \"MODFX MOD TYPE\": \"PHASER\", \"DELAY TIME L:R\": \"30:30\"}; none only reads"`
		Force  bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_effects", `Set the effect settings (the view below the mixer) by block and label,
then answer every setting as it now is; without params, only read them.
- MODFX: MOD TYPE (CHORUS, PHASER, FLANGER, COMB, or 00-03), MOD DEPTH, MOD
  FREQ, STEREO WIDTH, REVERB SEND.
- DELAY: TIME L, TIME R (in beats and fractions), FEEDBACK, STEREO
  WIDTH, REVERB SEND.
- REVERB: ROOM SIZE, DECAY, SHIMMER, MOD DEPTH, MOD FREQ, STEREO WIDTH.
- Names are the block, a space and the label: "DELAY FEEDBACK". A pair
  can be given as one: "DELAY TIME L:R": "30:30", "REVERB
  DECAY:SHIMMER": "E0:00".
- Values are hex 00-FF. They are the whole song's: the returns are
  levels of m8_mixer (MX, DE, RE).
Names and values are checked before the first press. m8_eq reads and
sets the INPUT EQs.`,
		func(ctx context.Context, in effectsIn) (*mcp.CallToolResult, error) {
			params := map[string]string{}
			for l, v := range in.Params {
				name := strings.Join(strings.Fields(strings.ToUpper(l)), " ")
				if _, dup := params[name]; dup {
					return failed("%s is given twice", name), nil
				}
				params[name] = v
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if len(params) > 0 {
					if _, err := ed.SetEffects(params); err != nil {
						return nil, err
					}
				}
				return ed.ReadEffects()
			})
		})

	type scaleIn struct {
		Number string            `json:"number" jsonschema:"Scale number (hex 00-0F); m8_project SCALE is the one the song uses"`
		Params map[string]string `json:"params,omitempty" jsonschema:"Values by label, such as {\"KEY\": \"D\", \"F# EN\": \"ON\", \"F EN\": \"OFF\"}; none only reads"`
		Force  bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_scale", `Set which notes of a scale are on, and the project's KEY, then answer
the scale as it now is; without params, only read it.
- A scale is the project's (16 per project, manual p. 28): changing one
  changes every part of this song that uses it. To try one out, set a
  scale the song doesn't use and pick it with m8_project SCALE.
- KEY: C C# D D# E F F# G G# A A# B. It is the project's key, not this
  scale's (manual p. 28): every scale shows it, and setting it on any
  scale moves the key of the whole song (m8_project SCALE shows it too);
  its receipt says "project KEY".
- "<NOTE> EN": ON or OFF (shown "--"), for C to B, counted from C.
- Read only: "<NOTE> OFFSET" and "<NOTE> CENTS" (the note's tuning, in
  semitones and hundredths), TUNE and TUNE CENTS (440.00), NAME.
- The scale editor opens from the groove view, above a phrase: the song
  needs one.
Labels and values are checked before the first press.`,
		func(ctx context.Context, in scaleIn) (*mcp.CallToolResult, error) {
			params := map[string]string{}
			for l, v := range in.Params {
				name := strings.Join(strings.Fields(strings.ToUpper(l)), " ")
				if _, dup := params[name]; dup {
					return failed("%s is given twice", name), nil
				}
				params[name] = v
			}
			n, err := s.numberArg("scale", in.Number, "number") // before the turn: a wrong one presses nothing
			if err != nil {
				return failed("%v", err), nil
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if len(params) > 0 {
					if _, err := ed.SetScale(n, params); err != nil {
						return nil, err
					}
				}
				return ed.ReadScale(n)
			})
		})

	type eqIn struct {
		EQ     string            `json:"eq" jsonschema:"MIX (the main mix), MODFX, DELAY or REVERB (an effect's input)"`
		Params map[string]string `json:"params,omitempty" jsonschema:"Values by band and parameter, such as {\"LOW GAIN\": \"-3\", \"MID FREQ\": \"800\", \"HIGH TYPE\": \"HI.CUT\"}; none only reads"`
		Force  bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_eq", `Set values of an EQ, then answer the whole EQ as it now is; without
params, only read it. The EQs: MIX (the main mix, from the mixer's EQ),
MODFX, DELAY and REVERB (each effect's input, from the effect settings).
- Three bands, LOW, MID and HIGH, each with GAIN (dB, such as "-3" or
  "2.5", -40 to 40), FREQ (Hz, "800" or "2K"), Q, TYPE (LOWCUT
  LOWSHELF BELL BANDPASS HI.SHELF HI.CUT ALLPASS) and MODE (STEREO MID
  SIDE LEFT RIGHT). Names are the band, a space and the parameter: "MID FREQ".
- Numbers are stepped until the screen shows them; where the M8 has no
  such value, it stops on the nearest: the answer shows what it is.
  FREQ moves by ratios, so the values it can reach depend on where it
  starts: a value left may not come back exactly (1000 comes back 1003).
- An instrument's EQ (a bank shared by instruments) isn't reached yet.
Names and values are checked before the first press.`,
		func(ctx context.Context, in eqIn) (*mcp.CallToolResult, error) {
			name := strings.ToUpper(strings.TrimSpace(in.EQ))
			params := map[string]string{}
			for l, v := range in.Params {
				label := strings.Join(strings.Fields(strings.ToUpper(l)), " ")
				if _, dup := params[label]; dup {
					return failed("%s is given twice", label), nil
				}
				params[label] = v
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if len(params) > 0 {
					if _, err := ed.SetEQ(name, params); err != nil {
						return nil, err
					}
				}
				return ed.ReadEQ(name)
			})
		})

	type poolIn struct {
		Levels map[string]map[string]string `json:"levels,omitempty" jsonschema:"Levels by instrument (hex) then DRY, MX, DE or RV, hex 00-FF, such as {\"03\": {\"DRY\": \"A0\", \"RV\": \"40\"}}; none only reads"`
		Force  bool                         `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_instrument_pool", `Read every instrument of the song in one call, from the instrument pool:
its name, DRY (its level), MX, DE and RV (its chorus, delay and reverb
sends) and EQ (its EQ bank), by instrument number; empty slots are left
out. With levels, set DRY, MX, DE or RV of instruments first, with
receipts.
- NAME and EQ are read only. Nothing here loads, moves or clears an
  instrument.
- An empty slot is refused. Levels are checked before the first press.
- The pool opens from an instrument, which opens from a phrase: the song
  needs one. Reading pages through all the instruments (00-7F) takes a few
  seconds.`,
		func(ctx context.Context, in poolIn) (*mcp.CallToolResult, error) {
			levels := map[int]map[string]string{}
			for inst, cols := range in.Levels {
				n, err := hexArg(inst, "instrument")
				if err != nil {
					return failed("%v", err), nil
				}
				if _, dup := levels[n]; dup {
					return failed("instrument %02X is given twice", n), nil
				}
				levels[n] = map[string]string{}
				for c, v := range cols {
					name := strings.ToUpper(strings.TrimSpace(c))
					if _, dup := levels[n][name]; dup {
						return failed("instrument %02X %s is given twice", n, name), nil
					}
					levels[n][name] = v
				}
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if len(levels) > 0 {
					if _, err := ed.SetPool(levels); err != nil {
						return nil, err
					}
				}
				return ed.ReadPool()
			})
		})

	type projectIn struct {
		Settings map[string]string `json:"settings,omitempty" jsonschema:"Settings by name, such as {\"TEMPO\": \"92.5\", \"SCALE\": \"01\"}; none only reads"`
		Force    bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_project", `Set project settings by name, then answer them as the M8 shows them;
without settings, only read them.
- TEMPO: beats per minute, such as "120" or "92.5" (shown "092.50").
- TRANSPOSE: the whole song's transpose, hex (01 is +1, FF is -1).
- GROOVE, SCALE, LIVE QUANTIZE: a hex number ("01") or the name the M8
  shows after it ("C MAJOR", "CHAIN LEN"); shown as "01C MAJOR".
- SCALE's first digit is the project's KEY ("51F MAJOR": scale 1 in F):
  a scale number 00-0F keeps the key (m8_scale KEY sets it).
- NAME: the file name m8_save uses: up to 12 of A-Z 0-9 space and
  _ - + ! @ # $ % ^ & = ( ), not ending in - or a space. Shown padded
  with '-' (an empty character).
Names and values are checked before the first press.`,
		func(ctx context.Context, in projectIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				settings := map[string]string{}
				for name, v := range in.Settings {
					l := ed.ProjectLabel(name)
					if l == "" {
						l = strings.ToUpper(strings.TrimSpace(name)) // SetProject names what there is
					}
					if _, dup := settings[l]; dup {
						return nil, fmt.Errorf("%s is given twice", l)
					}
					settings[l] = v
				}
				if len(settings) > 0 {
					if _, err := ed.SetProject(settings); err != nil {
						return nil, err
					}
				}
				return ed.ReadProject()
			})
		})

	type saveIn struct {
		Name      *string `json:"name,omitempty" jsonschema:"The NAME to save under (typed first, see m8_project); default the project's NAME"`
		Directory *string `json:"directory,omitempty" jsonschema:"Default: where this session last saved or loaded a song, else /SONGS"`
		Overwrite bool    `json:"overwrite,omitempty" jsonschema:"Save over a song of that name; only when the user asked to replace it (not needed for one this session saved)"`
		Force     bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_save", `Save the song to the SD card (PROJECT > SAVE). Only when the user asked
to save.
- Saves under the project's NAME, or under name, typed into NAME first
  (see m8_project).
- directory (default: where this session last saved or loaded a song,
  else /SONGS) must exist on the SD card: omm8 walks the save browser
  there, and creates no directory.
- A song of that name there is replaced only with overwrite=true (only
  when the user asked to replace it); otherwise nothing is saved and the
  call fails. A song this session saved (since its last m8_load) is
  saved over without it.
- Answers ok and {"path": "/SONGS/LOFI90.m8s", "overwrote": false}, with
  NAME's receipt when it changed.`,
		func(ctx context.Context, in saveIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				old := ""
				if in.Name != nil {
					project, err := ed.ReadProject()
					if err != nil {
						return nil, err
					}
					old = strings.TrimRight(strings.TrimSpace(project["NAME"]), "-") // "-" is an empty character
					if _, err := ed.SetProject(map[string]string{"NAME": *in.Name}); err != nil {
						return nil, err
					}
				}
				dir := "/SONGS"
				if last := s.saveDir.Load(); last != nil {
					dir = *last
				}
				saved, err := ed.Save(or(in.Directory, dir), func(p string) bool {
					_, own := s.ownSaves.Load(strings.ToUpper(p))
					return in.Overwrite || own
				})
				if err == nil {
					s.ownSaves.Store(strings.ToUpper(saved.Path), true)
					dir := path.Dir(saved.Path)
					s.saveDir.Store(&dir)
				}
				// Nothing saved: the project keeps its name.
				if err != nil && in.Name != nil && old != "" && !strings.EqualFold(old, strings.TrimSpace(*in.Name)) {
					if _, rerr := ed.SetProject(map[string]string{"NAME": old}); rerr != nil {
						return nil, fmt.Errorf("%w; NAME stays %s (putting %s back: %v)", err, quote(*in.Name), quote(old), rerr)
					}
					return nil, fmt.Errorf("%w; NAME is back to %s", err, quote(old))
				}
				if gap := s.songGap(1); err == nil && gap != "" {
					return struct {
						editor.Saved
						Warning string `json:"warning"`
					}{saved, strings.TrimPrefix(gap, "warning: ")}, nil
				}
				return saved, err
			})
		})

	type loadIn struct {
		Path           string `json:"path" jsonschema:"The song's path on the SD card, such as /SONGS/JAM.m8s"`
		AllowDangerous bool   `json:"allow_dangerous,omitempty" jsonschema:"Must be true: loading replaces the song on the M8, saved or not. Only when the user asked to load this song"`
		Force          bool   `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_load", `Load a song from the SD card (PROJECT > LOAD). Only when the user asked
to load it: the song on the M8 is replaced, and what wasn't saved is
lost.
- allow_dangerous=true is required.
- path is the song's full path; m8s may be left out. omm8 walks the load
  browser there and fails, loading nothing, when a directory or the song
  isn't there (the error lists what is).
- Everything omm8 had read of the old song is forgotten: read again.
- Answers ok and {"path": "/SONGS/JAM.M8S", "name": "JAM"}: the path as
  the M8 spells it, and the project's NAME; with a note when that NAME
  isn't the file's (check it is the song asked for).`,
		func(ctx context.Context, in loadIn) (*mcp.CallToolResult, error) {
			if !in.AllowDangerous {
				return text("FAILED: loading replaces the song on the M8, saved or not: pass allow_dangerous=true " +
					"only when the user asked to load this song"), nil
			}
			restore := false // the user's place was in the song replaced
			return s.edit(ctx, turns.Options{Force: in.Force, Restore: &restore}, func(ed *editor.Editor) (any, error) {
				out, err := ed.Load(in.Path)
				if err == nil { // the conductor omm8 wrote, and the songs it saved, were the old song's
					s.ownSaves.Clear()
					dir := path.Dir(out.Path) // a save goes back where the song came from
					s.saveDir.Store(&dir)
					s.conductorAt.Store(nil)
					s.conductor.Store(nil)
				}
				return out, err
			})
		})

	type setSongIn struct {
		Cells []SongCell `json:"cells"`
		Force bool       `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_set_song", `Put chains into song cells, or empty them (chain ""). Idempotent.
- An existing chain number reuses that chain and its phrases;
  m8_write_phrase creates new chains.
- An empty cell is its track's loop point, and a track empty on the
  start row plays the chains above it: rest a track with a chain of
  empty phrases, as long as the row's other chains, not an empty cell.
- A cell given twice is refused.
- Rows count in hex (19, 1A... 1F, 20). A row left empty on every track
  cuts the song: the rows under it never play from the top, only when
  cued. The answer warns of two such rows or more, and m8_save of one.`,
		func(ctx context.Context, in setSongIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				cells := map[editor.SongCell]*int{}
				for _, c := range in.Cells {
					var chain *int
					if strings.TrimSpace(c.Chain) != "" {
						n := must(hexArg(c.Chain, "chain"))
						chain = &n
					}
					cell := editor.SongCell{Row: must(hexArg(c.Row, "row")), Track: must(trackArg(c.Track))}
					if _, twice := cells[cell]; twice {
						panic(badArg{fmt.Errorf("song row %02X track %d is given twice", cell.Row, cell.Track)})
					}
					cells[cell] = chain
				}
				if _, err := ed.SetSong(cells); err != nil {
					return nil, err
				}
				var rows []int
				for cell, chain := range cells {
					if chain != nil {
						rows = append(rows, cell.Row)
					}
				}
				return s.withSongGap(nil, rows...), nil
			}))
		})

	type songRowsIn struct {
		At     string  `json:"at" jsonschema:"Song row (hex) where the rows are inserted"`
		Count  int     `json:"count" jsonschema:"How many rows to insert, 1 or more"`
		From   *string `json:"from,omitempty" jsonschema:"First song row (hex) to copy, count rows from it; omit to insert empty rows"`
		Tracks string  `json:"tracks,omitempty" jsonschema:"Tracks the insert covers, like '1-8' (default), '3' or '2-4'"`
		Force  bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_song_rows", `Insert song rows at row at, in tracks (default 1-8): count copies of the
rows from row from on, or count empty rows without from. The rows from at
down move down by count in those tracks.
- Duplicate a section: from = its first row, at = the row after it. Add
  an intro: at=00 and no from, then m8_set_song the new rows.
- All or nothing: refused before any press when a chain would be pushed
  past row FF. After the paste every moved row is checked, and the rows
  are written back when the result is wrong. A press dropped while
  selecting changes nothing (the answer says to try again).
- Not idempotent: each call inserts again. Check the receipts before
  calling it again.
- Slow: a few seconds for each 16 song rows it reads.`,
		func(ctx context.Context, in songRowsIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				at := must(hexArg(in.At, "at"))
				from := -1
				if in.From != nil {
					from = must(hexArg(*in.From, "from"))
				}
				t0, t1 := 1, 8
				if strings.TrimSpace(in.Tracks) != "" {
					var err error
					if t0, t1, err = tracksArg(in.Tracks); err != nil {
						panic(badArg{err})
					}
				}
				_, err := ed.InsertSongRows(at, from, in.Count, t0, t1)
				return nil, err
			}))
		})

	type setChainIn struct {
		Chain       string      `json:"chain" jsonschema:"Chain number (hex)"`
		Rows        []ChainStep `json:"rows"`
		Exact       bool        `json:"exact,omitempty" jsonschema:"Make it exactly what is given: rows and fields not given are emptied"`
		AllowShared bool        `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool        `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_set_chain", `Set rows of chain (hex): each a phrase number and a transpose.
Idempotent; exact=true empties the rows not given. A row can be a range
("0-B"): each row of it gets the same phrase and transpose.
- The chain must be in the song.
- A chain in several song cells is refused unless allow_shared=true.`,
		func(ctx context.Context, in setChainIn) (*mcp.CallToolResult, error) {
			if in.Exact && in.Rows == nil {
				return failed("exact=true without rows would empty chain %s: pass rows: [] to empty it on purpose", in.Chain), nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				rows := map[int]editor.ChainRow{}
				for _, r := range in.Rows {
					for _, n := range must(rowRangeArg(r.Row, "row")) {
						if _, dup := rows[n]; dup {
							return nil, fmt.Errorf("row %X is given twice", n)
						}
						rows[n] = editor.ChainRow{Phrase: r.Phrase, Transpose: r.Transpose}
					}
				}
				_, err := ed.SetChain(must(hexArg(in.Chain, "chain")), rows, in.Exact, in.AllowShared)
				return nil, err
			}))
		})

	type cloneIn struct {
		SongRow     string  `json:"song_row" jsonschema:"Song row 00-FF (hex) of the chain"`
		Track       int     `json:"track" jsonschema:"Track 1-8"`
		ChainRow    *string `json:"chain_row,omitempty" jsonschema:"Chain row 0-F (hex): clone the phrase on it instead of the chain"`
		Deep        bool    `json:"deep,omitempty" jsonschema:"Clone the chain's phrases too, each into a new number"`
		AllowShared bool    `json:"allow_shared,omitempty" jsonschema:"Clone a phrase in a chain used in several song cells (the new number shows in every use)"`
		Force       bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_clone", `Copy the chain in a song cell (or with chain_row, the phrase on that row
of it) into a new unused number with the M8's clone, and put the copy in
its place. Answers the new number.
- deep=true copies the chain's phrases too, each into a new number, and
  answers them in phrases, by the original's ({"03": "07"}).
- For a variation: clone, then set only the cells that differ
  (m8_set_chain, m8_set_phrase on the new number).
- Not idempotent: each call clones again. To copy to another place, put
  the original there first (m8_set_song, m8_set_chain), then clone it
  there.`,
		func(ctx context.Context, in cloneIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				row, track := must(hexArg(in.SongRow, "song_row")), must(trackArg(in.Track))
				if in.ChainRow == nil {
					// A deep clone checks the copy's phrases against the
					// original's afterwards: read them first.
					var orig editor.Grid
					if in.Deep {
						var err error
						if orig, err = ed.ReadGridAt(row, track, nil); err != nil {
							return nil, err
						}
					}
					v, err := ed.OpenSongCell(row, track, false)
					if err != nil {
						return nil, err
					}
					if v.CursorText == nil || strings.Trim(*v.CursorText, "- ") == "" {
						return nil, fmt.Errorf("song row %02X track %d is empty: nothing to clone", row, track)
					}
					_, n, err := ed.Clone(in.Deep)
					if err != nil {
						return nil, err
					}
					out := map[string]any{"chain": fmt.Sprintf("%02X", n)}
					if in.Deep {
						// A dropped second EDIT makes the clone shallow.
						copies, err := ed.DeepenClone(orig, n)
						if len(copies) > 0 {
							out["phrases_cloned_again"] = copies
						}
						if ps := s.clonedPhrases(orig, n); len(ps) > 0 {
							out["phrases"] = ps
						}
						if err != nil {
							return out, fmt.Errorf("checking that chain %02X's phrases are its own, not chain %s's (a dropped press makes a deep clone shallow), failed: %w",
								n, orig.Number, err)
						}
					}
					return out, nil
				}
				if in.Deep {
					return nil, fmt.Errorf("deep clones a chain: leave out chain_row")
				}
				chainRow := must(rowArg(*in.ChainRow, "chain_row"))
				v, err := ed.OpenExisting(row, track, nil)
				if err != nil {
					return nil, err
				}
				if v.Shared && !in.AllowShared {
					return nil, fmt.Errorf("chain %02X is used elsewhere in the song (title mark %s): the clone's number would show in every use; "+
						"clone the chain first, or allow_shared=true", *v.Number, quote(v.Marks))
				}
				if _, err = ed.MoveCursor(&chainRow, "phrase"); err != nil {
					return nil, err
				}
				_, n, err := ed.Clone(false)
				if err != nil {
					return nil, err
				}
				return map[string]string{"phrase": fmt.Sprintf("%02X", n)}, nil
			}))
		})

	type grooveIn struct {
		Number string   `json:"number" jsonschema:"Groove 00-1F (hex)"`
		Ticks  []string `json:"ticks" jsonschema:"Ticks per step (hex), 1 to 16 steps, such as [\"08\",\"04\"] for a swing; 00 skips a step"`
		Force  bool     `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_groove", `Make groove number exactly ticks: ticks per step, one per row; the rows
after them are emptied (the groove loops there). Idempotent.
- The default groove is 06 06: 6 ticks a step, 24 a beat. ["08","04"]
  swings at the same tempo.
- The groove view opens from a phrase: the song needs one.
- Each tick of change is one press (about 0.05 s): 06 to 60 takes about
  5 s. A write that fails puts back the rows it had set.
- Rows are written one at a time, so a groove in use plays half-written
  for a moment. On a playing song, write an unused groove number, then
  switch to it with m8_project GROOVE (it applies at once).`,
		func(ctx context.Context, in grooveIn) (*mcp.CallToolResult, error) {
			// The number is checked before the turn: past the M8's last
			// groove, nothing is pressed.
			number, err := s.numberArg("groove", in.Number, "number")
			if err != nil {
				return failed("%v", err), nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				ticks := make([]int, len(in.Ticks))
				for i, t := range in.Ticks {
					ticks[i] = must(hexArg(t, fmt.Sprintf("ticks[%d]", i)))
				}
				_, err := ed.SetGroove(number, ticks)
				return nil, err
			}))
		})

	type setPhraseIn struct {
		Phrase      string       `json:"phrase" jsonschema:"Phrase number (hex)"`
		Steps       []PhraseStep `json:"steps"`
		Exact       bool         `json:"exact,omitempty" jsonschema:"Make it exactly what is given: rows and fields not given are emptied"`
		AllowShared bool         `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool         `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_set_phrase", `Set steps of phrase (hex), by number. Idempotent: only cells that differ
are pressed; exact=true clears the steps and fields not given.
- The phrase must be in a chain of the song (m8_write_phrase creates one
  in place).
- A phrase used in several places is refused unless allow_shared=true.`,
		func(ctx context.Context, in setPhraseIn) (*mcp.CallToolResult, error) {
			if in.Exact && in.Steps == nil {
				return failed("exact=true without steps would empty phrase %s: pass steps: [] to empty it on purpose", in.Phrase), nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				_, err := ed.SetPhrase(must(hexArg(in.Phrase, "phrase")), steps(in.Steps), in.Exact, in.AllowShared)
				return nil, err
			}))
		})

	tool(ts, "m8_set_table", `Set a table, by its instrument or by its number (hex): per row a
transpose, a volume and up to 3 effects. Idempotent, but for table
"auto"; exact=true empties the rows not given.
- A table runs alongside every note of its instrument, one row per tic
  ticks (TBL.TIC, hex: 01 is fastest, 06 one 16th note at the default
  groove), and loops at its end. THO00 on the row after the last loops
  back early: a row with THO or HOP takes no time (HOP only jumps its own
  column; the transpose and volume follow FX1).
- Tables 80-FF belong to no instrument: TBX in a phrase or table runs one
  beside the track's notes. They have no TBL.TIC: a TIC in each FX column
  sets that column's speed.
- table "auto" picks an empty table of 80-FF that no TBX or TBL omm8 has
  seen plays, and answers its number: then put TBX with it in a phrase.
  It picks a new table at each call: to write it again (a retry after a
  timeout or STOPPED included), give the number it answered.
- The answer says what the table does: its speed, the rows each column
  loops and for how long at the tempo omm8 last saw, the chance of each
  CHA, what each RNL and RND randomizes, and the commands that change the
  whole song (the player's too).
- Each effect command written in a cell that showed another or none
  costs about 2 s on the M8: a table of six new commands takes 10 to
  15 s; values alone, and cells already right, are quick.
- Read m8_docs tables first.`,
		func(ctx context.Context, in setTableIn) (*mcp.CallToolResult, error) {
			return s.setTable(ctx, in, nil)
		})
}

// setTableIn is m8_set_table's arguments.
type setTableIn struct {
	Instrument string      `json:"instrument,omitempty" jsonschema:"Instrument number 00-7F (hex): its table. Give this or table"`
	Table      string      `json:"table,omitempty" jsonschema:"Table number 00-FF (hex): 00-7F are the instruments' tables, 80-FF belong to no instrument (TBX plays them). \"auto\" picks an empty one of 80-FF that no TBX or TBL omm8 has seen plays, a new one at each call. Give this or instrument"`
	Rows       []TableStep `json:"rows"`
	Tic        *string     `json:"tic,omitempty" jsonschema:"The instrument's TBL.TIC (hex); tables 80-FF have none"`
	Exact      bool        `json:"exact,omitempty" jsonschema:"Make it exactly what is given: rows and fields not given are emptied"`
	Force      bool        `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
}

// setTable is m8_set_table; extra goes into its answer.
func (s *Server) setTable(ctx context.Context, in setTableIn, extra map[string]any) (*mcp.CallToolResult, error) {
	if (in.Instrument == "") == (in.Table == "") {
		return failed("give either instrument or table"), nil
	}
	name := "table " + in.Table
	if in.Instrument != "" {
		name = "the table of instrument " + in.Instrument
	}
	if in.Table == "auto" && len(in.Rows) == 0 {
		return failed("table \"auto\" needs rows: it picks an empty table to write them in"), nil
	}
	if in.Exact && in.Rows == nil {
		return failed("exact=true without rows would empty %s: pass rows: [] to empty it on purpose", name), nil
	}
	return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
		// Every row is checked before TIC changes, so a typo writes nothing.
		rows := map[int]editor.TableRow{}
		for _, r := range in.Rows {
			f, err := fx(r.FX1, r.FX2, r.FX3)
			if err != nil {
				return nil, err
			}
			row := must(rowArg(r.Row, "row"))
			if _, dup := rows[row]; dup {
				return nil, fmt.Errorf("row %X is given twice", row)
			}
			rows[row] = editor.TableRow{Transpose: r.Transpose, Volume: r.Volume, FX: f}
		}
		if err := editor.CheckTableRows(rows); err != nil {
			return nil, err
		}
		var n int
		var picked string
		switch {
		case in.Instrument != "":
			n = must(s.instrumentArg(in.Instrument, "instrument"))
		case in.Table == "auto":
			if in.Tic != nil {
				return nil, fmt.Errorf("tables 80-FF have no TBL.TIC: put a TIC command in a row to set the speed")
			}
			var err error
			if n, picked, err = ed.FreeTable(); err != nil {
				return nil, err
			}
		default:
			n = must(hexArg(in.Table, "table"))
		}
		if in.Tic != nil && !ed.HasInstrument(n) {
			return nil, fmt.Errorf("table %02X belongs to no instrument, so it has no TBL.TIC: put a TIC command in a row to set its speed", n)
		}
		if in.Tic != nil {
			if _, err := hexArg(*in.Tic, "tic"); err != nil {
				return nil, err
			}
			if _, err := ed.SetInstrument(n, "", map[string]string{"TBL.TIC": *in.Tic}, nil); err != nil {
				return nil, err
			}
		}
		v, err := ed.SetTable(n, rows, in.Exact)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"table": fmt.Sprintf("%02X", n)}
		maps.Copy(out, extra)
		if picked != "" {
			out["picked"] = picked
		}
		// What the table does now, worked out from its rows: no presses.
		if does, ok := ed.ExplainTable(n, v); ok {
			out["does"] = does
		} else if picked == "" && len(extra) == 0 {
			return nil, nil
		}
		return out, nil
	}))
}

// songGap warns that song rows holding chains never play when the song
// plays from its top: rows that are empty on every track stand between
// them and the rows above, and each track loops at its first empty cell.
// A model that counted song rows in decimal wrote its ending at rows 20
// and 21 after row 19, leaving 1A-1F empty. "" when the song has no such
// rows, or omm8 hasn't seen the rows between, or fewer than minEmpty rows
// are empty: one empty row under a section is how a song is built in
// blocks to cue (the m8-autopilot skill), which a write lets be, and
// m8_save doesn't.
func (s *Server) songGap(minEmpty int) string {
	msg, _ := s.songGapAt(minEmpty)
	return msg
}

// songGapAt is songGap, with the first of the rows that never play.
func (s *Server) songGapAt(minEmpty int) (string, int) {
	const full, empty, unknown = 1, 0, -1
	state := func(r int) int {
		st := empty
		for t := 1; t <= 8; t++ {
			switch c, ok := songflow.Chain(s.model, r, t); {
			case ok && c != "":
				return full
			case !ok:
				st = unknown
			}
		}
		return st
	}
	r := 0
	for r < songflow.Rows && state(r) != full { // the song's first row
		r++
	}
	for r < songflow.Rows && state(r) == full {
		r++
	}
	gap := r
	for r < songflow.Rows && state(r) == empty {
		r++
	}
	if gap == 0 || r-gap < minEmpty || r >= songflow.Rows || state(r) != full {
		return "", 0
	}
	first := r
	for r < songflow.Rows && state(r) == full {
		r++
	}
	return fmt.Sprintf("warning: song rows %s hold chains, but rows %s above them are empty on every track: a track loops at its "+
		"first empty cell, so the song played from its top loops over rows up to %02X and never reaches row %02X. Song rows count in "+
		"hex: %02X comes after %02X. Move those rows up against row %02X (m8_set_song), unless they are only meant to be cued "+
		"(m8_midi_cue, m8_play with song_row)",
		songflow.Span(first, r-1), songflow.Span(gap, first-1), gap-1, first, gap, gap-1, gap-1), first
}

// withSongGap adds songGap's warning to a write's answer (a warning of
// its own, or nil), when the write put chains in the rows that never
// play (rows are the song rows it wrote): rows left there earlier, such as
// parts built out of the loop to move up later, are not this write's
// matter, and warning of them at every write hid the other warnings.
func (s *Server) withSongGap(answer any, rows ...int) any {
	gap, first := s.songGapAt(2)
	if gap == "" || !slices.ContainsFunc(rows, func(r int) bool { return r >= first }) {
		return answer
	}
	if a, _ := answer.(string); a != "" {
		return a + "\n" + gap
	}
	return gap
}

// chainGap warns, after a phrase was written at chainRow of the chain in
// (songRow, track), that rows above it are empty: the M8 ends a chain at
// its first empty row, so the phrase doesn't play. Nil when they all hold
// phrases, or omm8 hasn't seen the chain.
func (s *Server) chainGap(songRow, track, chainRow int) any {
	c, ok := songflow.Chain(s.model, songRow, track)
	if !ok || chainRow == 0 {
		return nil
	}
	n, err := hexArg(c, "chain")
	if err != nil {
		return nil
	}
	g, ok := s.seenGrid("chain", n)
	if !ok {
		return nil
	}
	var gaps []int
	for r := range chainRow {
		if g[fmt.Sprintf("%X", r)]["phrase"] == "" {
			gaps = append(gaps, r)
		}
	}
	if len(gaps) == 0 {
		return nil
	}
	return fmt.Sprintf("warning: chain %s has nothing at row %s: the M8 ends a chain at its first empty row, so it plays "+
		"%d rows and the phrase at row %02X never plays. Fill row %s (m8_write_phrase there; a phrase of rests for silence)",
		c, model.Spans(gaps), gaps[0], chainRow, model.Spans(gaps))
}
