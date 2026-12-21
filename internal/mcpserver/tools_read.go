package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/editor"
	"omm8/internal/observer"
	"omm8/internal/reference"
	"omm8/internal/turns"
	"omm8/internal/view"
)

// What omm8 knows: reads of the project, m8_state and the M8 reference.

// readIn is m8_read's input.
type readIn struct {
	What       string  `json:"what" jsonschema:"song, chain, phrase, table, groove or instrument"`
	Number     *string `json:"number,omitempty" jsonschema:"Chain, phrase, table, groove or instrument number (hex)"`
	FirstRow   *string `json:"first_row,omitempty" jsonschema:"First song row (hex), default 00"`
	Rows       *int    `json:"rows,omitempty" jsonschema:"Song rows to read, default 16"`
	SongRow    *string `json:"song_row,omitempty" jsonschema:"Instead of number, for a chain or phrase: the song row (hex) of its cell"`
	Track      *int    `json:"track,omitempty" jsonschema:"With song_row: the track 1-8"`
	ChainRow   *string `json:"chain_row,omitempty" jsonschema:"With song_row, for a phrase: the chain row 0-F (hex), default 0"`
	Lengths    bool    `json:"lengths,omitempty" jsonschema:"For the song: also the length in rows of each chain, and the song rows whose chains differ in length"`
	Generative bool    `json:"generative,omitempty" jsonschema:"For the song: also where its randomness and control are: loops, chance, random commands, aux tables and who starts them, conductor tracks, grooves and commands on the whole song (reads what the rows play)"`
	Refresh    bool    `json:"refresh,omitempty" jsonschema:"Always visit the screen"`
	Force      bool    `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
}

// addReadTools adds m8_read, m8_state and m8_docs.
func (s *Server) addReadTools(ts toolset) {
	tool(ts, "m8_read", `Read part of the project as JSON.
- what=song: rows first_row on (default 00, 16 rows) as {row: {track:
  chain}}. lengths=true adds chain_rows (each chain's length in rows) and
  uneven_rows (song rows whose chains differ in length: their tracks drift
  apart).
  generative=true adds where its randomness and control are (reading what
  the rows play): loops and hops, chance, random commands, aux tables with
  who starts them and what they do, instrument tables that roll dice,
  conductor tracks (no notes), grooves, and commands on the whole song.
- what=chain, phrase, table or groove: its non-empty rows. what=instrument:
  its parameters, its modulators under "mods".
- Name it by number (hex), or a chain or phrase by its place: song_row +
  track (+ chain_row for a phrase); the answer then gives its number.
- Answers from what omm8 has seen when that is current, otherwise visits
  the screen (taking turns with the user, then putting their cursor
  back if they used the M8 in the last two minutes). refresh=true always
  visits.`,
		func(ctx context.Context, in readIn) (*mcp.CallToolResult, error) { return s.read(ctx, in) })

	tool(ts, "m8_state", `What omm8 knows now, as JSON, without pressing anything. Call it before
acting, and often while the user plays.
- view, number, cursor {row, row_hex, column, text}: on the song,
  chain, phrase, table and groove views and the lists, row_hex is the
  row in hex, as other tools take it (row is the same in decimal;
  elsewhere, the screen line); prompt (an open question)
  and message (the M8's message line).
- playing, playing_tracks; song_play_rows (song view: the row each
  playing track is on); song_cued_rows (live view: the row cued on each
  track, until it starts at the quantize point); play_row (chain, phrase or table view);
  track_notes (the track display: a keyjazz note stays shown after it
  ends, and a note the user auditions reads as playing). playing and
  track_notes are null (unknown) under a prompt and on the views without
  a track display (the EQ editors, the MIDI mappings).
- live: the M8 is in live mode (null until omm8 sees the song view).
  claimed: see m8_claim.
- user_active_s_ago, user_last_action: whether the user is using the M8.
- changes: the cells the user changed since your last m8_state, one per
  cell from its first value to its last (the latest 40; older_changes
  counts the rest). omm8_changes: how many cells omm8 was seen
  changing on screen (one written and left at once may not be: the
  receipts of its answers list every cell it wrote).
- known: the numbers omm8 has seen, by kind. midi_maps: the CCs omm8
  knows mapped, by CC, with their channel. sweeps: the m8_midi_cc sweeps
  running (m8_batch stop=true stops them).
- batches: m8_batch's background batches running, and those that ended
  since your last m8_state or wait_s (one that failed, with why).
- unplayed: chains omm8 put in the song that their track hasn't played
  since: "row 04 track 2: not played; played 00-01 x3 since" (rows seen
  in the song view), or "not observed" (no song view since). Gone once
  played or overwritten.
- ui: the web UI's address (serve --ui), or why it isn't served.
- audio (serve --audio): the last 10 s of the M8's audio: peak and RMS
  levels, clipping, silences, or why it isn't recording.
- clock (serve --clock): the M8's MIDI clock: bpm, beat_ms, bar_ms,
  running, position (bar.beat.step), or why there is none.`,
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

	type claimIn struct {
		Claimed bool `json:"claimed" jsonschema:"true when the user hands you the M8, false when they take it back"`
	}
	tool(ts, "m8_claim", `Take the M8 (claimed=true) or give it back (false), on the user's word
only: when they say they aren't using it, or that they want it back.
- While claimed, writes neither wait for the user nor put their cursor
  back: a run of writes goes faster.
- The user's first press ends the claim; the next answer says so.
  m8_state shows claimed.`,
		func(_ context.Context, in claimIn) (*mcp.CallToolResult, error) {
			s.turns.Claim(in.Claimed)
			if in.Claimed {
				return text("ok: the M8 is claimed until the user uses it or m8_claim(false)"), nil
			}
			return text("ok: writes take turns with the user again"), nil
		})

	type docsIn struct {
		Topic string `json:"topic,omitempty" jsonschema:"Topic; none lists them"`
	}
	tool(ts, "m8_docs", `The M8 reference, from its manual. Without a topic, lists the topics
(overview, effects, instruments, modulation, tables, generative,
shortcuts, live-performance). Read effects before an effect command you
are unsure of, tables before writing a table, and generative for songs
that vary as they play (random commands, chance, aux tables, a conductor
track).`,
		func(ctx context.Context, in docsIn) (*mcp.CallToolResult, error) {
			topics := strings.Join(reference.Topics(), ", ")
			if in.Topic == "" {
				return text("Topics: " + topics), nil
			}
			t, ok := reference.Topic(in.Topic)
			if !ok {
				return failed("unknown topic %s. Topics: %s", quote(in.Topic), topics), nil
			}
			return text(t), nil
		})
}

// read is m8_read. A grid omm8 has seen whole and up to date is answered
// without pressing anything (unless refresh); anything else is read on
// screen, taking turns with the user.
func (s *Server) read(ctx context.Context, in readIn) (*mcp.CallToolResult, error) {
	what := strings.ToLower(strings.TrimSpace(in.What))
	if in.SongRow != nil || in.Track != nil || in.ChainRow != nil {
		return s.readAt(ctx, what, in)
	}
	grid := what == "chain" || what == "phrase" || what == "table" || what == "groove"
	if !grid && what != "song" && what != "instrument" {
		return failed("what must be song, chain, phrase, table, groove or instrument, got %s", quote(in.What)), nil
	}
	if (grid || what == "instrument") && in.Number == nil {
		return failed("a number is needed (or, for a chain or phrase, song_row and track)"), nil
	}
	n := 0
	if in.Number != nil {
		var err error
		switch what {
		case "instrument", "table", "groove": // up to the M8's last
			n, err = s.numberArg(what, *in.Number, "number")
		default:
			n, err = hexArg(*in.Number, "number")
		}
		if err != nil {
			return failed("%v", err), nil
		}
	}
	first, rows := 0, or(in.Rows, 16)
	if what == "song" {
		if bad := outOfRange("rows", rows, 1, 256); bad != nil {
			return bad, nil
		}
		var err error
		if first, err = hexArg(or(in.FirstRow, "00"), "first_row"); err != nil {
			return failed("%v", err), nil
		}
	}
	if !in.Refresh && grid {
		if seen, ok := s.seenGrid(what, n); ok {
			out := map[string]any{"source": "seen", "rows": seen}
			known, _ := s.model.Grid(what, n)
			if known.Shared != nil {
				out["shared"] = *known.Shared
			}
			// A chain or phrase whose shared mark omm8 hasn't seen is read
			// on screen: agents check it before editing.
			if what != "chain" && what != "phrase" || known.Shared != nil {
				b, _ := turns.JSON(out, " ")
				return text("ok\n" + string(b)), nil
			}
		}
	}
	return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
		switch what {
		case "song":
			return s.readSong(ed, first, rows, in.Lengths, in.Generative)
		case "instrument":
			return ed.ReadInstrument(n)
		}
		g, err := ed.ReadGrid(what, n)
		if err != nil {
			return nil, err
		}
		return gridAnswer(what, g), nil
	})
}

// readAt is m8_read of a chain or phrase named by its place in the song:
// song_row and track, and chain_row for a phrase.
func (s *Server) readAt(ctx context.Context, what string, in readIn) (*mcp.CallToolResult, error) {
	switch {
	case what != "chain" && what != "phrase":
		return failed("song_row, track and chain_row name a chain or phrase only"), nil
	case in.Number != nil:
		return failed("give a number, or song_row and track: not both"), nil
	case in.SongRow == nil || in.Track == nil:
		return failed("song_row and track go together"), nil
	case what == "chain" && in.ChainRow != nil:
		return failed("chain_row names a phrase: read what=phrase"), nil
	}
	// Checked before the turn: a wrong argument presses nothing.
	row, err := hexArg(*in.SongRow, "song_row")
	if err != nil {
		return failed("%v", err), nil
	}
	track, err := trackArg(*in.Track)
	if err != nil {
		return failed("%v", err), nil
	}
	chainRow, err := phraseChainRow(what, in.ChainRow)
	if err != nil {
		return failed("%v", err), nil
	}
	return s.edit(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
		g, err := ed.ReadGridAt(row, track, chainRow)
		if err != nil {
			return nil, err
		}
		return gridAnswer(what, g), nil
	})
}

// readSong reads song rows on screen, keyed by hex row, with the lengths
// of their chains if asked.
func (s *Server) readSong(ed *editor.Editor, first, n int, lengths, generative bool) (any, error) {
	song, err := ed.ReadSong(first, n)
	rows := map[string]map[int]string{}
	for r, t := range song {
		rows[fmt.Sprintf("%02X", r)] = t
	}
	if err != nil || !lengths && !generative {
		return rows, err
	}
	out := map[string]any{"rows": rows}
	if lengths {
		chainRows, uneven, err := s.chainLengths(ed, song)
		if err != nil {
			return nil, err
		}
		out["chain_rows"], out["uneven_rows"] = chainRows, uneven
	}
	if generative {
		m, counts, err := s.generativeMap(ed, song)
		if err != nil {
			return nil, err
		}
		out["generative"], out["read"] = m, counts
	}
	return out, nil
}

// seenGrid is a grid as m8_read gives it, from what omm8 has seen, when
// it has seen all 16 rows and they are up to date.
func (s *Server) seenGrid(kind string, n int) (map[string]map[string]string, bool) {
	known, ok := s.model.Grid(kind, n)
	if !ok || known.Stale || len(known.Rows) != 16 {
		return nil, false
	}
	cols := s.columns(kind)
	var rows []view.Row
	for r := range 16 {
		cells := map[string]string{}
		for _, c := range cols {
			v := known.Rows[r][c]
			if v == "" {
				v = "--"
			}
			cells[c] = v
		}
		rows = append(rows, view.Row{Row: r, Cells: cells})
	}
	return editor.GridRows(cols, rows), true
}

// chainLengths is the length of each chain in a song read, in rows up to
// its first empty one, by chain number, and the song rows whose chains
// differ in length: their tracks drift apart once the shorter chains
// repeat or move on. Chains seen and up to date are not visited.
func (s *Server) chainLengths(ed *editor.Editor, song map[int]map[int]string) (lengths map[string]int, uneven map[string]map[int]int, err error) {
	length := func(g map[string]map[string]string) int {
		for r := range 16 {
			if g[fmt.Sprintf("%X", r)]["phrase"] == "" {
				return r
			}
		}
		return 16
	}
	lengths = map[string]int{}
	for _, tracks := range song {
		for _, c := range tracks {
			if _, done := lengths[c]; done {
				continue
			}
			n, err := hexArg(c, "chain")
			if err != nil {
				continue
			}
			if seen, ok := s.seenGrid("chain", n); ok {
				lengths[c] = length(seen)
				continue
			}
			g, err := ed.ReadGrid("chain", n)
			if err != nil {
				return nil, nil, err
			}
			lengths[c] = length(g.Rows)
		}
	}
	uneven = map[string]map[int]int{}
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
	return lengths, uneven, nil
}

// gridAnswer is m8_read's answer of a grid read on screen, in the shape of
// one answered from what omm8 has seen: rows, source and, for a chain or
// phrase, shared (and its number, when named by its place in the song).
func gridAnswer(kind string, g editor.Grid) map[string]any {
	out := map[string]any{"source": "screen", "rows": g.Rows}
	if kind == "chain" || kind == "phrase" {
		out["shared"] = g.Shared
	}
	if g.Number != "" {
		out["number"] = g.Number
	}
	return out
}
