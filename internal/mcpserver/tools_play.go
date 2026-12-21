package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/editor"
	"omm8/internal/midi"
	"omm8/internal/model"
	"omm8/internal/songflow"
	"omm8/internal/turns"
)

// Playback, and MIDI: live moves that never need the cursor.

// addPlayTools adds m8_play, m8_stop and the MIDI tools.
func (s *Server) addPlayTools(ts toolset) {
	type playIn struct {
		SongRow *string `json:"song_row,omitempty" jsonschema:"Song row (hex), default 00"`
		Force   bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_play", `Play the song from song_row (hex, default 00).
- Already playing: restarts at once, out of time with the beat. To restart
  in time, cue the row with m8_midi_cue in live mode (it starts at the
  next quantize point).
- Each track plays down from that row and loops at its first empty cell.
- warnings: tracks that loop before their chains, or play other rows
  than the start row, from the song rows omm8 has seen: "track 2: loops
  at empty row 02 back to row 00, chains from row 04 not played (song
  rows); flow FX: none". Then what can change it: flow FX: the SNG and
  HOPFF found in the loop's phrases, or "flow FX not checked: phrases
  1A 1B unseen"; "unless cued" in live mode.`,
		func(ctx context.Context, in playIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				row := must(hexArg(or(in.SongRow, "00"), "song_row"))
				_, err := ed.Play(row)
				if editor.IsInterference(err) {
					return nil, err
				}
				// The song rows around row, for the warnings. A reading can miss
				// while the screen draws: read again, and never answer as if
				// checked when the start row is still unknown.
				ed.Observe()
				if _, ok := songflow.Chain(s.model, row, 1); !ok {
					ed.Observe()
				}
				warnings := playWarnings(s.model, s.profile().Firmware.Layout.Song.Tracks, row)
				if _, ok := songflow.Chain(s.model, row, 1); !ok {
					warnings = append(warnings, fmt.Sprintf("song row %02X not read: how the tracks loop was not checked (m8_read the song)", row))
				}
				switch {
				case len(warnings) == 0:
					return nil, err
				case err != nil:
					return nil, fmt.Errorf("%w; %s", err, strings.Join(warnings, "; "))
				}
				return map[string]any{"warnings": warnings}, nil
			}))
		})

	type stopIn struct {
		Force bool `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_stop", `Stop playback. Does nothing when stopped.`,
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
		Force      bool   `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_midi_map", `Map MIDI CC cc (0-119) to an instrument parameter by its on-screen label
(instrument "00", parameter "CUTOFF"), so that m8_midi_cc can then move it
without the cursor. A write: it navigates, taking turns with the user.
- CC values 0-127 cover the parameter's 00-FF.
- The mapping is saved in the song (PROJECT > MIDI MAPPINGS); the M8 keeps
  one per parameter. Mapping again is safe: an existing mapping is checked
  (the parameter moves a step and back), not changed.
- omm8 forgets its mappings when it restarts: map again to tell it which
  parameter a CC moves.`,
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
		DurationMS int  `json:"duration_ms,omitempty" jsonschema:"Length of a sweep, up to 300000 (5 min)"`
		Channel    *int `json:"channel,omitempty" jsonschema:"1-16, default 1"`
	}
	tool(ts, "m8_midi_cc", `Send MIDI CC cc = value (0-127). A mapped CC sets its parameter at once,
whatever the M8 shows: safe while the user edits.
- from_value with duration_ms (up to 5 minutes): a sweep from from_value
  to value, in the background. A new sweep on the same CC replaces it.
- What a CC omm8 didn't map since it started changes counts as the
  user's doing (the answer says so): map it again.`,
		func(ctx context.Context, in midiCCIn) (*mcp.CallToolResult, error) {
			channel := or(in.Channel, 1)
			bad := firstFailed(
				// 120-127 are channel mode messages (all notes off, reset...).
				outOfRange("cc", in.CC, 0, 119),
				outOfRange("value", in.Value, 0, 127),
				outOfRange("channel", channel, 1, 16),
				outOfRange("duration_ms", in.DurationMS, 0, maxSweepMS),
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
		SongRow   string `json:"song_row" jsonschema:"Song row 00-7F (hex)"`
		Channel   *int   `json:"channel,omitempty" jsonschema:"SONGROW CUE CH, default 11"`
		EnterLive *bool  `json:"enter_live,omitempty" jsonschema:"Enter live mode first when the M8 isn't in it (default true)"`
		Force     bool   `json:"force,omitempty" jsonschema:"Enter live mode even if the user is using the M8"`
	}
	tool(ts, "m8_midi_cue", `Cue song row song_row (00-7F) by MIDI: a note on the M8's SONGROW CUE CH
(default 11), its number the row.
- In live mode the row starts at the next quantize point (LIVE QUANTIZE,
  m8_project), and playback starts if stopped: the way to restart or
  change section in time.
- Outside live mode a cue starts or stops playback instead, so omm8 first
  enters live mode (the song view; m8_state says live), unless
  enter_live=false.`,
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
			entered := false
			if live := s.model.UI().Live; (live == nil || !*live) && (in.EnterLive == nil || *in.EnterLive) {
				no := false
				res := s.turns.Do(ctx, turns.Options{Force: in.Force, Restore: &no}, func(ed *editor.Editor) (any, error) {
					_, err := ed.EnterLive()
					return nil, err
				})
				if res.Status != turns.OK {
					return text("not cued: live mode is needed for a cue to wait for the quantize point. " + res.Text()), nil
				}
				entered = true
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
			if entered {
				return text(fmt.Sprintf("ok: entered live mode, then cued song row %02X", row)), nil
			}
			return text(fmt.Sprintf("ok: cued song row %02X", row)), nil
		})

	type midiNoteIn struct {
		Note       int  `json:"note" jsonschema:"MIDI note 0-127"`
		Velocity   *int `json:"velocity,omitempty" jsonschema:"default 100"`
		DurationMS *int `json:"duration_ms,omitempty" jsonschema:"default 300"`
		Channel    *int `json:"channel,omitempty" jsonschema:"1-16, default 1"`
	}
	tool(ts, "m8_midi_note", `Play a note through the M8's MIDI input: by default track N listens on
channel N and plays its INST# (MIDI settings). Nothing is written.`,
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
}

// midiCC sends a CC, or sweeps it in the background, stopping the sweep
// already running on that CC either way.
func (s *Server) midiCC(cc, value int, from *int, durationMS, channel int) (*mcp.CallToolResult, error) {
	out, err := s.midiOut()
	if err != nil {
		return nil, err
	}
	sweeping := from != nil && durationMS > 0
	// Stop the CC's sweep, and register the new one, under one lock: two
	// calls at once would otherwise both start a sweep, and the one left
	// out of s.ramps would run on, out of reach of later calls.
	var ctx context.Context
	var stop context.CancelFunc
	s.mu.Lock()
	if old, ok := s.ramps[cc]; ok {
		old()
		delete(s.ramps, cc)
	}
	if sweeping {
		ctx, stop = context.WithCancel(s.ctx)
		s.ramps[cc] = stop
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
	if !sweeping {
		if err := out.CC(channel, cc, value); err != nil {
			return nil, err
		}
		return text(fmt.Sprintf("ok: CC %d = %d%s", cc, value, target) + note), nil
	}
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

// midiOut is the M8's MIDI input, opened on first use. A send that fails
// (the M8 was unplugged and came back) closes the port and tries once
// more on a fresh one, so MIDI works again after a reconnect.
func (s *Server) midiOut() (midi.Out, error) {
	if _, err := s.midiPort(); err != nil {
		return nil, err
	}
	return reopening{s}, nil
}

// midiPort is the open MIDI port, opening it if there is none.
func (s *Server) midiPort() (midi.Out, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return nil, errors.New("omm8 is shutting down")
	}
	if s.midi != nil {
		return s.midi, nil
	}
	h := s.profile().Hardware
	if !h.MIDI {
		return nil, fmt.Errorf("%s has no MIDI over USB", h.Name)
	}
	out, err := s.openMIDI(h.MIDIName)
	if err != nil {
		return nil, err
	}
	s.midi = out
	return out, nil
}

// openMIDIDevice opens the MIDI device of the sound card named card.
func openMIDIDevice(card string) (midi.Out, error) {
	path, err := midi.Find(card)
	if err != nil {
		return nil, err
	}
	return midi.Open(path)
}

// dropMIDI closes out after a failed send, unless it was already replaced.
func (s *Server) dropMIDI(out midi.Out) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.midi == out {
		out.Close()
		s.midi = nil
	}
}

// reopening sends through the server's current MIDI port, reopening it
// once when a send fails. Close does nothing: the server owns the port.
type reopening struct{ s *Server }

func (r reopening) do(send func(midi.Out) error) error {
	out, err := r.s.midiPort()
	if err != nil {
		return err
	}
	if err = send(out); err == nil {
		return nil
	}
	r.s.dropMIDI(out)
	again, rerr := r.s.midiPort()
	if rerr != nil {
		return err // the first error says what went wrong
	}
	return send(again)
}

func (r reopening) CC(channel, cc, value int) error {
	return r.do(func(o midi.Out) error { return o.CC(channel, cc, value) })
}

func (r reopening) NoteOn(channel, note, velocity int) error {
	return r.do(func(o midi.Out) error { return o.NoteOn(channel, note, velocity) })
}

func (r reopening) NoteOff(channel, note int) error {
	return r.do(func(o midi.Out) error { return o.NoteOff(channel, note) })
}

func (r reopening) Close() error { return nil }

// maxNoteMS is the longest note m8_keyjazz and m8_midi_note play.
const maxNoteMS = 60_000

// maxSweepMS bounds a CC sweep: its changes count as omm8's while it
// runs, and a player's edit of that parameter would go unseen.
const maxSweepMS = 300_000

// noteOff sends off after d, or when the server closes, whichever is first.
func (s *Server) noteOff(d time.Duration, off func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteID++
	id := s.noteID
	var once sync.Once
	send := func() { once.Do(off) }
	s.noteOffs[id] = send
	time.AfterFunc(d, func() {
		s.mu.Lock()
		delete(s.noteOffs, id)
		s.mu.Unlock()
		send()
	})
}
