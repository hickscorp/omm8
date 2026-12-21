package mcpserver

import (
	"context"
	"fmt"
	"slices"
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
		Groove   string            `json:"groove" jsonschema:"An unused groove number (hex), not 00: it becomes one step of bar_ticks, and GRV sets it on the track"`
		BarTicks int               `json:"bar_ticks,omitempty" jsonschema:"Ticks a bar, in decimal: 96 (the default) is 4 beats at 24 ticks a beat"`
		Bars     int               `json:"bars,omitempty" jsonschema:"How many bars the timeline lasts before it plays again; default: to the end of its last event's 16 bars"`
		Events   []conductor.Event `json:"events" jsonschema:"What happens when: bar (from 1) or time (m:ss), then tbx (a table, 00 stops it), volume (VMV, hex), fade {from, to, bars or over m:ss}, transpose (semitones, the whole song), fx (any command, such as SNG04) and stop (HOPFF), up to 3 commands a bar"`
		Force    bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_conductor", `Write a conductor track from a timeline: a chain of phrases on an empty
song cell of a track that plays no note, one bar a step, whose effects
start aux tables, set and fade the main volume, transpose the song, hop or
stop at the bars or times given (m8_docs generative 2.5).
- Times (m:ss) count from the song row at the tempo omm8 last saw
  (m8_project reads it) and are rounded to bars; bars count from 1.
- groove becomes a groove of one step of bar_ticks (m8_groove), and GRV on
  the first step sets it on this track only. Never a groove other tracks
  play (00 is every track's).
- A fade writes one VMV a bar from 'from' to 'to'. VMV and TSP change the
  whole song: the player's too.
- Without stop, the timeline plays again after its bars (or the track
  goes on to the song row below, if its cell holds a chain).
- Answers the timeline, bar by bar, with its times.`,
		func(ctx context.Context, in conductorIn) (*mcp.CallToolResult, error) {
			if len(in.Events) == 0 {
				return failed("give events: what happens when"), nil
			}
			if in.BarTicks == 0 {
				in.BarTicks = 96
			}
			return s.edit(ctx, force(in.Force), guarded(func(ed *editor.Editor) (any, error) {
				songRow := must(hexArg(in.SongRow, "song_row"))
				track := must(trackArg(in.Track))
				groove := must(hexArg(in.Groove, "groove"))
				if groove == 0 {
					return nil, fmt.Errorf("groove 00 is every track's: give an unused one")
				}
				plan, err := conductor.Make(conductor.In{Events: in.Events, Bars: in.Bars, Groove: groove, BarTicks: in.BarTicks,
					TicksPerBeat: ed.TicksPerBeat(), Tempo: ed.Tempo()})
				if err != nil {
					return nil, err
				}
				song, err := ed.ReadSong(songRow, 1)
				if err != nil {
					return nil, err
				}
				if chain, ok := song[songRow][track]; ok {
					return nil, fmt.Errorf("song row %02X track %d holds chain %s: the conductor writes a new chain there "+
						"(m8_set_song empties the cell)", songRow, track, chain)
				}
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
						return nil, fmt.Errorf("phrase %d of the timeline: %w", p+1, err)
					}
				}
				if _, err := ed.SetGroove(groove, []int{in.BarTicks}); err != nil {
					return nil, err
				}
				shown := &ui.Conductor{Track: track, SongRow: songRow, Groove: fmt.Sprintf("%02X", groove), Bars: plan.Bars}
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
			}))
		})
}
