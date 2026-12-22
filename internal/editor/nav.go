package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
)

// mainRow is the kinds of views the shift+left/right row goes through.
func (e *Editor) mainRow() []string { return e.prof.Firmware.Nav.MainRow }

// onMainRow tells whether kind is on the main row.
func (e *Editor) onMainRow(kind string) bool { return slices.Contains(e.mainRow(), kind) }

// Home goes from any screen to a view of the main row (song, chain, phrase,
// instrument, table): it cancels a prompt, leaves live mode, and steps back
// from the views above or below the main row (found in the view map) or
// out of sub-views (OPTION).
func (e *Editor) Home() (view.View, error) {
	v := e.knownView(e.waits().Known)
	var err error
	// Each pass takes one step back; eight are more than the deepest view
	// needs, and a prompt or a dropped press costs a pass.
	for range 8 {
		if v.Prompt != nil {
			was := *v.Prompt
			if v, err = e.pressUntil("option", func(w view.View) bool { return w.Prompt == nil }, e.waits().Closed); err != nil {
				return v, err
			}
			if v.Prompt != nil && *v.Prompt == was {
				return v, errorf("the prompt %q ignores remote buttons (it does after a reconnect): "+
					"ask the user to answer it on the M8", was)
			}
			continue
		}
		if e.onMainRow(v.Kind) {
			return v, nil
		}
		was := v.Position()
		chord, ok := e.backChord(v.Kind)
		switch {
		case ok:
		case v.MapLevel != nil && *v.MapLevel < 0:
			chord = "shift+down"
		case v.MapLevel != nil && *v.MapLevel > 0:
			chord = "shift+up"
		default:
			chord = "option" // sub-views (EQ, modulators, file browser...)
		}
		v, err = e.pressUntil(chord, func(w view.View) bool {
			p := w.Position()
			return (p.Kind != was.Kind || p.Number != was.Number) && w.Kind != "unknown" || w.Prompt != nil
		}, e.waits().Moved)
		if err != nil {
			return v, err
		}
	}
	if !e.onMainRow(v.Kind) {
		return v, errorf("could not find the way back from %s; see the screen", v.Summary())
	}
	return v, nil
}

// backChord is the chord that takes a step back toward the main row from a
// view of kind: the profile's BackToMain, else the Back of the hop that
// opens it (effect settings, scale, pool, modulators). The view map's
// level is only a fallback: a theme of one colour hides it.
func (e *Editor) backChord(kind string) (string, bool) {
	nav := &e.prof.Firmware.Nav
	if chord, ok := nav.BackToMain[kind]; ok {
		return chord, true
	}
	for _, h := range []profile.Hop{nav.Effects, nav.Scale, nav.Pool, nav.Mods, nav.Groove} {
		if h.Kind != "" && h.Kind == kind && h.Back != "" {
			return h.Back, true
		}
	}
	return "", false
}

// GotoView moves along the main row (song, chain, phrase, instrument,
// table), from wherever the M8 is.
func (e *Editor) GotoView(kind string) (view.View, error) {
	if !e.onMainRow(kind) {
		return view.View{}, errorf("can only go to %v, not %q", e.mainRow(), kind)
	}
	e.at = nil
	v, err := e.Home()
	if err != nil {
		return v, err
	}
	row := e.mainRow()
	// One step along the row per pass. A step can land off the row (a
	// view the profile does not know), and Home then starts again.
	for range 8 {
		if v.Kind == kind {
			return v, nil
		}
		if !e.onMainRow(v.Kind) {
			if v, err = e.Home(); err != nil {
				return v, err
			}
			continue
		}
		d := slices.Index(row, kind) - slices.Index(row, v.Kind)
		was := v.Kind
		chord := "shift+left"
		if d > 0 {
			chord = "shift+right"
		}
		if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Kind != was && w.Kind != "unknown" }, e.waits().Moved); err != nil {
			return v, err
		}
		if v.Kind == was {
			v = e.knownView(e.waits().Known)
		}
		if v.Message != "" && v.Kind == was && d > 0 {
			return v, errorf("cannot enter %s: %s", row[slices.Index(row, was)+1], v.Message)
		}
	}
	if v.Kind != kind {
		return v, errorf("could not reach %s view (at %s)", kind, v.Summary())
	}
	return v, nil
}

// cursorHex reads the hex number under the cursor.
func cursorHex(v view.View) (int, bool) {
	if v.CursorText == nil {
		return 0, false
	}
	return hex(*v.CursorText)
}

// reachInstruments gets to the phrase view through cells that hold
// something: the M8 refuses to go right from an empty song cell or chain row.
func (e *Editor) reachInstruments() (view.View, error) {
	v, err := e.GotoView("song")
	if err != nil {
		return v, err
	}
	if _, ok := cursorHex(v); !ok {
		if v, err = e.toNearestChain(v); err != nil {
			return v, err
		}
	}
	if v, err = e.GotoView("chain"); err != nil {
		return v, err
	}
	if _, ok := cursorHex(v); !ok {
		if v, err = e.toFirstPhrase(v); err != nil {
			return v, err
		}
	}
	return e.GotoView("phrase")
}

// toNearestChain moves the song view's cursor to the song cell holding a
// chain nearest its row: on screen, else the first in the song. A song
// without a chain is an *Error.
func (e *Editor) toNearestChain(v view.View) (view.View, error) {
	type cell struct{ row, track int }
	var cells []cell
	for _, r := range v.Rows {
		for t, c := range r.Tracks {
			if _, ok := hex(c); ok {
				cells = append(cells, cell{r.Row, t + 1})
			}
		}
	}
	if len(cells) == 0 { // the song view shows rows without chains: look in the rest of the song
		if err := e.eachSongPage(func(page map[int]map[int]string) bool {
			if r, t, ok := firstChain(page); ok {
				cells = append(cells, cell{r, t})
				return true
			}
			return false
		}); err != nil {
			return v, err
		}
	}
	if len(cells) == 0 {
		return v, errorf("the song has no chain, and the M8 only opens instruments from a " +
			"phrase: write a phrase first (m8_write_phrase creates its chain and phrase), then try again")
	}
	here := 0
	if v.CursorRow != nil {
		here = *v.CursorRow
	}
	best := cells[0]
	for _, c := range cells[1:] {
		if abs(c.row-here) < abs(best.row-here) {
			best = c
		}
	}
	return e.MoveCursor(&best.row, fmt.Sprintf("track%d", best.track))
}

// firstChain is the first song cell holding a chain in rows read by
// ReadSong.
func firstChain(song map[int]map[int]string) (row, track int, ok bool) {
	for _, r := range sortedKeys(song) {
		for _, t := range sortedKeys(song[r]) {
			if _, isHex := hex(song[r][t]); isHex {
				return r, t, true
			}
		}
	}
	return 0, 0, false
}

// toFirstPhrase moves the chain view's cursor to its first row holding a
// phrase. A chain without a phrase is an *Error.
func (e *Editor) toFirstPhrase(v view.View) (view.View, error) {
	for _, r := range v.Rows {
		if _, ok := hex(r.Cells["phrase"]); ok {
			row := r.Row
			return e.MoveCursor(&row, "phrase")
		}
	}
	return v, errorf("chain %02X has no phrase, and the M8 only opens instruments from a phrase: "+
		"write a phrase first (m8_write_phrase at that song cell), then try again", deref(v.Number))
}

// abs is the absolute value of n.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// deref is *n, or -1 for nil (for messages).
func deref(n *int) int {
	if n == nil {
		return -1
	}
	return *n
}

// columns is a grid view's columns in cursor order.
// It is nil for views without a grid.
func (e *Editor) columns(kind string) []string {
	lay := e.layout()
	switch kind {
	case "song", "live":
		var cols []string
		for t := 1; t <= lay.Song.Tracks; t++ {
			cols = append(cols, fmt.Sprintf("track%d", t))
		}
		return cols
	case "chain":
		return columnNames(lay.Chain.Columns)
	case "phrase":
		return columnNames(lay.Phrase.Columns)
	case "table":
		return columnNames(lay.Table.Columns)
	case "groove":
		return columnNames(lay.Groove.Columns)
	}
	if list, ok := lay.Lists[kind]; ok {
		return columnNames(list.Columns)
	}
	return nil
}

// rowJump is how many rows option+up/down moves the cursor in a view of
// kind; 0 when it doesn't.
func (e *Editor) rowJump(kind string) int {
	switch kind {
	case "song", "live":
		return 16
	}
	return e.layout().Lists[kind].Jump
}

// columnNames lists the names of a grid's columns.
func columnNames(cols []profile.Column) []string {
	names := make([]string, 0, len(cols))
	for _, c := range cols {
		names = append(names, c.Name)
	}
	return names
}

// signedDir picks neg for d < 0 and pos otherwise.
func signedDir(d int, neg, pos string) string {
	if d < 0 {
		return neg
	}
	return pos
}

// rowMoves is the chords that move the cursor d rows (negative: up). In the
// song view OPTION+up/down jumps 16 rows, which saves presses on long trips.
func rowMoves(d, jump int) []string {
	var moves []string
	if jump > 0 && abs(d) >= jump {
		n := abs(d) / jump
		moves = append(moves, fmt.Sprintf("option+%s*%d", signedDir(d, "up", "down"), n))
		d -= signedStep(d) * jump * n
	}
	if d != 0 {
		moves = append(moves, fmt.Sprintf("%s*%d", signedDir(d, "up", "down"), abs(d)))
	}
	return moves
}

// signedStep is -1 for negative n and 1 otherwise.
func signedStep(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// MoveCursor puts the grid cursor on row (the song row in the song view)
// and column; nil row or "" column leave that coordinate alone.
func (e *Editor) MoveCursor(row *int, column string) (view.View, error) {
	v := e.View()
	order := e.columns(v.Kind)
	if order == nil {
		return v, errorf("no grid in %s view", v.Kind)
	}
	var err error
	closed := false
	// Press all the moves at once, then read where the cursor ended: a
	// press dropped during playback leaves it short, and the next pass
	// makes up the difference.
	for range 6 {
		if v.CursorRow == nil || v.CursorColumn == nil || !slices.Contains(order, *v.CursorColumn) {
			// A selection left open hides the cursor, and omm8 can't read
			// one: OPTION closes it (copying it), and does nothing else in
			// the song view.
			if v.Kind == "song" && !closed {
				closed = true
				if _, err = e.Press("option"); err != nil {
					return v, err
				}
				v = e.waitFor(func(w view.View) bool { return w.CursorRow != nil }, e.waits().Copied)
				continue
			}
			return v, errorf("cursor not found on %s", v.Summary())
		}
		var moves []string
		if row != nil {
			moves = rowMoves(*row-*v.CursorRow, e.rowJump(v.Kind))
		}
		if column != "" && column != *v.CursorColumn {
			d := slices.Index(order, column) - slices.Index(order, *v.CursorColumn)
			moves = append(moves, fmt.Sprintf("%s*%d", signedDir(d, "left", "right"), abs(d)))
		}
		if len(moves) == 0 {
			return e.placed(v), nil
		}
		if v, err = e.Press(strings.Join(moves, " ")); err != nil {
			return v, err
		}
	}
	r := "None"
	if row != nil {
		r = fmt.Sprint(*row)
	}
	return v, errorf("could not move the cursor to row %s %s (%s)", r, column, v.Summary())
}

// GotoNumbered shows instrument or table number, stepping with
// the profile's step chords (by one, or by 16).
func (e *Editor) GotoNumbered(kind string, number int) (view.View, error) {
	v, err := e.gotoNumberedView(kind)
	if err != nil {
		return v, err
	}
	return e.stepTo(v, kind, number)
}

// gotoNumberedView shows the instrument or table view, at whatever number
// it opens on.
func (e *Editor) gotoNumberedView(kind string) (view.View, error) {
	v, err := e.Home()
	if err != nil {
		return v, err
	}
	if v.Kind != "phrase" && v.Kind != "instrument" && v.Kind != "table" {
		if _, err := e.reachInstruments(); err != nil {
			return v, err
		}
	}
	return e.GotoView(kind)
}

// stepTo steps the numbered view v shows (an instrument, a table, a groove)
// to number, with the profile's step chords (by one, or by 16).
func (e *Editor) stepTo(v view.View, kind string, number int) (view.View, error) {
	var err error
	// 140 steps reach any of the FF numbers by 16 and by 1, with room for
	// dropped presses.
	for range 140 {
		if v.Number == nil {
			return v, errorf("no number in the title (%s)", v.Summary())
		}
		d := number - *v.Number
		if d == 0 {
			e.at = nil
			return v, nil
		}
		step := "-1"
		switch {
		case d >= 16:
			step = "+16"
		case d <= -16:
			step = "-16"
		case d > 0:
			step = "+1"
		}
		chord := e.prof.Firmware.Nav.Step[step]
		was := *v.Number
		moved := false
		for range 2 { // presses are sometimes dropped during playback
			if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Number == nil || *w.Number != was }, e.waits().Moved); err != nil {
				return v, err
			}
			if v.Number == nil || *v.Number != was {
				moved = true
				break
			}
		}
		if !moved {
			return v, errorf("cannot step from %s %02X toward %02X", kind, was, number)
		}
	}
	return v, errorf("could not reach %s %02X", kind, number)
}

// MoveToParam puts the cursor on the value of a parameter (its label on
// screen).
//
// Cursor moves on parameter screens are not a grid: the mixer's wrap from
// one block to another, and some go nowhere. MoveToParam learns the moves
// as it presses them. It takes the most direct move it hasn't tried yet
// (rows first, then columns), from where the cursor is or from the nearest
// place it knows how to reach, and gives up on a move that went nowhere
// twice (a press can be dropped).
func (e *Editor) MoveToParam(label string) (view.View, error) {
	v := e.View()
	params := e.params()
	p, ok := params[label]
	if !ok {
		return v, errorf("no parameter %q here; have: %s", label, paramNames(params))
	}
	return e.moveTo(label, place{p.Row, p.Col}, func(v view.View) bool {
		return v.CursorColumn != nil && *v.CursorColumn == label
	})
}

// MoveToPlace puts the cursor on the screen cell at row, col (a button
// with no value, such as the mixer's EQ), learning the moves as
// MoveToParam does; name names it in errors.
func (e *Editor) MoveToPlace(name string, row, col int) (view.View, error) {
	target := place{row, col}
	return e.moveTo(name, target, func(view.View) bool {
		here, ok := e.cursorPlace()
		return ok && here == target
	})
}

// moveTo moves the cursor toward target until there says it is there.
func (e *Editor) moveTo(label string, target place, there func(view.View) bool) (view.View, error) {
	v := e.View()
	kind := v.Kind
	known := map[place]map[string]place{} // where each move went
	nowhere := map[place]map[string]int{} // moves that went nowhere, and how often
	var err error
	presses := 0
	for presses < maxParamPresses {
		if there(v) {
			return e.placed(v), nil
		}
		here, ok := e.cursorPlace()
		if !ok {
			return v, errorf("cursor not found (%s)", v.Summary())
		}
		path := nextMoves(here, target, known, nowhere)
		if len(path) == 0 {
			break // nothing left to try, or on the target's place without its name
		}
		for i, chord := range path {
			from := here
			expected, planned := known[from][chord]
			if v, err = e.Press(chord); err != nil {
				return v, err
			}
			presses++
			if v.Kind == "unknown" { // mid-redraw: not the user's doing yet
				v = e.knownView(e.waits().Picker)
			}
			if v.Kind != kind {
				return v, &Interference{fmt.Sprintf("the M8 left the %s view while omm8 was moving to %s (now %s): "+
					"the user is using the M8; stopped", v.Kind, label, v.Summary())}
			}
			if here, ok = e.cursorPlace(); !ok {
				return v, errorf("cursor not found (%s)", v.Summary())
			}
			if here == from {
				// A move that went nowhere: forget where it went before (a
				// dropped press looks the same), and give up on it after two.
				delete(known[from], chord)
				if nowhere[from] == nil {
					nowhere[from] = map[string]int{}
				}
				nowhere[from][chord]++
			} else {
				if known[from] == nil {
					known[from] = map[string]place{}
				}
				known[from][chord] = here
			}
			if i < len(path)-1 && (!planned || here != expected) {
				break // not where the path expected: plan again
			}
		}
	}
	return v, errorf("could not reach parameter %q (%s)", label, v.Summary())
}

// maxParamPresses bounds the presses MoveToParam makes to reach a value.
const maxParamPresses = 60

// place is a cursor's screen row and first column.
type place struct{ row, col int }

// moves are the cursor moves on a parameter screen.
var moves = []string{"up", "down", "left", "right"}

// nextMoves plans the next presses towards target: the known moves to the
// nearest place with a move not tried yet, then that move. The most direct
// untried move wins (rows first, then columns), then the nearest place.
// nil: nothing is left to try.
func nextMoves(here, target place, known map[place]map[string]place, nowhere map[place]map[string]int) []string {
	// rank orders the moves from a place: towards the target's row, then
	// its column, then the others.
	rank := func(at place, move string) int {
		switch {
		case move == "down" && at.row < target.row, move == "up" && at.row > target.row:
			return 0
		case move == "right" && at.col < target.col, move == "left" && at.col > target.col:
			return 1
		}
		return 2
	}
	// Breadth first over the known moves: the path to each place.
	paths := map[place][]string{here: {}}
	queue := []place{here}
	bestRank, best := 3, []string(nil)
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if at == target {
			return paths[at]
		}
		for _, m := range moves {
			if _, tried := known[at][m]; tried || nowhere[at][m] >= 2 {
				continue
			}
			if r := rank(at, m); r < bestRank {
				bestRank, best = r, append(slices.Clone(paths[at]), m)
			}
		}
		for _, m := range moves {
			if next, ok := known[at][m]; ok {
				if _, seen := paths[next]; !seen {
					paths[next] = append(slices.Clone(paths[at]), m)
					queue = append(queue, next)
				}
			}
		}
	}
	return best
}

// cursorPlace is where the cursor is on the screen.
func (e *Editor) cursorPlace() (place, bool) {
	return e.cursorFound(func() (place, bool) {
		var p place
		found := false
		e.conn.WithScreen(func(s *raster.Screen) {
			for _, h := range s.Cursor() {
				if strings.TrimSpace(h.Text) != "" {
					p, found = place{h.Row, h.ColStart}, true
					return
				}
			}
		})
		return p, found
	})
}

// gotoProjectItem puts the cursor on item of the project view's row label
// (PROJECT / NEW), found by reading the cursor, never by blind moves.
func (e *Editor) gotoProjectItem(label, item string) (view.View, error) {
	v, err := e.GotoProject()
	if err != nil {
		return v, err
	}
	target := -1
	for r, l := range e.lines() {
		if strings.HasPrefix(strings.TrimSpace(l), label+" ") {
			target = r
			break
		}
	}
	if target < 0 {
		return v, errorf("no %q row in the project view", label)
	}
	reached := false
	for range 24 {
		if v.CursorRow != nil && *v.CursorRow == target {
			reached = true
			break
		}
		if v.CursorRow == nil {
			return v, errorf("cursor not found (%s)", v.Summary())
		}
		chord := "up"
		if target > *v.CursorRow {
			chord = "down"
		}
		if v, err = e.Press(chord); err != nil {
			return v, err
		}
	}
	if !reached {
		return v, errorf("could not reach the %q row", label)
	}
	// The item may be on either side of the cursor: left to the row's
	// start (where the cursor stops moving), then right to its end.
	for _, chord := range []string{"left", "right"} {
		for range 6 {
			at := cursorValue(v)
			if at == item {
				return v, nil
			}
			if v, err = e.Press(chord); err != nil {
				return v, err
			}
			if v.CursorRow == nil || *v.CursorRow != target {
				return v, errorf("the cursor left the %q row looking for %q (%s)", label, item, v.Summary())
			}
			if cursorValue(v) == at {
				break
			}
		}
	}
	return v, errorf("no %q on the %q row", item, label)
}

// trail is what an action moved on its way that Restore puts back besides
// the player's view, from the views the editor saw. Each is first seen as
// the player left it: omm8 moves a cursor only after reading it.
type trail struct {
	started bool
	off     bool // Restore is running: its own moves are not the player's
	// where is the place Where found, and the cursor's place on the
	// screen there (parameter views whose cells have no label, such as
	// the project's LOAD or SAVE, are told apart by it).
	where *view.Position
	place *place
	// song is the song view's cursor as first seen; chain the chain view's,
	// when seen before any song view (on the way back from the player's
	// phrase): the song cell and chain row that lead to their chain or
	// phrase. songSeen: a song view showed its cursor; songMoved and
	// chainMoved: a view showed another cell or chain row since.
	song, chain           *view.Position
	songSeen              bool
	songMoved, chainMoved bool
	// instrument is the current instrument as first seen (-1: none
	// seen yet), param the instrument view's parameter; moved: a view
	// showed another instrument or parameter since.
	instrument int
	param      string
	moved      bool
	// project is the project view's cursor place as first seen (its items
	// LOAD, SAVE, MAPPINGS... have no label), projectMoved: a project view
	// showed it elsewhere since.
	project      *place
	projectMoved bool
}

// saw records what v tells about the trail, and returns v.
func (e *Editor) saw(v view.View) view.View {
	t := &e.trail
	if t.off {
		return v
	}
	if !t.started {
		t.started, t.instrument = true, -1
	}
	p := v.Position()
	switch v.Kind {
	case "song", "live":
		if p.Row < 0 || p.Column == "" {
			break
		}
		if !t.songSeen {
			// From the player's chain the cell under the song cursor holds
			// it; another one is a screen caught mid-redraw.
			if n, ok := cursorHex(v); t.chain == nil || ok && n == t.chain.Number {
				t.song = &p
			}
			t.songSeen = true
		}
		t.songMoved = t.songMoved || t.song != nil && (p.Row != t.song.Row || p.Column != t.song.Column)
	case "chain":
		if p.Number < 0 || p.Row < 0 {
			break
		}
		if t.chain == nil && !t.songSeen {
			t.chain = &p
		}
		t.chainMoved = t.chainMoved || t.chain != nil && (p.Number != t.chain.Number || p.Row != t.chain.Row)
	case "project":
		if at, ok := e.cursorPlace(); ok && v.CursorText != nil {
			if t.project == nil {
				t.project = &at
			}
			t.projectMoved = t.projectMoved || at != *t.project
		}
	}
	if n, ok := e.currentInstrument(v); ok {
		if t.instrument < 0 {
			t.instrument = n
		}
		t.moved = t.moved || n != t.instrument
	}
	if v.Kind == "instrument" && p.Column != "" {
		if t.param == "" {
			t.param = p.Column
		}
		t.moved = t.moved || p.Column != t.param
	}
	return v
}

// currentInstrument is the current instrument v shows: the instrument
// view's, its modulators', an instrument's table, or the pool's cursor row
// (the M8 makes it current).
func (e *Editor) currentInstrument(v view.View) (int, bool) {
	nav := &e.prof.Firmware.Nav
	switch {
	case v.Kind == "instrument", v.Kind == nav.Mods.Kind && v.Kind != "":
		if v.Number != nil {
			return *v.Number, true
		}
	case v.Kind == "table":
		if v.Number != nil && e.HasInstrument(*v.Number) {
			return *v.Number, true
		}
	case v.Kind == nav.Pool.Kind && v.Kind != "":
		if v.CursorRow != nil {
			return *v.CursorRow, true
		}
	}
	return 0, false
}

// Where is the cursor's place, to put it back later.
func (e *Editor) Where() view.Position {
	p := e.knownView(e.waits().Known).Position()
	e.trail.where = &p
	if at, ok := e.cursorPlace(); ok {
		e.trail.place = &at
	} else {
		e.trail.place = nil
	}
	return p
}

// Restore puts the cursor back where the user had it: the song cell and
// chain row they reached their view through, the current instrument and
// its parameter, and the project's item, when the action moved them, then
// their view and its cursor. It tells whether the cursor arrived: nil, or
// what to note in the answer. A way back that fails, or ends elsewhere,
// is tried once more; a press of the player's (an *Interference) stops it
// at once, and leaves the cursor to them.
func (e *Editor) Restore(p view.Position) error {
	t := e.trail
	e.trail.off = true
	defer func() { e.trail = trail{} }()
	var err error
	for range 2 {
		if err = e.restore(p, t); err == nil {
			if err = e.arrived(p, t); err == nil {
				return nil
			}
		}
		if IsInterference(err) || errors.Is(err, errNoWayBack) || e.ctx.Err() != nil {
			break
		}
	}
	if IsInterference(err) {
		return &Interference{"the user pressed a button while omm8 was putting the cursor back: " +
			"it is left where they took it"}
	}
	return errorf("the cursor could not be put back on %s: %v", fmtPos(p), err)
}

// errNoWayBack is a view Restore can't open, such as a file browser.
var errNoWayBack = &Error{"omm8 doesn't know the way back to this view"}

// arrived is nil when the M8 shows p's view and cursor, as far as Restore
// put them back: the row and column it had, and on a parameter view the
// place on screen where Where saw the cursor.
func (e *Editor) arrived(p view.Position, t trail) error {
	v := e.View()
	got := v.Position()
	ok := got.Kind == p.Kind && (p.Number < 0 || got.Number == p.Number) &&
		(p.Row < 0 || got.Row == p.Row) && (p.Column == "" || got.Column == p.Column)
	if ok && e.columns(p.Kind) == nil && t.where != nil && *t.where == p && t.place != nil {
		here, found := e.cursorPlace()
		ok = found && here == *t.place
	}
	if !ok {
		return errorf("the M8 shows %s", v.Summary())
	}
	return nil
}

// restore is one try of Restore's way back, with the trail t.
func (e *Editor) restore(p view.Position, t trail) error {
	nav := &e.prof.Firmware.Nav
	// A table above the last instrument can't show with the first one
	// current (each table up to it makes its instrument current), and the
	// instrument view itself is put back below.
	aux := p.Kind == "table" && p.Number >= 0 && !e.HasInstrument(p.Number)
	instrument := t.moved && t.instrument >= 0 && p.Kind != "instrument" && !aux
	// First the song cell and chain row the player left: the way to their
	// view when it opens from a chain or a phrase, and where they find the
	// song view. A song view puts its cell back itself.
	if p.Kind != "song" && p.Kind != "live" && (t.songMoved || t.chainMoved) {
		if err := e.retrace(t); err != nil {
			return err
		}
	}
	if instrument {
		if _, err := e.GotoNumbered("instrument", t.instrument); err != nil {
			return err
		}
		if t.param != "" {
			// Best effort: another instrument type may not have it.
			if _, err := e.MoveToParam(t.param); IsInterference(err) {
				return err
			}
		}
	}
	// The project's item, which the way to the MIDI mappings moves: a
	// player who opens the project view and presses EDIT finds the item
	// they left. Best effort too; the player's own view comes next.
	if t.project != nil && t.projectMoved && p.Kind != "project" && p.Kind != nav.Mappings.Kind {
		if _, err := e.GotoProject(); IsInterference(err) {
			return err
		} else if err == nil {
			if _, err := e.MoveToPlace("the project's item", t.project.row, t.project.col); IsInterference(err) {
				return err
			}
		}
	}
	var row *int // nil: the view has no row under its cursor
	if p.Row >= 0 {
		r := p.Row
		row = &r
	}
	var err error
	switch {
	case p.Kind == "song" || p.Kind == "live":
		if _, err = e.GotoView("song"); err != nil {
			return err
		}
		if row != nil {
			if _, err = e.MoveCursor(row, p.Column); err != nil {
				return err
			}
		}
		if p.Kind == "live" {
			_, err = e.EnterLive()
		}
		return err
	// Along the main row from the song cell and chain row put back, else
	// only where omm8 saw it or on screen: reading the whole song to put a
	// cursor back on a chain or phrase that left the song took 30 s.
	case (p.Kind == "chain" || p.Kind == "phrase") && p.Number >= 0:
		v, gerr := e.GotoView(p.Kind)
		switch {
		case gerr == nil && shows(v, p.Kind, p.Number):
		case IsInterference(gerr):
			err = gerr
		case p.Kind == "chain":
			_, err = e.openChain(p.Number, false)
		default:
			_, err = e.openPhrase(p.Number, false)
		}
	case (p.Kind == "instrument" || p.Kind == "table") && p.Number >= 0:
		_, err = e.GotoNumbered(p.Kind, p.Number)
	case e.onMainRow(p.Kind):
		_, err = e.GotoView(p.Kind)
	case p.Kind == "mixer":
		_, err = e.GotoMixer()
	case p.Kind == "project":
		_, err = e.GotoProject()
	case p.Kind == nav.Effects.Kind && p.Kind != "":
		_, err = e.GotoEffects()
	case p.Kind == nav.Groove.Kind && p.Kind != "" && p.Number >= 0:
		_, err = e.OpenGroove(p.Number)
	case p.Kind == nav.Scale.Kind && p.Kind != "" && p.Number >= 0:
		_, err = e.OpenScale(p.Number)
	case p.Kind == nav.Mods.Kind && p.Kind != "" && p.Number >= 0:
		if _, err = e.GotoNumbered("instrument", p.Number); err == nil {
			_, err = e.openMods()
		}
	case p.Kind == nav.Pool.Kind && p.Kind != "":
		_, err = e.OpenPool()
	case p.Kind == nav.Mappings.Kind && p.Kind != "":
		_, err = e.OpenMappings()
	default:
		name := ""
		for n, b := range nav.EQ {
			if b.Kind == p.Kind {
				name = n
			}
		}
		if name == "" {
			return errNoWayBack // a view omm8 can't open: the M8 stays where the action left it
		}
		_, err = e.OpenEQ(name)
	}
	if err != nil {
		return err
	}
	// Then the cell: a grid's or a list's row and column, or a parameter
	// view's place (where Where saw it, else the parameter's label).
	switch {
	case e.columns(p.Kind) != nil:
		if row != nil && p.Column != "" {
			_, err = e.MoveCursor(row, p.Column)
		}
	case t.where != nil && *t.where == p && t.place != nil:
		_, err = e.MoveToPlace(fmtPos(p), t.place.row, t.place.col)
	case p.Column != "":
		_, err = e.MoveToParam(p.Column)
	}
	return err
}

// retrace puts back the song cell and the chain row the player reached
// their chain or phrase through, as the trail saw them first.
func (e *Editor) retrace(t trail) error {
	if t.song != nil && t.songMoved {
		if _, err := e.GotoView("song"); err != nil {
			return err
		}
		r := t.song.Row
		if _, err := e.MoveCursor(&r, t.song.Column); err != nil {
			return err
		}
	}
	if c := t.chain; c != nil && (t.chainMoved || t.songMoved) {
		v, err := e.GotoView("chain")
		if err != nil {
			return err
		}
		if shows(v, "chain", c.Number) && v.CursorRow != nil && *v.CursorRow != c.Row {
			r := c.Row
			if _, err := e.MoveCursor(&r, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// reach opens a view the profile reaches from the song view (kind
// "mixer" or "project"; name is how messages call it). It also returns
// the song view's cursor on the way, nil when the view was on screen
// already: the mixer's track row is the song view's track column, which
// SetMixer puts back.
func (e *Editor) reach(kind, name string) (view.View, *view.Position, error) {
	v := e.knownView(e.waits().Known)
	if v.Kind == kind {
		return v, nil, nil
	}
	chord, ok := e.prof.Firmware.Nav.Reach[kind]
	if !ok {
		return v, nil, errorf("this M8's profile doesn't say how to reach %s", name)
	}
	v, err := e.GotoView("song")
	if err != nil {
		return v, nil, err
	}
	song := v.Position()
	e.at = nil
	// Three tries: a press can be dropped during playback, and the song
	// view then stays.
	for range 3 {
		if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Kind == kind }, e.waits().Moved); err != nil {
			return v, nil, err
		}
		if v.Kind == kind {
			break
		}
		if v = e.knownView(e.waits().Known); v.Kind != song.Kind && v.Kind != kind {
			break // somewhere else: not a dropped press
		}
	}
	if v.Kind != kind {
		return v, nil, errorf("could not open %s (%s)", name, v.Summary())
	}
	return v, &song, nil
}

// EnterLive puts the M8 in live mode, in the song view: the profile's
// Reach chord for "live" there (SHIFT+LEFT) toggles it. Writes leave live
// mode to edit the song (Home), and the player's cues need it back (bug
// 45). Presses get dropped during playback, so it tries three times.
func (e *Editor) EnterLive() (view.View, error) {
	v := e.knownView(e.waits().Known)
	if v.Kind == "live" {
		return v, nil
	}
	chord, ok := e.prof.Firmware.Nav.Reach["live"]
	if !ok {
		return v, errorf("this M8's profile doesn't say how to enter live mode")
	}
	v, err := e.GotoView("song")
	if err != nil {
		return v, err
	}
	for range 3 {
		if v, err = e.pressUntil(chord, func(w view.View) bool { return w.Kind == "live" }, e.waits().Live); err != nil {
			return v, err
		}
		if v.Kind == "live" {
			return v, nil
		}
		if v.Kind != "song" {
			break
		}
	}
	return v, errorf("could not enter live mode (at %s)", v.Summary())
}
