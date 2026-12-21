package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/editor"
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

// addWriteTools adds m8_write_phrase, m8_goto, m8_instrument, m8_mixer,
// m8_project, m8_save, m8_set_song, m8_song_rows, m8_set_chain,
// m8_set_phrase and m8_set_table.
func (s *Server) addWriteTools(ts toolset) {
	type writePhraseIn struct {
		Track       int          `json:"track" jsonschema:"Track 1-8"`
		SongRow     string       `json:"song_row" jsonschema:"Song row 00-FF (hex)"`
		ChainRow    string       `json:"chain_row" jsonschema:"Chain row 0-F (hex)"`
		Steps       []PhraseStep `json:"steps"`
		AllowShared bool         `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool         `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_write_phrase", `Write notes into the phrase played by `+"`track`"+` (1-8) at song row `+"`song_row`"+`
(hex 00-FF), chain row `+"`chain_row`"+` (hex 0-F). A missing chain or phrase is
created (new unused numbers). While the song plays, a new chain is built
out of the way and put in its song cell once its phrase is written, so the
track never plays it empty; if the write fails, it is taken back out of the
song (when the user stepped in, the answer says where it was left). A
chain shorter than the others of its song row still makes its track run
ahead: write its other rows before the song reaches it, or restart
playback. An empty song cell above song_row on the track is a loop point:
playback from above it never reaches this chain. Only the given fields of the given steps change. A phrase used elsewhere (title mark) is refused unless
allow_shared, since the change would apply to every use. Every value is
checked on screen. Returns 'ok' and the receipts of the cells written
('FAILED: why' or 'STOPPED: ...' with the screen otherwise).`,
		func(ctx context.Context, in writePhraseIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				_, err := ed.WritePhraseAt(must(hexArg(in.SongRow, "song_row")), must(trackArg(in.Track)), must(rowArg(in.ChainRow, "chain_row")),
					steps(in.Steps), in.AllowShared)
				return nil, err
			}))
		})

	type gotoIn struct {
		View     string  `json:"view" jsonschema:"song, chain, phrase, instrument or table"`
		SongRow  *string `json:"song_row,omitempty" jsonschema:"Song row 00-FF (hex)"`
		Track    *int    `json:"track,omitempty" jsonschema:"Track 1-8"`
		ChainRow *string `json:"chain_row,omitempty" jsonschema:"Chain row 0-F (hex), for a phrase"`
		Force    bool    `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_goto", `Go to a view: 'song', 'chain', 'phrase', 'instrument' or 'table'.
With song_row + track (and chain_row for phrase), first puts the song
cursor there and follows the chain (and phrase) in it. Never creates
anything: an empty cell is an error (m8_write_phrase creates).`,
		func(ctx context.Context, in gotoIn) (*mcp.CallToolResult, error) {
			opt := turns.Options{Force: in.Force, Restore: new(bool), ShowScreen: true}
			return s.edit(ctx, opt, guarded(func(ed *editor.Editor) (any, error) {
				// Half a position is refused: going to the view alone would
				// answer ok somewhere else.
				switch {
				case (in.SongRow == nil) != (in.Track == nil):
					return nil, errors.New("song_row and track go together")
				case in.ChainRow != nil && (in.View != "phrase" || in.SongRow == nil):
					return nil, errors.New("chain_row names a phrase, with song_row and track: view 'phrase' only")
				}
				if in.SongRow != nil && in.Track != nil {
					row, track := must(hexArg(*in.SongRow, "song_row")), must(trackArg(*in.Track))
					_, err := ed.OpenExisting(row, track, phraseChainRow(in.View, in.ChainRow))
					if err != nil || in.View == "phrase" {
						return nil, err
					}
				}
				_, err := ed.GotoView(in.View)
				return nil, err
			}))
		})

	type instrumentIn struct {
		Number string            `json:"number" jsonschema:"Instrument 00-7F (hex)"`
		Type   *string           `json:"type,omitempty" jsonschema:"WAVSYNTH, MACROSYN, SAMPLER, FMSYNTH, HYPERSYN, MIDIOUT, EXTERNAL"`
		Params map[string]string `json:"params,omitempty" jsonschema:"Parameters by on-screen label, such as {\"CUTOFF\": \"60\"}"`
		Mods   map[string]string `json:"mods,omitempty" jsonschema:"Modulator parameters, such as {\"MOD1\": \"AHD ENV\", \"MOD1 DEST\": \"VOLUME\", \"MOD1 DEC\": \"C0\"}"`
		Force  bool              `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_instrument", `Set up instrument `+"`number`"+` (hex 00-7F): optionally its TYPE (e.g.
WAVSYNTH, MACROSYN, SAMPLER, FMSYNTH, HYPERSYN, MIDIOUT, EXTERNAL; the
type changes which parameters exist), then parameters by their on-screen
label, e.g. {"CUTOFF": "60", "RES": "40", "SHAPE": "05", "FILTER": "01"}.
Hex values are set exactly; named values (ON/OFF, types) are stepped until
the screen shows them (spaces and punctuation don't count: LOW-PASS is
01LOWPASS), and are set before the hex values. A named value that isn't in
its list fails the call, and the parameters it had set are put back (a
TYPE it changed stays). A parameter of several cells side by side takes
them all, as shown: CHORD "01 00 03 07 0A 00 00", LEV/FB "80/00 60/10
80/00 40/00". NAME is text, and an FM synth's RATIO has decimal parts:
both are refused before anything is written.
`+"`mods`"+` sets its modulators (the view above the instrument's), by
modulator and label: "MOD1" (its type: AHD ENV, ADSR ENV, DRUM ENV, LFO,
TRIG ENV, TRACKING), "MOD1 DEST", "MOD1 AMT", "MOD1 ATK"... as m8_read
'instrument' shows them under "mods". Every name is checked before
anything changes, except those of a modulator given another type in the
same call (an LFO has FREQ, no DEC): they are checked once it has it.
Returns 'ok', the receipts, and all parameters of the instrument as they
are now (they depend on the type), its modulators under "mods".
A new TYPE on an edited instrument makes the M8 ask LOSE CHANGES TO
INSTRUMENT?: omm8 answers OK only for an instrument it set up itself from
NONE since it connected, which the user hasn't changed (the receipt says
so); for any other it answers CANCEL and fails, changing nothing.
The M8 opens instruments only from a phrase: the song needs a chain
with a phrase in it (on a new project, write one first with
m8_write_phrase).`,
		func(ctx context.Context, in instrumentIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				n := must(instrumentArg(in.Number, "number"))
				if _, err := ed.SetInstrument(n, or(in.Type, ""), in.Params, in.Mods); err != nil {
					return nil, err
				}
				return ed.ReadInstrument(n)
			}))
		})

	type mixerIn struct {
		Params map[string]string `json:"params,omitempty" jsonschema:"Levels by name, hex 00-FF, such as {\"MIX\": \"E0\", \"TRACK 3\": \"A0\"}; none only reads"`
		Force  bool              `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_mixer", `Set levels of the mixer by name (hex 00-FF), then return every level as
it is now; without params, only read them. Names:
- OUTPUT VOL: the M8's output (above F0 is loud); MIX: the song's main mix
- TRACK 1 to TRACK 8: the track volumes
- MX, DE, RE: the chorus (ModFX), delay and reverb returns
- INPUT, USB: the audio inputs, and their sends INPUT MX, INPUT DE,
  INPUT RE, USB MX, USB DE, USB RE
- LIM: the limiter; DJF: the DJ filter (80 off, lower low-pass, higher
  high-pass); OTT: parallel compression (00-80 mixes it in)
Each level is set exactly and checked on screen; names and values are
checked before the first press, so a typo changes nothing. The mixer's
track row moves the song view's track column: it is put back. Returns
'ok', the receipts (cells 'mixer MIX'...) and the levels. To change levels
in time with the song, use the mixer FX in a phrase instead (VMV, VT1-VT8,
DJC...: m8_docs('effects')).`,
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

	type projectIn struct {
		Settings map[string]string `json:"settings,omitempty" jsonschema:"Settings by name, such as {\"TEMPO\": \"92.5\", \"SCALE\": \"01\"}; none only reads"`
		Force    bool              `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_project", `Set the project's settings by name, then return them as they are now;
without settings, only read them. Names:
- TEMPO: beats per minute, such as "120" or "92.5" (hundredths kept)
- TRANSPOSE: the whole song's transpose, hex 00-FF (01 is +1, FF is -1)
- GROOVE, SCALE, LIVE QUANTIZE: a hex number ("01"), or the name the M8
  shows after it ("C MAJOR", "CHAIN LEN")
- NAME: the song's name, which SAVE uses as its file name: up to 12
  capitals, digits, spaces and _ - + ! @ # $ % ^ & = ( ), typed with the
  character picker; it can't end with '-' or a space
Each value is set exactly and checked on screen; names and values are
checked before the first press, so a typo changes nothing. Returns 'ok',
the receipts (cells 'project TEMPO'...) and the settings, as the M8 shows
them ("TEMPO": "092.50", "SCALE": "01C MAJOR", "NAME": "LOFI90------":
'-' is an empty character).`,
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
		Directory *string `json:"directory,omitempty" jsonschema:"Default /SONGS"`
		Overwrite bool    `json:"overwrite,omitempty" jsonschema:"Save over a song of that name; only when the user asked to replace it"`
		Force     bool    `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_save", `Save the song to the M8's SD card (PROJECT > SAVE), under the project's
NAME, or under `+"`name`"+`, typed into NAME first. Only when the user asked
to save. It saves into `+"`directory`"+` (default /SONGS), which must be the
directory the M8's save browser offers. A song of that name there already
is not replaced unless `+"`overwrite`"+` is true: the M8's question is
answered CANCEL and the call fails, saving nothing. Returns 'ok' and
{"path": "/SONGS/LOFI90.m8s", "overwrote": false}, with the receipt of
NAME when it changed.`,
		func(ctx context.Context, in saveIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				if in.Name != nil {
					if _, err := ed.SetProject(map[string]string{"NAME": *in.Name}); err != nil {
						return nil, err
					}
				}
				return ed.Save(or(in.Directory, "/SONGS"), in.Overwrite)
			})
		})

	type setSongIn struct {
		Cells []SongCell `json:"cells"`
		Force bool       `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_set_song", `Put chains into song cells (or empty them). Idempotent: cells that
already hold the chain are not touched. Typing an existing chain number
reuses that chain (same phrases); use m8_write_phrase to create new ones.
Each track goes down the song on its own, and an empty cell is that
track's loop point: it jumps back to the first row after the empty cell
above. A track that is empty on the starting row is not silent: it jumps
back the same way and plays the chains above it, so a section played in
unused rows below the song plays the song's other tracks too. To rest a
track for a section, give it a chain of empty phrases (same length as
the other chains in the row), not an empty cell.`,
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
				_, err := ed.SetSong(cells)
				return nil, err
			}))
		})

	type songRowsIn struct {
		At     string  `json:"at" jsonschema:"Song row (hex) where the rows are inserted"`
		Count  int     `json:"count" jsonschema:"How many rows to insert, 1 or more"`
		From   *string `json:"from,omitempty" jsonschema:"First song row (hex) to copy, count rows from it; omit to insert empty rows"`
		Tracks string  `json:"tracks,omitempty" jsonschema:"Tracks the insert covers, like '1-8' (default), '3' or '2-4'"`
		Force  bool    `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_song_rows", `Insert song rows: copies of count rows from row `+"`from`"+`, or
count empty rows without it, at row `+"`at`"+`, in `+"`tracks`"+` (default all).
The rows from `+"`at`"+` down move down by count in those tracks, as the
M8's own paste does: duplicate a section with from=its first row and
at=the row below it, add an intro with at=00 and no from (then
m8_set_song the new rows). The source rows are read before the insert,
so a copy that overlaps them works.
All or nothing: it reads the song from the first row it touches to FF
before pressing anything, and refuses when a chain would be pushed past
row FF. A press dropped while selecting changes nothing (it says so: try
again). After the paste it checks every moved row, and if the song isn't
what the insert should give, it writes the rows back as they were and
fails. Not idempotent: each call inserts again, so check the receipts or
m8_read the song before calling it a second time. Takes a few seconds
per screen of song rows read.`,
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
		Force       bool        `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_set_chain", `Set the rows of chain `+"`chain`"+` (hex): phrase numbers and transposes.
Idempotent. exact=true makes the chain exactly `+"`rows`"+` (other rows
emptied). The chain must be in a song cell: omm8 looks where it saw it,
then reads the song rows. A chain in several song cells is refused unless
allow_shared, since the change applies to every use.`,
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
		Force       bool    `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_clone", `Copy the chain in a song cell, or the phrase on a row of that chain
(chain_row), into a new unused number, with the M8's own clone, and put
the new number in its place: a variation then needs only the cells that
differ (m8_set_chain, m8_set_phrase on the new number). deep=true clones
the chain's phrases too. Answers the new number. Not idempotent: each
call clones again. To copy into another place, put the original there
first (m8_set_song, m8_set_chain), then clone it there.`,
		func(ctx context.Context, in cloneIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				row, track := must(hexArg(in.SongRow, "song_row")), must(trackArg(in.Track))
				if in.ChainRow == nil {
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
					return map[string]string{"chain": fmt.Sprintf("%02X", n)}, nil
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
		Number string   `json:"number" jsonschema:"Groove 00-FF (hex)"`
		Ticks  []string `json:"ticks" jsonschema:"Ticks per step (hex), 1 to 16 steps, such as [\"08\",\"04\"] for a swing; 00 skips a step"`
		Force  bool     `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_groove", `Make groove `+"`number`"+` exactly `+"`ticks`"+`: ticks per step, one per
row, and the rows after them emptied (the groove loops there). The
default grooves are 06 06: 6 ticks a step, 24 per beat; ["08","04"] is a
swing at the same tempo. Idempotent. The groove view opens from a phrase,
so the song needs one. Rows are written one by one, so a groove in use
plays the half-written groove for a moment: to change the groove of a
playing song without a stumble, write an unused groove number, then
switch to it with m8_project GROOVE (it applies at once).`,
		func(ctx context.Context, in grooveIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				ticks := make([]int, len(in.Ticks))
				for i, t := range in.Ticks {
					ticks[i] = must(hexArg(t, fmt.Sprintf("ticks[%d]", i)))
				}
				_, err := ed.SetGroove(must(hexArg(in.Number, "number")), ticks)
				return nil, err
			}))
		})

	type setPhraseIn struct {
		Phrase      string       `json:"phrase" jsonschema:"Phrase number (hex)"`
		Steps       []PhraseStep `json:"steps"`
		Exact       bool         `json:"exact,omitempty" jsonschema:"Make it exactly what is given: rows and fields not given are emptied"`
		AllowShared bool         `json:"allow_shared,omitempty" jsonschema:"Edit it although it is used in several places: the change applies to every use"`
		Force       bool         `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_set_phrase", `Set the steps of phrase `+"`phrase`"+` (hex), wherever the M8 is. Idempotent:
only cells that differ are touched. exact=true makes the phrase exactly
`+"`steps`"+` (steps and fields not given are cleared). The phrase must be in a
chain of the song: omm8 looks where it saw it, then reads the song's
chains (create one with m8_write_phrase).`,
		func(ctx context.Context, in setPhraseIn) (*mcp.CallToolResult, error) {
			if in.Exact && in.Steps == nil {
				return failed("exact=true without steps would empty phrase %s: pass steps: [] to empty it on purpose", in.Phrase), nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				_, err := ed.SetPhrase(must(hexArg(in.Phrase, "phrase")), steps(in.Steps), in.Exact, in.AllowShared)
				return nil, err
			}))
		})

	type setTableIn struct {
		Instrument string      `json:"instrument" jsonschema:"Instrument number (hex)"`
		Rows       []TableStep `json:"rows"`
		Tic        *string     `json:"tic,omitempty" jsonschema:"The instrument's TBL.TIC (hex)"`
		Exact      bool        `json:"exact,omitempty" jsonschema:"Make it exactly what is given: rows and fields not given are emptied"`
		Force      bool        `json:"force,omitempty" jsonschema:"Skip waiting for the user to leave the M8 alone: only when they asked for this now"`
	}
	tool(ts, "m8_set_table", `Set the table of instrument `+"`instrument`"+` (hex): per row a transpose,
volume and up to 3 effects. Tables run alongside every note of the
instrument, one row per `+"`tic`"+` ticks (the instrument's TBL.TIC, hex; 01 is
fastest, 06 = one 16th note at the default groove) and loop at the end;
use THO00 on a row to loop back early (HOP only moves its own column).
Idempotent; exact=true empties the rows not given. Read m8_docs('tables').`,
		func(ctx context.Context, in setTableIn) (*mcp.CallToolResult, error) {
			if in.Exact && in.Rows == nil {
				return failed("exact=true without rows would empty the table of instrument %s: pass rows: [] to empty it on purpose",
					in.Instrument), nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				n := must(instrumentArg(in.Instrument, "instrument"))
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
				if in.Tic != nil {
					if _, err := hexArg(*in.Tic, "tic"); err != nil {
						return nil, err
					}
					if _, err := ed.SetInstrument(n, "", map[string]string{"TBL.TIC": *in.Tic}, nil); err != nil {
						return nil, err
					}
				}
				_, err := ed.SetTable(n, rows, in.Exact)
				return nil, err
			}))
		})
}
