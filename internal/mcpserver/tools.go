package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/midi"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/reference"
	"omm8/internal/safety"
	"omm8/internal/turns"
	"omm8/internal/view"
)

// none is the input of tools without arguments.
type none struct{}

// toolset is where tools are added: the MCP server, and the handlers by
// name, which m8_batch calls.
type toolset struct {
	srv      *mcp.Server
	handlers map[string]stepHandler
}

// stepHandler runs a tool for m8_batch. check is the tool's input schema,
// which the MCP server applies to a call of its own.
type stepHandler struct {
	check func(args map[string]any) error
	run   func(ctx context.Context, args json.RawMessage) (*mcp.CallToolResult, error)
}

// tool adds a tool whose answer is text.
func tool[In any](ts toolset, name, description string, h func(context.Context, In) (*mcp.CallToolResult, error)) {
	mcp.AddTool(ts.srv, &mcp.Tool{Name: name, Description: description},
		func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			// Handlers can tell who called (Server.reader).
			ctx = context.WithValue(ctx, sessionKey{}, req.Session)
			res, err := h(ctx, in)
			return res, nil, err
		})
	// mcp.AddTool has inferred the same schema, and panicked if it can't.
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
	ts.handlers[name] = stepHandler{
		check: func(args map[string]any) error {
			if args == nil {
				args = map[string]any{}
			}
			return resolved.Validate(args)
		},
		run: func(ctx context.Context, args json.RawMessage) (*mcp.CallToolResult, error) {
			var in In
			if err := json.Unmarshal(args, &in); err != nil {
				return failed("%v", err), nil
			}
			return h(ctx, in)
		},
	}
}

// edit runs an editor action taking turns with the user, and answers with
// its status, value, receipts, the user's changes and, if needed, the screen.
func (s *Server) edit(ctx context.Context, opt turns.Options, action func(*editor.Editor) (any, error)) (*mcp.CallToolResult, error) {
	res := s.turns.Do(ctx, opt, action)
	return text(res.Text()), nil
}

// Hex arguments are parsed inside actions, so a bad one is a FAILED answer.
// must panics with a badArg to leave the action at once; guarded turns the
// panic back into the action's error.
type badArg struct{ error }

// must returns n, or ends the guarded action with err.
func must(n int, err error) int {
	if err != nil {
		panic(badArg{err})
	}
	return n
}

// guarded turns a bad argument (must) into an error.
func guarded(action func(*editor.Editor) (any, error)) func(*editor.Editor) (any, error) {
	return func(ed *editor.Editor) (v any, err error) {
		defer func() {
			if r := recover(); r != nil {
				b, ok := r.(badArg)
				if !ok {
					panic(r)
				}
				v, err = nil, b.error
			}
		}()
		return action(ed)
	}
}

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
	Row       string  `json:"row" jsonschema:"Chain row 0-F (hex)"`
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

// force is the turns option of a tool's force argument.
func force(f bool) turns.Options { return turns.Options{Force: f} }

func (s *Server) addTools(srv *mcp.Server) {
	ts := toolset{srv: srv, handlers: map[string]stepHandler{}}
	defer s.addBatch(ts) // m8_batch calls the tools added below

	// -- low level ----------------------------------------------------------------

	tool(ts, "m8_screen", "Return the current M8 screen as text, with the highlighted (cursor) cells.",
		func(ctx context.Context, _ none) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, _ *observer.Observer) error {
				c.WaitSettled(ctx, 50*time.Millisecond, 500*time.Millisecond)
				out = screen(c)
				return nil
			})
			return text(out), err
		})

	type pressIn struct {
		Chords         string `json:"chords" jsonschema:"Space-separated chords, such as 'down*4', 'shift+right', 'edit+up*2'"`
		AllowDangerous bool   `json:"allow_dangerous,omitempty" jsonschema:"Only when the user explicitly asked for that action"`
	}
	tool(ts, "m8_press", `Press buttons, then return the screen.

`+"`chords`"+` is a space-separated sequence; each item is a button or a
'+'-combination, optionally repeated with '*N' (modifiers stay held, so
'edit+up*3' raises a value 3 steps and 'edit*2' is a double tap).
Buttons: up, down, left, right, edit, option, shift, play.
Examples: 'down*4', 'shift+right', 'edit+up*2', 'edit+option' (deletes
the value under the cursor).
A trailing '~' keeps that item's modifiers held, and the screen is
returned mid-gesture: 'edit+up~' on an effect command shows the picker,
which only exists while EDIT is held. Following items are pressed with
EDIT still down ('right~', ...), even in a later call: the first item
without '~' is pressed with it down too, then everything is released
(a plain 'edit' only lets go). Letting go in a picker writes its choice.
Names are typed this way: 'edit~' on a character shows the character
picker, the arrows with '~' move in it, 'edit' writes the character.

Jumps save presses: option+up/down moves 16 rows in the song view, 16
numbers in the instrument and table views; in the chain view it opens
the chain above or below in the song, in the phrase view the phrase
above or below in the chain, and option+left/right changes the track.
Selections (song, chain, phrase, table): shift+option starts one, the
arrows extend it, option copies it and leaves, edit+option cuts it (the
cells empty, nothing moves up), shift+edit pastes at the cursor. In the
song view the paste inserts: the rows below move down. To copy or insert
song rows, m8_song_rows does it in one call, checked. More keys:
m8_docs topic 'shortcuts'.

Unlike the writes, m8_press doesn't wait for the user to leave the
buttons alone: read the screen (m8_state) right before.

Any chord with EDIT (counting EDIT held from an earlier call) is refused
on PROJECT > NEW/LOAD/SAVE/USB-DRIVE/SETTINGS/CLEAR UNUSED/RENDER/BUNDLE,
on a confirmation prompt (except a lone EDIT on its cancel button), and
on views omm8 doesn't know, such as file browsers and system settings.
edit+option, and a lone EDIT repeated ('edit*2'), are allowed on song,
chain, phrase and table views only (and edit+option on a name, where it
deletes a character: shorten a name from its end). A chord refused in a picker keeps
EDIT held, so the picker stays open. Set allow_dangerous only when the
user explicitly asked for that action.`,
		func(ctx context.Context, in pressIn) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				end := c.BeginAction()
				defer end()
				// Changes are omm8's while it presses, and a moment after,
				// whatever way the call ends.
				s.model.RawPresses(60 * time.Second)
				defer s.model.RawPresses(300 * time.Millisecond)
				status := ""
				err := safety.Press(ctx, c, in.Chords, in.AllowDangerous)
				var refused *safety.Error
				switch {
				case errors.As(err, &refused):
					status = "REFUSED: " + err.Error() + "\n"
				case err != nil:
					return err
				}
				c.WaitSettled(ctx, 80*time.Millisecond, time.Second)
				// Record where the presses led while they are still omm8's:
				// the observer may only get to it after its grace, and
				// would take the move for the user's.
				obs.ObserveNow()
				out = status + screen(c)
				return nil
			})
			return text(out), err
		})

	type keyjazzIn struct {
		Note       int  `json:"note" jsonschema:"MIDI note 0-127"`
		Velocity   *int `json:"velocity,omitempty" jsonschema:"0-127, default 100"`
		DurationMS *int `json:"duration_ms,omitempty" jsonschema:"default 300"`
	}
	tool(ts, "m8_keyjazz", `Audition a note (0-127) on the current instrument for `+"`duration_ms`"+`.
Nothing is written to the song. Refused while the M8 shows a phrase with
the cursor on its note column: the M8 writes keyjazz notes there.`,
		func(ctx context.Context, in keyjazzIn) (*mcp.CallToolResult, error) {
			velocity, duration := or(in.Velocity, 100), or(in.DurationMS, 300)
			bad := firstFailed(
				outOfRange("note", in.Note, 0, 127),
				outOfRange("velocity", velocity, 0, 127),
				outOfRange("duration_ms", duration, 0, maxNoteMS),
			)
			if bad != nil {
				return bad, nil
			}
			var refused string
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				fw := c.Profile().Firmware
				if err := safety.Keyjazz(c, &fw); err != nil {
					refused = "REFUSED: " + err.Error()
					return nil
				}
				obs.ObserveNow()
				before := s.model.UI()
				if err := c.Keyjazz(uint8(in.Note), uint8(velocity)); err != nil {
					return err
				}
				select {
				case <-time.After(time.Duration(duration) * time.Millisecond):
				case <-ctx.Done():
				}
				if err := c.KeyjazzOff(); err != nil {
					return err
				}
				// The note stays in the track display: held, not playing.
				c.WaitSettled(context.WithoutCancel(ctx), 50*time.Millisecond, 300*time.Millisecond)
				obs.ObserveNow()
				s.model.HoldNotes(before)
				return nil
			})
			if refused != "" {
				return text(refused), err
			}
			return text("ok"), err
		})

	tool(ts, "m8_redraw", "Ask the M8 to redraw the whole screen (use if the text looks stale).",
		func(ctx context.Context, _ none) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, _ *observer.Observer) error {
				if err := c.Redraw(ctx); err != nil {
					return err
				}
				c.WaitSettled(ctx, 150*time.Millisecond, 2*time.Second)
				out = screen(c)
				return nil
			})
			return text(out), err
		})

	// -- writes ---------------------------------------------------------------------

	type writePhraseIn struct {
		Track       int          `json:"track" jsonschema:"Track 1-8"`
		SongRow     string       `json:"song_row" jsonschema:"Song row 00-FF (hex)"`
		ChainRow    string       `json:"chain_row" jsonschema:"Chain row 0-F (hex)"`
		Steps       []PhraseStep `json:"steps"`
		AllowShared bool         `json:"allow_shared,omitempty"`
		Force       bool         `json:"force,omitempty"`
	}
	tool(ts, "m8_write_phrase", `Write notes into the phrase played by `+"`track`"+` (1-8) at song row `+"`song_row`"+`
(hex 00-FF), chain row `+"`chain_row`"+` (hex 0-F). A missing chain or phrase is
created (new unused numbers). While the song plays, a new chain is built
out of the way and put in its song cell once its phrase is written, so the
track never plays it empty; if the write fails, it is taken back out of the
song (when the user stepped in, the answer says where it was left). A
chain shorter than the others of its song row still makes its track run
ahead: write its other rows before the song reaches it, or restart
playback. Only the given fields of the given steps change. A phrase used elsewhere (title mark) is refused unless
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
		Force    bool    `json:"force,omitempty"`
	}
	tool(ts, "m8_goto", `Go to a view: 'song', 'chain', 'phrase', 'instrument' or 'table'.
With song_row + track (and chain_row for phrase), first puts the song
cursor there and follows the chain (and phrase) in it. Never creates
anything: an empty cell is an error (m8_write_phrase creates).`,
		func(ctx context.Context, in gotoIn) (*mcp.CallToolResult, error) {
			opt := turns.Options{Force: in.Force, Restore: new(bool), ShowScreen: true}
			return s.edit(ctx, opt, guarded(func(ed *editor.Editor) (any, error) {
				if in.SongRow != nil && in.Track != nil {
					row, track := must(hexArg(*in.SongRow, "song_row")), must(trackArg(*in.Track))
					var chainRow *int
					if in.View == "phrase" {
						chainRow = new(must(rowArg(or(in.ChainRow, "0"), "chain_row")))
					}
					_, err := ed.OpenExisting(row, track, chainRow)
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
		Force  bool              `json:"force,omitempty"`
	}
	tool(ts, "m8_instrument", `Set up instrument `+"`number`"+` (hex 00-7F): optionally its TYPE (e.g.
WAVSYNTH, MACROSYN, SAMPLER, FMSYNTH, HYPERSYN, MIDIOUT, EXTERNAL; the
type changes which parameters exist), then parameters by their on-screen
label, e.g. {"CUTOFF": "60", "RES": "40", "SHAPE": "05", "FILTER": "01"}.
Hex values are set exactly; named values (ON/OFF, types) are stepped until
the screen shows them (spaces and punctuation don't count: LOW-PASS is
01LOWPASS), and are set before the hex values. A named value that isn't in
its list fails the call, and the parameters it had set are put back (a
TYPE it changed stays). NAME is text, and parameters of several cells
side by side (an FM synth's RATIO and LEV/FB, one per operator) can't be
set by label yet: both are refused before anything is written.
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
		Force  bool              `json:"force,omitempty"`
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
		Force    bool              `json:"force,omitempty"`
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
		Force     bool    `json:"force,omitempty"`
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
				saved, err := ed.Save(or(in.Directory, "/SONGS"), in.Overwrite)
				if err != nil {
					return nil, err
				}
				return saved, nil
			})
		})

	type setSongIn struct {
		Cells []SongCell `json:"cells"`
		Force bool       `json:"force,omitempty"`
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
					cells[editor.SongCell{Row: must(hexArg(c.Row, "row")), Track: must(trackArg(c.Track))}] = chain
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
		Force  bool    `json:"force,omitempty"`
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
		Exact       bool        `json:"exact,omitempty"`
		AllowShared bool        `json:"allow_shared,omitempty"`
		Force       bool        `json:"force,omitempty"`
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
					n := must(rowArg(r.Row, "row"))
					if _, dup := rows[n]; dup {
						return nil, fmt.Errorf("row %X is given twice", n)
					}
					rows[n] = editor.ChainRow{Phrase: r.Phrase, Transpose: r.Transpose}
				}
				_, err := ed.SetChain(must(hexArg(in.Chain, "chain")), rows, in.Exact, in.AllowShared)
				return nil, err
			}))
		})

	type setPhraseIn struct {
		Phrase      string       `json:"phrase" jsonschema:"Phrase number (hex)"`
		Steps       []PhraseStep `json:"steps"`
		Exact       bool         `json:"exact,omitempty"`
		AllowShared bool         `json:"allow_shared,omitempty"`
		Force       bool         `json:"force,omitempty"`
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
		Exact      bool        `json:"exact,omitempty"`
		Force      bool        `json:"force,omitempty"`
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

	// -- reads -----------------------------------------------------------------------

	type readIn struct {
		What     string  `json:"what" jsonschema:"song, chain, phrase, table or instrument"`
		Number   *string `json:"number,omitempty" jsonschema:"Chain, phrase, table or instrument number (hex)"`
		FirstRow *string `json:"first_row,omitempty" jsonschema:"First song row (hex), default 00"`
		Rows     *int    `json:"rows,omitempty" jsonschema:"Song rows to read, default 16"`
		SongRow  *string `json:"song_row,omitempty" jsonschema:"Instead of number, for a chain or phrase: the song row (hex) of its cell"`
		Track    *int    `json:"track,omitempty" jsonschema:"With song_row: the track 1-8"`
		ChainRow *string `json:"chain_row,omitempty" jsonschema:"With song_row, for a phrase: the chain row 0-F (hex), default 0"`
		Lengths  bool    `json:"lengths,omitempty" jsonschema:"For the song: also the length in rows of each chain, and the song rows whose chains differ in length"`
		Refresh  bool    `json:"refresh,omitempty" jsonschema:"Always visit the screen"`
		Force    bool    `json:"force,omitempty"`
	}
	tool(ts, "m8_read", `Read part of the project as JSON: what = 'song' (rows first_row..
+rows: {row: {track: chain}}), 'chain', 'phrase', 'table' (non-empty rows)
or 'instrument' (parameters, its modulators under "mods"), with `+"`number`"+` (hex). A chain or phrase
can be named by its place instead: song_row + track (+ chain_row for a
phrase) reads the one played there, and its number comes back in the
answer. lengths=true with 'song' adds chain_rows, each chain's length in
rows, and uneven_rows, the song rows whose chains differ in length
(their tracks drift apart). Answers from what omm8
has already seen when it is up to date, otherwise visits the screen (and
puts the user's cursor back). refresh=true always visits.`,
		func(ctx context.Context, in readIn) (*mcp.CallToolResult, error) {
			what := strings.ToLower(strings.TrimSpace(in.What))
			grid := what == "chain" || what == "phrase" || what == "table"
			at := in.SongRow != nil || in.Track != nil || in.ChainRow != nil
			switch {
			case at && what != "chain" && what != "phrase":
				return failed("song_row, track and chain_row name a chain or phrase only"), nil
			case at && in.Number != nil:
				return failed("give a number, or song_row and track: not both"), nil
			case at && (in.SongRow == nil || in.Track == nil):
				return failed("song_row and track go together"), nil
			case at && what == "chain" && in.ChainRow != nil:
				return failed("chain_row names a phrase: read what=phrase"), nil
			case at:
				return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
					row, track := must(hexArg(*in.SongRow, "song_row")), must(trackArg(*in.Track))
					var chainRow *int
					if what == "phrase" {
						chainRow = new(must(rowArg(or(in.ChainRow, "0"), "chain_row")))
					}
					return ed.ReadGridAt(row, track, chainRow)
				}))
			case (grid || what == "instrument") && in.Number == nil:
				return failed("a number is needed (or, for a chain or phrase, song_row and track)"), nil
			}
			n := 0
			if in.Number != nil {
				arg := hexArg
				if what == "instrument" {
					arg = instrumentArg // 00-7F
				}
				var err error
				if n, err = arg(*in.Number, "number"); err != nil {
					return failed("%v", err), nil
				}
			}
			if what == "song" {
				if bad := outOfRange("rows", or(in.Rows, 16), 1, 256); bad != nil {
					return bad, nil
				}
				if _, err := hexArg(or(in.FirstRow, "00"), "first_row"); err != nil {
					return failed("%v", err), nil
				}
			}
			if !in.Refresh && grid {
				if known, ok := s.model.Grid(what, n); ok && !known.Stale && len(known.Rows) == 16 {
					b, _ := turns.JSON(map[string]any{"source": "seen", "rows": s.seenRows(what, known)}, " ")
					return text(string(b)), nil
				}
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				switch what {
				case "song":
					first := must(hexArg(or(in.FirstRow, "00"), "first_row"))
					rows, err := ed.ReadSong(first, or(in.Rows, 16))
					out := map[string]map[int]string{}
					for r, t := range rows {
						out[fmt.Sprintf("%02X", r)] = t
					}
					if err != nil || !in.Lengths {
						return out, err
					}
					return s.chainLengths(ed, rows, out)
				case "instrument":
					return ed.ReadInstrument(n)
				}
				return ed.ReadGrid(what, n)
			}))
		})

	tool(ts, "m8_state", `What omm8 knows right now, without pressing anything: the M8's view and
cursor, what plays (playing_tracks; on the song view song_play_rows, the
song row each playing track is on, when on screen; on a chain, phrase or
table view play_row, its playing row; track_notes, the track display:
a keyjazz note stays shown there after it ends, until playback starts or
stops; playing leaves out such a note m8_keyjazz played, but a note the
user auditioned, with no playing_tracks or play_row, reads as playing),
an open prompt, whether the user is using the M8,
the cells the user changed since the last m8_state call (one change per
cell, from its first value to its last; the latest 40, older_changes
counts the others), how many cells omm8 changed (omm8_changes: its
answers listed them), what omm8 has seen (known: numbers by kind),
m8_batch's background batches (running, and the last to end, with the
answer of a batch that did not succeed: its status and the steps that
failed), and with serve --ui, the web
UI's address (ui), or why it isn't served (its port held elsewhere: omm8
tries it again every 5 s), as JSON. Call it to follow what
the user does.`,
		func(ctx context.Context, _ none) (*mcp.CallToolResult, error) {
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				c.WaitContentQuiet(ctx, 50*time.Millisecond, 500*time.Millisecond)
				obs.ObserveNow()
				return nil
			})
			if err != nil {
				return nil, err
			}
			return text(s.state(s.reader(ctx))), nil
		})

	// -- playback --------------------------------------------------------------------

	type playIn struct {
		SongRow *string `json:"song_row,omitempty" jsonschema:"Song row (hex), default 00"`
		Force   bool    `json:"force,omitempty"`
	}
	tool(ts, "m8_play", "Play the song from `song_row` (hex). Restarts if already playing, at once, out of time with the beat: "+
		"to restart in time, cue the row with m8_midi_cue in live mode, which starts it at the next quantize point.",
		func(ctx context.Context, in playIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				_, err := ed.Play(must(hexArg(or(in.SongRow, "00"), "song_row")))
				return nil, err
			}))
		})

	type stopIn struct {
		Force bool `json:"force,omitempty"`
	}
	tool(ts, "m8_stop", "Stop playback (does nothing if stopped).",
		func(ctx context.Context, in stopIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				_, err := ed.Stop()
				return nil, err
			})
		})

	// -- MIDI ------------------------------------------------------------------------

	type midiMapIn struct {
		CC         int    `json:"cc" jsonschema:"CC 0-119"`
		Instrument string `json:"instrument" jsonschema:"Instrument number (hex)"`
		Parameter  string `json:"parameter" jsonschema:"On-screen label, such as CUTOFF"`
		Force      bool   `json:"force,omitempty"`
	}
	tool(ts, "m8_midi_map", `Map MIDI CC `+"`cc`"+` (0-119) to an instrument parameter by its on-screen label
(e.g. instrument '00', parameter 'CUTOFF'), so that m8_midi_cc can then set
it without moving the cursor. Setup step: it navigates (taking turns with
the user). The mapping is stored in the song; the M8 lists mappings in
PROJECT > MIDI MAPPINGS. CC values 0-127 cover the parameter's 00-FF.
Mapping again is safe: the M8 keeps one mapping per parameter, and an
existing one is checked (the parameter moves a step and back). omm8
forgets its mappings when it restarts: map again to tell it.`,
		func(ctx context.Context, in midiMapIn) (*mcp.CallToolResult, error) {
			if bad := outOfRange("cc", in.CC, 0, 119); bad != nil {
				return bad, nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				n := must(instrumentArg(in.Instrument, "instrument"))
				out, err := s.midiOut()
				if err != nil {
					return nil, err
				}
				label := strings.ToUpper(strings.TrimSpace(in.Parameter))
				msg, err := ed.MIDIMap(out, n, label, in.CC, 1)
				if err != nil {
					return nil, err
				}
				s.mu.Lock()
				s.midiMaps[in.CC] = model.InstrumentKey(n, label)
				s.mu.Unlock()
				return msg, nil
			}))
		})

	type midiCCIn struct {
		CC         int  `json:"cc" jsonschema:"CC 0-119"`
		Value      int  `json:"value" jsonschema:"0-127"`
		FromValue  *int `json:"from_value,omitempty" jsonschema:"Start of a sweep"`
		DurationMS int  `json:"duration_ms,omitempty" jsonschema:"Length of a sweep"`
		Channel    *int `json:"channel,omitempty" jsonschema:"1-16, default 1"`
	}
	tool(ts, "m8_midi_cc", `Send MIDI CC `+"`cc` = `value`"+` (0-127) to the M8. A mapped CC sets its
parameter instantly, whatever view the M8 shows: safe while the user edits.
With from_value and duration_ms: a sweep from from_value to value, run in
the background (a new sweep on the same CC replaces it).`,
		func(ctx context.Context, in midiCCIn) (*mcp.CallToolResult, error) {
			channel := or(in.Channel, 1)
			bad := firstFailed(
				// 120-127 are channel mode messages (all notes off, reset...).
				outOfRange("cc", in.CC, 0, 119),
				outOfRange("value", in.Value, 0, 127),
				outOfRange("channel", channel, 1, 16),
			)
			if bad == nil && in.FromValue != nil {
				bad = outOfRange("from_value", *in.FromValue, 0, 127)
			}
			if bad != nil {
				return bad, nil
			}
			return s.midiCC(in.CC, in.Value, in.FromValue, in.DurationMS, channel)
		})

	type midiCueIn struct {
		SongRow string `json:"song_row" jsonschema:"Song row 00-7F (hex)"`
		Channel *int   `json:"channel,omitempty" jsonschema:"SONGROW CUE CH, default 11"`
	}
	tool(ts, "m8_midi_cue", `Cue a song row by MIDI (note number = row; the M8's SONGROW CUE CH,
11 by default). In live mode the row starts at the next quantize point
(LIVE QUANTIZ in the project view); this also starts playback. Use in live
mode (m8_press 'shift+left' in the song view toggles it).`,
		func(ctx context.Context, in midiCueIn) (*mcp.CallToolResult, error) {
			row, err := hexArg(in.SongRow, "song_row")
			if err != nil {
				return failed("%v", err), nil
			}
			if row > 127 {
				return failed("MIDI notes reach song rows 00-7F"), nil
			}
			ch := or(in.Channel, 11)
			if bad := outOfRange("channel", ch, 1, 16); bad != nil {
				return bad, nil
			}
			out, err := s.midiOut()
			if err != nil {
				return nil, err
			}
			if err := out.NoteOn(ch, row, 100); err != nil {
				return nil, err
			}
			select { // a short note is enough to cue
			case <-time.After(30 * time.Millisecond):
			case <-ctx.Done():
			}
			if err := out.NoteOff(ch, row); err != nil {
				return nil, err
			}
			return text(fmt.Sprintf("ok: cued song row %02X", row)), nil
		})

	type midiNoteIn struct {
		Note       int  `json:"note" jsonschema:"MIDI note 0-127"`
		Velocity   *int `json:"velocity,omitempty" jsonschema:"default 100"`
		DurationMS *int `json:"duration_ms,omitempty" jsonschema:"default 300"`
		Channel    *int `json:"channel,omitempty" jsonschema:"1-16, default 1"`
	}
	tool(ts, "m8_midi_note", `Play a note through the M8's track MIDI input (MIDI settings: track N
listens on channel N by default, with its INST#). Nothing is written.`,
		func(ctx context.Context, in midiNoteIn) (*mcp.CallToolResult, error) {
			ch, velocity, duration := or(in.Channel, 1), or(in.Velocity, 100), or(in.DurationMS, 300)
			bad := firstFailed(
				outOfRange("note", in.Note, 0, 127),
				outOfRange("velocity", velocity, 0, 127),
				outOfRange("channel", ch, 1, 16),
				outOfRange("duration_ms", duration, 0, maxNoteMS),
			)
			if bad != nil {
				return bad, nil
			}
			out, err := s.midiOut()
			if err != nil {
				return nil, err
			}
			if err := out.NoteOn(ch, in.Note, velocity); err != nil {
				return nil, err
			}
			s.noteOff(time.Duration(duration)*time.Millisecond, func() { out.NoteOff(ch, in.Note) })
			return text("ok"), nil
		})

	type docsIn struct {
		Topic string `json:"topic,omitempty" jsonschema:"Topic; none lists them"`
	}
	tool(ts, "m8_docs", `M8 reference, from the official manual. Without a topic: the list of
topics. Topics include overview, effects, instruments, modulation,
tables, shortcuts, live-performance. Read 'tables' before using tables.`,
		func(ctx context.Context, in docsIn) (*mcp.CallToolResult, error) {
			topics := strings.Join(reference.Topics(), ", ")
			if in.Topic == "" {
				return text("Topics: " + topics), nil
			}
			t, ok := reference.Topic(in.Topic)
			if !ok {
				return text(fmt.Sprintf("Unknown topic %s. Topics: %s", quote(in.Topic), topics)), nil
			}
			return text(t), nil
		})
}

// seenRows is a grid the model knows, as m8_read gives it.
func (s *Server) seenRows(kind string, g model.GridSnapshot) map[string]map[string]string {
	cols := s.columns(kind)
	var rows []view.Row
	for r := range 16 {
		cells := map[string]string{}
		for _, c := range cols {
			v := g.Rows[r][c]
			if v == "" {
				v = "--"
			}
			cells[c] = v
		}
		rows = append(rows, view.Row{Row: r, Cells: cells})
	}
	return editor.GridRows(cols, rows)
}

// state is m8_state's answer, with the changes since reader's last call.
func (s *Server) state(reader string) string {
	now := time.Now()
	ui := s.model.UI()
	changes, older, ours := changeReport(s.model.ChangesSince(reader), now)
	var number any
	if ui.Number != nil {
		number = fmt.Sprintf("%02X", *ui.Number)
	}
	active, what := s.model.UserActive()
	var ago, last any
	if !active.IsZero() {
		ago = math.Round(now.Sub(active).Seconds()*10) / 10
	}
	if what != "" {
		last = what
	}
	var message any
	if ui.Message != "" {
		message = ui.Message
	}
	isPlaying, playing := playback(ui)
	// The CCs omm8 mapped, or null when there are none.
	s.mu.Lock()
	var maps map[string]string
	for cc, k := range s.midiMaps {
		if maps == nil {
			maps = map[string]string{}
		}
		maps[fmt.Sprint(cc)] = k.Name()
	}
	s.mu.Unlock()
	state := map[string]any{
		"view": ui.Kind, "number": number,
		"cursor":            map[string]any{"row": ui.CursorRow, "column": ui.CursorColumn, "text": ui.CursorText},
		"playing":           isPlaying,
		"playing_tracks":    playing,
		"play_row":          ui.PlayRow,
		"song_play_rows":    songPlayRows(ui.SongPlayRows),
		"track_notes":       ui.NowPlaying,
		"prompt":            ui.Prompt,
		"message":           message,
		"user_active_s_ago": ago,
		"user_last_action":  last,
		"changes":           changes,
		"older_changes":     older,
		"omm8_changes":      ours,
		"known":             knownReport(s.model.Known()),
		"midi_maps":         maps,
		"batches":           s.bat.report(now),
	}
	if u := s.uiStatus.Load(); u != nil { // only with --ui
		state["ui"] = *u
	}
	return compactJSON(state)
}

// playback is m8_state's playing and playing_tracks. A prompt covers the
// track display, which is how playback shows: then whether the song plays is
// unknown (null), not false.
func playback(ui model.UI) (playing, tracks any) {
	if ui.Prompt != nil {
		return nil, nil
	}
	if len(ui.Playing) > 0 {
		tracks = ui.Playing
	}
	return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0, tracks
}

// midiCC sends a CC, or sweeps it in the background.
func (s *Server) midiCC(cc, value int, from *int, durationMS, channel int) (*mcp.CallToolResult, error) {
	out, err := s.midiOut()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if stop, ok := s.ramps[cc]; ok {
		stop()
		delete(s.ramps, cc)
	}
	key, mapped := s.midiMaps[cc]
	s.mu.Unlock()
	target, note := "", ""
	if mapped { // what the CC changes on screen is omm8's doing
		s.model.ExpectFor(key, time.Duration(max(durationMS, 0))*time.Millisecond+time.Second)
		target = " (" + key.Name() + ")"
	} else {
		// omm8 keeps its mappings in memory only: after a restart, a CC
		// mapped in the song still works, but omm8 can't tell what it moves.
		note = fmt.Sprintf("\nnote: omm8 did not map CC %d since it started, so what it changes on screen counts as the user's. "+
			"If it is mapped, m8_midi_map it again (safe: an existing mapping is checked, not changed).", cc)
	}
	if from == nil || durationMS <= 0 {
		if err := out.CC(channel, cc, value); err != nil {
			return nil, err
		}
		return text(fmt.Sprintf("ok: CC %d = %d%s", cc, value, target) + note), nil
	}
	ctx, stop := context.WithCancel(s.ctx)
	s.mu.Lock()
	s.ramps[cc] = stop
	s.mu.Unlock()
	go s.sweep(ctx, stop, out, channel, cc, *from, value, durationMS)
	return text(fmt.Sprintf("ok: sweeping CC %d%s from %d to %d over %d ms", cc, target, *from, value, durationMS) + note), nil
}

// sweep sends CC values from start to end over durationMS, in steps of at
// least 10 ms, until done or ctx ends. stop is ctx's cancel function.
func (s *Server) sweep(ctx context.Context, stop context.CancelFunc, out midi.Out, channel, cc, start, end, durationMS int) {
	defer func() {
		// Forget this sweep, unless a newer one has replaced it (which
		// cancelled ctx).
		s.mu.Lock()
		if ctx.Err() == nil {
			delete(s.ramps, cc)
		}
		s.mu.Unlock()
		stop()
	}()
	count := max(1, min(abs(end-start), durationMS/10))
	every := time.Duration(durationMS) * time.Millisecond / time.Duration(count)
	for i := 0; i <= count; i++ {
		if ctx.Err() != nil {
			return
		}
		fraction := float64(i) / float64(count)
		value := int(math.RoundToEven(float64(start) + float64(end-start)*fraction))
		if out.CC(channel, cc, value) != nil {
			return // the port closed
		}
		select {
		case <-time.After(every):
		case <-ctx.Done():
			return
		}
	}
}

// abs is the absolute value of n.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// songPlayRows writes the song row of each playing track in hex, as the
// M8 shows it: {"1": "00", "5": "01"}. null when none shows.
func songPlayRows(rows map[int]int) map[string]string {
	if len(rows) == 0 {
		return nil
	}
	out := map[string]string{}
	for t, r := range rows {
		out[fmt.Sprint(t)] = fmt.Sprintf("%02X", r)
	}
	return out
}

// chainLengths adds to a song read the length of each chain in it, in rows
// up to its first empty one, and the song rows whose chains differ in
// length: their tracks drift apart once the shorter chains repeat or move
// on. Chains seen and current are not visited.
func (s *Server) chainLengths(ed *editor.Editor, song map[int]map[int]string, rows map[string]map[int]string) (any, error) {
	length := func(g map[string]map[string]string) int {
		for r := range 16 {
			if g[fmt.Sprintf("%X", r)]["phrase"] == "" {
				return r
			}
		}
		return 16
	}
	lengths := map[string]int{}
	for _, tracks := range song {
		for _, c := range tracks {
			if _, done := lengths[c]; done {
				continue
			}
			n, err := hexArg(c, "chain")
			if err != nil {
				continue
			}
			if known, ok := s.model.Grid("chain", n); ok && !known.Stale && len(known.Rows) == 16 {
				lengths[c] = length(s.seenRows("chain", known))
				continue
			}
			g, err := ed.ReadGrid("chain", n)
			if err != nil {
				return map[string]any{"rows": rows, "chain_rows": lengths}, err
			}
			lengths[c] = length(g.Rows)
		}
	}
	uneven := map[string]map[int]int{}
	for r, tracks := range song {
		per := map[int]int{}
		first := -1
		differ := false
		for t, c := range tracks {
			per[t] = lengths[c]
			if first >= 0 && lengths[c] != first {
				differ = true
			}
			first = lengths[c]
		}
		if differ {
			uneven[fmt.Sprintf("%02X", r)] = per
		}
	}
	return map[string]any{"rows": rows, "chain_rows": lengths, "uneven_rows": uneven}, nil
}
