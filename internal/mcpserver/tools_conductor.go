package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/conductor"
	"omm8/internal/editor"
	"omm8/internal/ui"
)

// addConductorTools adds m8_conductor.
func (s *Server) addConductorTools(ts toolset) {
	type conductorIn struct {
		Track    int               `json:"track" jsonschema:"The conductor's track 1-8: one that plays no note"`
		SongRow  string            `json:"song_row" jsonschema:"Song row 00-FF (hex) where the timeline starts; its cell on track must be empty"`
		Groove   string            `json:"groove" jsonschema:"An unused groove number (hex 01-1F): one that still holds a new project's 06 06; it becomes one step of bar_ticks, and GRV sets it on the track"`
		BarTicks int               `json:"bar_ticks,omitempty" jsonschema:"Ticks a bar, in decimal: 96 (the default) is 4 beats at 24 ticks a beat"`
		Bars     int               `json:"bars,omitempty" jsonschema:"How many bars the timeline lasts before it plays again; default: to the end of its last event's 16 bars"`
		Events   []conductor.Event `json:"events" jsonschema:"What happens when: bar (from 1) or time (m:ss), then tbx (a table, 00 stops it), volume (VMV, hex), fade {from, to, bars or over m:ss}, transpose (semitones, the whole song), fx (any command, such as SNG04) and stop (HOPFF), up to 3 commands a bar"`
		Replace  bool              `json:"replace,omitempty" jsonschema:"Rewrite the conductor omm8 last wrote at this song row and track: its phrases are emptied and written again"`
		Force    bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_conductor", `Write a conductor track from a timeline: a chain of phrases on an empty
song cell of a track that plays no note, one bar a step, whose effects
start aux tables, set and fade the main volume, transpose the song, hop or
stop at the bars or times given (m8_docs generative 2.5).
- Times (m:ss) count from the song row at the tempo omm8 last saw
  (m8_project reads it) and are rounded to bars; bars count from 1.
- groove becomes a groove of one step of bar_ticks (m8_groove), and GRV on
  the first step sets it on this track only. It must be unused: it still
  holds a new project's 06 06 (m8_read groove shows it), or it is this
  conductor's already; any other is refused before anything is written.
  It is written last, one press a tick: 96 ticks add about 5 s.
- A fade writes one VMV a bar from 'from' to 'to'. VMV and TSP change the
  whole song: the player's too.
- Without stop, the timeline plays again after its bars (or the track
  goes on to the song row below, if its cell holds a chain).
- replace=true empties and rewrites only the chain omm8 last wrote (or
  left half written) there, and only while it still looks like it: GRV of
  its groove on its first step, no notes.
- Answers the timeline, bar by bar, with its times.`,
		func(ctx context.Context, in conductorIn) (*mcp.CallToolResult, error) {
			if len(in.Events) == 0 {
				return failed("give events: what happens when"), nil
			}
			if in.BarTicks == 0 {
				in.BarTicks = 96
			}
			songRow, err := hexArg(in.SongRow, "song_row")
			if err != nil {
				return failed("%v", err), nil
			}
			track, err := trackArg(in.Track)
			if err != nil {
				return failed("%v", err), nil
			}
			groove, err := s.numberArg("groove", in.Groove, "groove")
			if err != nil {
				return failed("%v", err), nil
			}
			if groove == 0 {
				return failed("groove 00 is every track's: give an unused one"), nil
			}
			return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
				plan, err := conductor.Make(conductor.In{Events: in.Events, Bars: in.Bars, Groove: groove, BarTicks: in.BarTicks,
					TicksPerBeat: ed.TicksPerBeat(), Tempo: ed.Tempo()})
				if err != nil {
					return nil, err
				}
				song, err := ed.ReadSong(songRow, 1)
				if err != nil {
					return nil, err
				}
				last := s.conductorAt.Load()
				chain, inUse := song[songRow][track]
				n, _ := strconv.ParseUint(chain, 16, 8)
				if inUse {
					switch {
					case !in.Replace:
						return nil, fmt.Errorf("song row %02X track %d holds chain %s: the conductor writes a new chain there "+
							"(m8_set_song empties the cell; replace=true rewrites the conductor omm8 last wrote there)", songRow, track, chain)
					case last == nil || last.track != track || last.songRow != songRow || last.chain != int(n):
						return nil, fmt.Errorf("song row %02X track %d holds chain %s, which is not the conductor omm8 last wrote: "+
							"replace rewrites only that one", songRow, track, chain)
					}
				}
				// The groove is overwritten last: check it is free before
				// anything is written.
				if err := s.conductorGroove(ed, groove, in.BarTicks, last); err != nil {
					return nil, err
				}
				if inUse {
					// The record may be another song's, loaded by hand since:
					// empty only a chain that still looks like that conductor.
					why, err := looksLikeConductor(ed, int(n), last.groove)
					if err != nil {
						return nil, err
					}
					if why != "" {
						return nil, fmt.Errorf("chain %s in song row %02X track %d no longer looks like the conductor omm8 wrote "+
							"(%s): nothing was changed. m8_set_song empties the cell", chain, songRow, track, why)
					}
					if err := ed.EmptyChain(int(n)); err != nil {
						return nil, fmt.Errorf("emptying chain %s before writing it again: %w", chain, err)
					}
				}
				if err := writeConductor(ed, plan, songRow, track, groove, in.BarTicks); err != nil {
					// The cell may hold the new chain now: remember it, so
					// that replace=true can write it again.
					if song, rerr := ed.ReadSong(songRow, 1); rerr == nil {
						if c, ok := song[songRow][track]; ok {
							n, _ := strconv.ParseUint(c, 16, 8)
							s.conductorAt.Store(&conductorCell{track: track, songRow: songRow, chain: int(n), groove: groove})
							return nil, fmt.Errorf("%w; chain %s is left half written in song row %02X track %d: "+
								"m8_conductor replace=true writes it again", err, c, songRow, track)
						}
					}
					return nil, err
				}
				song, err = ed.ReadSong(songRow, 1)
				if err != nil {
					return nil, err
				}
				written, _ := strconv.ParseUint(song[songRow][track], 16, 8)
				s.conductorAt.Store(&conductorCell{track: track, songRow: songRow, chain: int(written), groove: groove})
				request := in
				request.Replace, request.Force = false, false
				raw, _ := json.Marshal(request)
				shown := &ui.Conductor{Track: track, SongRow: songRow, Chain: int(written), Request: raw, Groove: fmt.Sprintf("%02X", groove), Bars: plan.Bars}
				for _, e := range plan.Events {
					shown.Events = append(shown.Events, ui.ConductorStep{Bar: e.Bar, Time: e.Time, FX: e.FX})
				}
				s.conductor.Store(shown)
				out := map[string]any{"track": track, "song_row": fmt.Sprintf("%02X", songRow), "groove": fmt.Sprintf("%02X", groove),
					"bars": plan.Bars, "phrases": plan.Phrases, "timeline": plan.Timeline}
				var notes []string
				if ed.Tempo() == 0 {
					notes = append(notes, "no times: omm8 hasn't seen the tempo (m8_project reads it)")
				}
				all := strings.Join(plan.Timeline, " ")
				if strings.Contains(all, "VMV") || strings.Contains(all, "TSP") {
					notes = append(notes, "VMV and TSP change the whole song, the player's too")
				}
				if !slices.ContainsFunc(plan.Timeline, func(l string) bool { return strings.Contains(l, "HOPFF") }) {
					notes = append(notes, fmt.Sprintf("no stop: after bar %d the track plays the song row below, or this one again", plan.Bars))
				}
				if len(notes) > 0 {
					out["notes"] = notes
				}
				return out, nil
			})
		})
}

// conductorCell is where a conductor omm8 wrote is: its song cell, its
// chain and its groove.
type conductorCell struct{ track, songRow, chain, groove int }

// writeConductor writes the plan's phrases into the chain of the song
// cell (created when empty), then the groove: last, so that a write that
// fails leaves no groove changed for nothing.
func writeConductor(ed *editor.Editor, plan conductor.Plan, songRow, track, groove, barTicks int) error {
	for p := range plan.Phrases {
		steps := map[int]editor.Step{}
		for bar := p * conductor.Steps; bar < (p+1)*conductor.Steps; bar++ {
			fx := plan.FX[bar]
			if len(fx) == 0 {
				continue
			}
			st := editor.Step{}
			for _, f := range fx {
				c := editor.FX{Command: f[:3], Value: f[3:]}
				st.FX = append(st.FX, &c)
			}
			steps[bar%conductor.Steps] = st
		}
		if _, err := ed.WritePhraseAt(songRow, track, p, steps, false); err != nil {
			return fmt.Errorf("phrase %d of the timeline: %w", p+1, err)
		}
	}
	_, err := ed.SetGroove(groove, []int{barTicks})
	return err
}

// conductorGroove refuses a groove the conductor would overwrite while
// something else may play it: only a new project's groove, or one already
// one step (bar_ticks, or the last conductor's own), is free.
func (s *Server) conductorGroove(ed *editor.Editor, groove, barTicks int, last *conductorCell) error {
	g, err := ed.ReadGrid("groove", groove)
	if err != nil {
		return fmt.Errorf("reading groove %02X before writing it: %w", groove, err)
	}
	var ticks []string
	for r := range 16 {
		if t := g.Rows[fmt.Sprintf("%X", r)]["ticks"]; t != "" {
			ticks = append(ticks, t)
		}
	}
	steps := func(ts ...int) []string {
		var out []string
		for _, t := range ts {
			out = append(out, fmt.Sprintf("%02X", t))
		}
		return out
	}
	switch {
	case slices.Equal(ticks, steps(s.profile().Firmware.NewGroove...)), slices.Equal(ticks, steps(barTicks)),
		last != nil && last.groove == groove && len(ticks) == 1:
		return nil
	}
	return fmt.Errorf("groove %02X holds %s, not a new project's %s: something may play it, and the conductor "+
		"would overwrite it. Give a groove that still holds %[3]s (m8_read groove shows one)",
		groove, strings.Join(ticks, " "), strings.Join(steps(s.profile().Firmware.NewGroove...), " "))
}

// looksLikeConductor is why chain doesn't look like a conductor of groove
// (GRV of it on its first step, no notes), or "" when it does.
func looksLikeConductor(ed *editor.Editor, chain, groove int) (string, error) {
	c, err := ed.ReadGrid("chain", chain)
	if err != nil {
		return "", err
	}
	grv := fmt.Sprintf("GRV%02X", groove)
	if c.Rows["0"]["phrase"] == "" {
		return fmt.Sprintf("its row 0 has no phrase, so no %s", grv), nil
	}
	for r := range 16 {
		p, ok := c.Rows[fmt.Sprintf("%X", r)]["phrase"]
		if !ok {
			continue
		}
		n, _ := strconv.ParseUint(p, 16, 8)
		ph, err := ed.ReadGrid("phrase", int(n))
		if err != nil {
			return "", err
		}
		for row, cells := range ph.Rows {
			if note := cells["note"]; note != "" {
				return fmt.Sprintf("phrase %s row %s plays %s", p, row, note), nil
			}
		}
		if first := ph.Rows["0"]; r == 0 && first["fx1"] != grv && first["fx2"] != grv && first["fx3"] != grv {
			return fmt.Sprintf("phrase %s doesn't start with %s", p, grv), nil
		}
	}
	return "", nil
}
