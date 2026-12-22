package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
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
  A track empty on song_row plays the chains above it instead, from the
  first row of their block, and playback goes on; from an empty row, the
  tracks with chains above play those.
- Answers from_row, the row it started from, and warnings: tracks that
  loop before their chains, or play other rows than the start row, from
  the song rows omm8 has seen: "track 2: loops at empty row 02 back to
  row 00, chains from row 04 not played (song rows); flow FX: none".
  Then what can change it: flow FX: the SNG and HOPFF found in the
  loop's phrases, or "flow FX not checked: phrases 1A 1B unseen";
  "unless cued" in live mode.`,
		func(ctx context.Context, in playIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				row := must(hexArg(or(in.SongRow, "00"), "song_row"))
				// Live mode as before Play: the song view's live title can be
				// gone while Play reads the song.
				live := s.model.UI().Live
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
				warnings := playWarnings(s.model, s.profile().Firmware.Layout.Song.Tracks, row, live != nil && *live)
				if _, ok := songflow.Chain(s.model, row, 1); !ok {
					warnings = append(warnings, fmt.Sprintf("song row %02X not read: how the tracks loop was not checked (m8_read the song)", row))
				}
				switch {
				case err != nil && len(warnings) > 0:
					return nil, fmt.Errorf("%w; %s", err, strings.Join(warnings, "; "))
				case err != nil:
					return nil, err
				}
				// The start row, which an agent may have meant to give.
				out := map[string]any{"from_row": fmt.Sprintf("%02X", row)}
				if len(warnings) > 0 {
					out["warnings"] = warnings
				}
				return out, nil
			}))
		})

	type stopIn struct {
		Force bool `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_stop", `Stop playback. Does nothing when stopped: an m8_keyjazz note left ringing
on a stopped song rings on (PLAY would start the song); m8_play then
m8_stop ends it, the song sounding meanwhile.`,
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
		Channel    *int   `json:"channel,omitempty" jsonschema:"1-16, default 1: the song's CC MAP CHAN (PROJECT > MIDI SETTINGS), unless it is ALL"`
		Force      bool   `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_midi_map", `Map MIDI CC cc (0-119) to an instrument parameter by its on-screen label
(instrument "00", parameter "CUTOFF"), so that m8_midi_cc can then move it
without the cursor. A write: it navigates, taking turns with the user.
- CC values 0-127 cover the parameter's 00-FF.
- The M8 maps CCs on its CC MAP CHAN (PROJECT > MIDI SETTINGS): ALL, or
  one channel, then given as channel; m8_midi_cc sends on the same one
  unless given another.
- The mapping is saved in the song (PROJECT > MIDI MAPPINGS); the M8 keeps
  one per parameter. Mapping again is safe: an existing mapping is checked
  (the parameter moves a step and back), not changed.
- omm8 forgets its mappings when it restarts, reconnects, or the song may
  have changed (a load, a prompt): m8_midi_mappings reads them back.`,
		func(ctx context.Context, in midiMapIn) (*mcp.CallToolResult, error) {
			channel := or(in.Channel, 1)
			if bad := firstFailed(outOfRange("cc", in.CC, 0, 119), outOfRange("channel", channel, 1, 16)); bad != nil {
				return bad, nil
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				n := must(s.instrumentArg(in.Instrument, "instrument"))
				out, err := s.midiOut()
				if err != nil {
					return nil, err
				}
				label := strings.ToUpper(strings.TrimSpace(in.Parameter))
				msg, err := ed.MIDIMap(out, n, label, in.CC, channel)
				if err != nil {
					return nil, err
				}
				s.learnMap(ccOn{channel, in.CC}, model.InstrumentKey(n, label))
				return msg, nil
			}))
		})

	type mappingsIn struct {
		Force bool `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_midi_mappings", `Read the song's MIDI mappings (PROJECT > MIDI > MAPPINGS), by their row
in that list: each one's channel, CC, value (V, null until set), range
(min and max, hex) and destination ("I00:CUTOFF": instrument 00's CUTOFF).
Empty rows are left out. It changes nothing.
- omm8 then knows which parameter each CC moves on which channel, as if
  it had mapped them, and forgets what it knew before: m8_midi_cc reports
  their moves as its own.
- Reading pages through all 128 rows takes a few seconds.`,
		func(ctx context.Context, in mappingsIn) (*mcp.CallToolResult, error) {
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				rows, err := ed.ReadMappings()
				if err != nil {
					return nil, err
				}
				return s.mappings(rows), nil
			})
		})

	type midiCCIn struct {
		CC         int  `json:"cc" jsonschema:"CC 0-119"`
		Value      int  `json:"value" jsonschema:"0-127"`
		FromValue  *int `json:"from_value,omitempty" jsonschema:"Start of a sweep"`
		DurationMS int  `json:"duration_ms,omitempty" jsonschema:"Length of a sweep, up to 300000 (5 min)"`
		Channel    *int `json:"channel,omitempty" jsonschema:"1-16; default: the channel omm8 knows the CC is mapped on, else 1"`
	}
	tool(ts, "m8_midi_cc", `Send MIDI CC cc = value (0-127). A mapped CC sets its parameter at once,
whatever the M8 shows: safe while the user edits.
- from_value with duration_ms (up to 5 minutes): a sweep from from_value
  to value, in the background. A new sweep on the same CC and channel
  replaces it. One without the other is refused.
- channel defaults to the one the CC was mapped on (m8_midi_map,
  m8_midi_mappings); a CC omm8 knows on several channels needs one.
- What a CC omm8 doesn't know as mapped on that channel changes counts as
  the user's doing (the answer says so): m8_midi_mappings reads the song's
  mappings and tells omm8 which parameter each CC moves.`,
		func(ctx context.Context, in midiCCIn) (*mcp.CallToolResult, error) {
			bad := firstFailed(
				// 120-127 are channel mode messages (all notes off, reset...).
				outOfRange("cc", in.CC, 0, 119),
				outOfRange("value", in.Value, 0, 127),
				outOfRange("duration_ms", in.DurationMS, 0, maxSweepMS),
			)
			if bad == nil && in.Channel != nil {
				bad = outOfRange("channel", *in.Channel, 1, 16)
			}
			if bad == nil && in.FromValue != nil {
				bad = outOfRange("from_value", *in.FromValue, 0, 127)
			}
			// One without the other would send value at once, and a
			// duration_ms alone would still hide the player's edits of the
			// parameter for that long.
			if bad == nil && (in.FromValue != nil) != (in.DurationMS > 0) {
				bad = failed("a sweep needs both from_value and duration_ms; without either, value is sent at once. Nothing was sent.")
			}
			if bad != nil {
				return bad, nil
			}
			return s.midiCC(in.CC, in.Value, in.FromValue, in.DurationMS, in.Channel), nil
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
  change section in time. Until then m8_state song_cued_rows shows the
  cue, and the tracks play on where they were; then each goes down its
  column from the cued row.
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
			entered := ""
			if live := s.model.UI().Live; (live == nil || !*live) && (in.EnterLive == nil || *in.EnterLive) {
				no := false
				res := s.turns.Do(ctx, turns.Options{Force: in.Force, Restore: &no}, func(ed *editor.Editor) (any, error) {
					_, err := ed.EnterLive()
					return nil, err
				})
				if res.Status != turns.OK {
					// The status first, as in every answer: a batch reads it.
					why := strings.TrimPrefix(strings.TrimPrefix(res.Text(), res.Status), ": ")
					return text(res.Status + ": not cued (live mode is needed for a cue to wait for the quantize point): " + why), nil
				}
				entered = "entered live mode, then "
			}
			out, err := s.midiOut()
			if err != nil {
				return failed("%snot cued: %v", entered, err), nil
			}
			if err := out.NoteOn(ch, row, 100); err != nil {
				return failed("%snot cued: %v", entered, err), nil
			}
			select { // a short note is enough to cue
			case <-time.After(30 * time.Millisecond):
			case <-ctx.Done():
			}
			if err := out.NoteOff(ch, row); err != nil {
				return failed("%scued song row %02X, but its note off was not sent: %v", entered, row, err), nil
			}
			return text(fmt.Sprintf("ok: %scued song row %02X", entered, row)), nil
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
				return failed("no note: %v", err), nil
			}
			// The note shows in the track display of the channel's track (by
			// default), and for seconds after it ends: on a stopped song it
			// is no playback, and PLAY must not be pressed for it (m8_stop,
			// m8_listen's start_playback).
			if p := s.profile(); ch <= p.Firmware.Layout.Song.Tracks {
				s.model.ExpectNote(ch, time.Now().Add(time.Duration(duration)*time.Millisecond+p.Hardware.Waits.NoteShown))
			}
			if err := out.NoteOn(ch, in.Note, velocity); err != nil {
				return failed("no note: %v", err), nil
			}
			s.noteOff(time.Duration(duration)*time.Millisecond, ch, in.Note)
			return text("ok"), nil
		})
}

// ccOn is a CC on a MIDI channel (1-16): the M8 maps CCs per channel.
type ccOn struct{ channel, cc int }

// learnedMap is a parameter a CC moves, as omm8 learned it from
// m8_midi_map or m8_midi_mappings.
type learnedMap struct {
	key model.Key
	at  time.Time // when: forgotten once the model goes stale after it
}

// forgetStale forgets the mappings learned before the model last went
// stale (a reconnect, a load, a prompt): the song may have others now.
// s.mu is held; since is s.model.StaleSince(), read before taking it.
func (s *Server) forgetStale(since time.Time) {
	if s.mapsRead.Before(since) {
		s.mapsRead, s.mappedCCs = time.Time{}, nil
	}
	for on, ls := range s.midiMaps {
		ls = slices.DeleteFunc(ls, func(l learnedMap) bool { return l.at.Before(since) })
		if len(ls) == 0 {
			delete(s.midiMaps, on)
		} else {
			s.midiMaps[on] = ls
		}
	}
}

// learnMap records that on moves key. The M8 keeps one mapping per
// parameter: key moves with no other CC now.
func (s *Server) learnMap(on ccOn, key model.Key) {
	since := s.model.StaleSince()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetStale(since)
	for other, ls := range s.midiMaps {
		ls = slices.DeleteFunc(ls, func(l learnedMap) bool { return l.key == key })
		if len(ls) == 0 {
			delete(s.midiMaps, other)
		} else {
			s.midiMaps[other] = ls
		}
	}
	s.midiMaps[on] = append(s.midiMaps[on], learnedMap{key, time.Now()})
	if s.mappedCCs != nil {
		s.mappedCCs[on.cc] = true
	}
}

// mappedOn are the channels omm8 knows cc is mapped on, in order. s.mu is
// held.
func (s *Server) mappedOn(cc int) []int {
	var out []int
	for on := range s.midiMaps {
		if on.cc == cc {
			out = append(out, on.channel)
		}
	}
	slices.Sort(out)
	return out
}

// midiMapsReport is m8_state's midi_maps: by CC, what it moves and on
// which channel; nil when omm8 knows none.
func (s *Server) midiMapsReport() map[string]string {
	since := s.model.StaleSince()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetStale(since)
	var out map[string]string
	byCC := map[int][]string{}
	for on, ls := range s.midiMaps {
		for _, l := range ls {
			byCC[on.cc] = append(byCC[on.cc], fmt.Sprintf("%s (channel %d)", l.key.Name(), on.channel))
		}
	}
	for cc, names := range byCC {
		if out == nil {
			out = map[string]string{}
		}
		slices.Sort(names)
		out[fmt.Sprint(cc)] = strings.Join(names, "; ")
	}
	return out
}

// midiCC sends a CC, or sweeps it in the background, stopping the sweep
// already running on that CC and channel either way. Without a channel,
// it sends on the one the CC is mapped on.
func (s *Server) midiCC(cc, value int, from *int, durationMS int, channel *int) *mcp.CallToolResult {
	out, err := s.midiOut()
	if err != nil {
		return failed("nothing sent: %v", err)
	}
	sweeping := from != nil && durationMS > 0
	since := s.model.StaleSince()
	// Stop the CC's sweep, and register the new one, under one lock: two
	// calls at once would otherwise both start a sweep, and the one left
	// out of s.ramps would run on, out of reach of later calls.
	var ctx context.Context
	var stop context.CancelFunc
	s.mu.Lock()
	s.forgetStale(since)
	on := s.mappedOn(cc)
	ch := 1
	switch {
	case channel != nil:
		ch = *channel
	case len(on) == 1:
		ch = on[0]
	case len(on) > 1:
		s.mu.Unlock()
		return failed("CC %d is mapped on channels %s: give channel. Nothing was sent.", cc, ints(on))
	}
	key := ccOn{ch, cc}
	if old, ok := s.ramps[key]; ok {
		old.stop()
		delete(s.ramps, key)
	}
	moves := slices.Clone(s.midiMaps[key])
	// The song's mappings, when read: a CC none maps moves nothing.
	read, mapped := !s.mapsRead.IsZero(), s.mappedCCs[cc]
	var names []string
	for _, l := range moves {
		names = append(names, l.key.Name())
	}
	if sweeping {
		ctx, stop = context.WithCancel(s.ctx)
		s.ramps[key] = &sweepRun{stop: stop, from: *from, to: value, moves: strings.Join(names, ", "),
			until: time.Now().Add(time.Duration(durationMS) * time.Millisecond)}
	}
	s.mu.Unlock()
	target, note := "", ""
	switch {
	case len(moves) > 0: // what the CC changes is omm8's doing, seen now or later
		for _, l := range moves {
			s.model.Moved(l.key, time.Duration(max(durationMS, 0))*time.Millisecond, time.Second)
		}
		target = " (" + strings.Join(names, ", ") + ")"
	case len(on) > 0:
		note = fmt.Sprintf("\nnote: omm8 knows CC %d as mapped on channel %s, not %d: the M8 may ignore it there, "+
			"and what it changes on screen counts as the user's.", cc, ints(on), ch)
	case read && !mapped:
		note = fmt.Sprintf("\nnote: CC %d is not mapped in this song, as m8_midi_mappings read it: it moves nothing, "+
			"unless mapped since (m8_midi_map maps it).", cc)
	case read:
		note = fmt.Sprintf("\nnote: CC %d is mapped in this song, but not to an instrument parameter on channel %d, which omm8 would follow: "+
			"what it changes on screen counts as the user's.", cc, ch)
	default:
		// omm8 keeps the mappings in memory only: after a restart, a CC
		// mapped in the song still works, but omm8 can't tell what it moves.
		note = fmt.Sprintf("\nnote: omm8 doesn't know what CC %d moves (it forgets on a restart, a reconnect, a load or a prompt), "+
			"so what it changes on screen counts as the user's. "+
			"If it is mapped, m8_midi_mappings tells omm8 (it reads the song's mappings), or m8_midi_map it again.", cc)
	}
	if !sweeping {
		if err := out.CC(ch, cc, value); err != nil {
			return failed("nothing sent: %v", err)
		}
		return text(fmt.Sprintf("ok: CC %d = %d on channel %d%s", cc, value, ch, target) + note)
	}
	go s.sweep(ctx, stop, out, key, *from, value, durationMS)
	return text(fmt.Sprintf("ok: sweeping CC %d on channel %d%s from %d to %d over %d ms", cc, ch, target, *from, value, durationMS) + note)
}

// sweepRun is a CC sweep running in the background.
type sweepRun struct {
	stop     context.CancelFunc
	from, to int
	moves    string    // what it moves, if omm8 knows: "instrument 00 CUTOFF"
	until    time.Time // when it ends
}

// stopSweeps stops every CC sweep running (m8_batch stop=true), and says
// which, or "" when none ran.
func (s *Server) stopSweeps() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var stopped []string
	for _, on := range slices.SortedFunc(maps.Keys(s.ramps), compareCCOn) {
		s.ramps[on].stop()
		stopped = append(stopped, fmt.Sprintf("CC %d on channel %d", on.cc, on.channel))
	}
	clear(s.ramps)
	if len(stopped) == 0 {
		return ""
	}
	return "stopped the sweep of " + strings.Join(stopped, ", ")
}

// sweepsReport is m8_state's sweeps: the CC sweeps running, or nil.
func (s *Server) sweepsReport(now time.Time) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, on := range slices.SortedFunc(maps.Keys(s.ramps), compareCCOn) {
		r := s.ramps[on]
		sw := map[string]any{"cc": on.cc, "channel": on.channel, "from": r.from, "to": r.to,
			"ends_in_s": math.Round(max(r.until.Sub(now).Seconds(), 0)*10) / 10}
		if r.moves != "" {
			sw["moves"] = r.moves
		}
		out = append(out, sw)
	}
	return out
}

// compareCCOn orders by CC, then channel.
func compareCCOn(a, b ccOn) int {
	if a.cc != b.cc {
		return a.cc - b.cc
	}
	return a.channel - b.channel
}

// ints is numbers as "1, 2 and 16".
func ints(ns []int) string {
	var parts []string
	for _, n := range ns {
		parts = append(parts, strconv.Itoa(n))
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// sweep sends CC values from start to end over durationMS, in steps of at
// least 10 ms, until done or ctx ends. stop is ctx's cancel function.
func (s *Server) sweep(ctx context.Context, stop context.CancelFunc, out midi.Out, on ccOn, start, end, durationMS int) {
	defer func() {
		// Forget this sweep, unless a newer one has replaced it (which
		// cancelled ctx).
		s.mu.Lock()
		if ctx.Err() == nil {
			delete(s.ramps, on)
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
		if out.CC(on.channel, on.cc, value) != nil {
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

// mapping is a MIDI mapping as m8_midi_mappings answers it.
type mapping struct {
	Row         string `json:"row"`
	Channel     string `json:"channel"`
	CC          int    `json:"cc"`
	Value       *int   `json:"value"`
	Min         string `json:"min"`
	Max         string `json:"max"`
	Destination string `json:"destination"`
}

// mappings turns the mapping list's rows into answers, in order, and
// learns which instrument parameter each CC moves. A CC's value is hex on
// the screen; its CC and channel are decimal.
func (s *Server) mappings(rows map[string]map[string]string) map[string]any {
	out := []mapping{}
	learned, ccs := map[ccOn][]learnedMap{}, map[int]bool{}
	now := time.Now()
	for _, n := range slices.Sorted(maps.Keys(rows)) {
		r := rows[n]
		cc, err := strconv.Atoi(r["CTL"])
		if err != nil {
			continue // half drawn
		}
		mp := mapping{Row: n, Channel: r["CH"], CC: cc, Min: r["MIN"], Max: r["MAX"], Destination: r["DEST"]}
		if v, err := strconv.ParseInt(r["V"], 16, 0); err == nil {
			val := int(v)
			mp.Value = &val
		}
		out = append(out, mp)
		ccs[cc] = true
		// "I00:CUTOFF": instrument 00's CUTOFF.
		ch, err := strconv.Atoi(strings.TrimSpace(mp.Channel))
		if inst, label, ok := strings.Cut(mp.Destination, ":"); ok && err == nil && len(inst) == 3 && inst[0] == 'I' {
			if num, err := strconv.ParseInt(inst[1:], 16, 0); err == nil {
				on := ccOn{ch, cc}
				learned[on] = append(learned[on], learnedMap{model.InstrumentKey(int(num), label), now})
			}
		}
	}
	// What the song maps now: a mapping the player deleted is forgotten.
	s.mu.Lock()
	s.midiMaps, s.mapsRead, s.mappedCCs = learned, now, ccs
	s.mu.Unlock()
	return map[string]any{"mappings": out, "count": len(out)}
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

// midiPort is the open MIDI port, opening it if there is none. It opens
// outside s.mu, which m8_state and Close take.
func (s *Server) midiPort() (midi.Out, error) {
	s.mu.Lock()
	// The open port still serves while Close runs: the note-offs it waits
	// for go out on it. Close then takes it away.
	if out := s.midi; out != nil {
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	if s.closed.Load() {
		return nil, errors.New("omm8 is shutting down")
	}
	h := s.profile().Hardware
	if !h.MIDI {
		return nil, fmt.Errorf("%s has no MIDI over USB", h.Name)
	}
	out, err := s.openMIDI(h.MIDIName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed.Load():
		out.Close()
		return nil, errors.New("omm8 is shutting down")
	case s.midi != nil: // opened by another call meanwhile
		out.Close()
		return s.midi, nil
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

// maxNoteMS is the longest note m8_midi_note plays.
const maxNoteMS = 60_000

// maxKeyjazzMS is the longest note m8_keyjazz plays: it holds the M8 for
// the whole note (an action between would press buttons with a key held),
// and every other tool waits meanwhile, m8_state included.
const maxKeyjazzMS = 5_000

// maxSweepMS bounds a CC sweep: its changes count as omm8's while it
// runs, and a player's edit of that parameter would go unseen.
const maxSweepMS = 300_000

// heldNote is a note m8_midi_note started, until its note-off.
type heldNote struct{ channel, note int }

// noteOff ends the note on channel after d, or when the server closes,
// whichever is first: whichever takes it from s.noteOffs sends it.
func (s *Server) noteOff(d time.Duration, channel, note int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteID++
	id := s.noteID
	s.noteOffs[id] = heldNote{channel, note}
	time.AfterFunc(d, func() {
		s.mu.Lock()
		n, ok := s.noteOffs[id]
		delete(s.noteOffs, id)
		if ok {
			s.noteSends.Add(1) // under s.mu, so Close sees it once it has taken the rest
		}
		s.mu.Unlock()
		if !ok {
			return // Close sent it
		}
		defer s.noteSends.Done()
		reopening{s}.NoteOff(n.channel, n.note)
	})
}
