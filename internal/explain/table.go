// Package explain says what M8 content does, worked out from its cells and
// the tempo alone: no device time. Its rules are the manual's and what the
// M8 showed (internal/reference); it states nothing they don't.
package explain

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Rules are the facts of the M8's firmware an explanation needs (from
// internal/profile).
type Rules struct {
	// SongFX are the commands that act on the whole song.
	SongFX []string
	// Help is each command's help text, by name ("TSP": "GLOBAL TRANSP.:0").
	Help map[string]string
	// TicksPerBeat is how many ticks a beat has.
	TicksPerBeat int
}

// TableIn is a table to explain.
type TableIn struct {
	// Rows are the table's 16 rows: cell ("transpose", "volume", "fx1",
	// "fx1_value", ...) -> text as the screen shows it ("--" or "---"
	// when empty).
	Rows []map[string]string
	// Instrument is whether the table belongs to an instrument (00-7F).
	Instrument bool
	// TIC is the instrument's TBL.TIC (hex); "" when unknown or none.
	TIC string
	// Tempo is the song's beats per minute; 0 when unknown.
	Tempo float64
}

// Table is what a table does.
type Table struct {
	Speed  string   `json:"speed"`
	Loop   []string `json:"loop"`
	Chance []string `json:"chance,omitempty"`
	Random []string `json:"random,omitempty"`
	// Song are the commands that act on the whole song.
	Song []string `json:"whole_song,omitempty"`
}

const tableRows = 16

// columns are a table's play positions: the transpose and volume, then each
// FX column, which HOP moves on its own [p. 70, 72] and a TIC in it times.
// The transpose and volume follow FX1: its HOPs and its TIC (seen on the
// M8, 6.6.5).
var columns = []string{"", "fx1", "fx2", "fx3"}

// cell is one effect in a table: its row, column (1-3), command and value.
type cell struct {
	row, col   int
	cmd, value string
}

// String is the cell as the M8 shows it: "TSPFA".
func (c cell) String() string { return c.cmd + c.value }

// hexOf reads a hex value; false when empty or not hex.
func hexOf(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.Trim(s, "-") == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 16, 16)
	return int(n), err == nil
}

// empty is whether a cell's text is empty ("--", "---", "").
func empty(s string) bool { return strings.Trim(strings.TrimSpace(s), "-") == "" }

// noTranspose is whether a table row's transpose does nothing: the M8
// shows 00 on an empty row.
func noTranspose(s string) bool { v, ok := hexOf(s); return !ok || v == 0 }

// fxCells is the table's effects, by row then column.
func fxCells(rows []map[string]string) []cell {
	var out []cell
	for r, row := range rows {
		for col := 1; col <= 3; col++ {
			cmd := strings.TrimSpace(row[fmt.Sprintf("fx%d", col)])
			if empty(cmd) {
				continue
			}
			out = append(out, cell{r, col, cmd, strings.TrimSpace(row[fmt.Sprintf("fx%d_value", col)])})
		}
	}
	return out
}

// cycle is where one column plays: the rows it plays first, then the rows
// it plays again and again, and the rows it passes.
type cycle struct {
	first, loop []int
	paused      bool // a HOP to its own row stops it there
	// passed are the rows it reaches and leaves at once at least once: a
	// row whose THO or HOP moves it on takes no time (seen on the M8,
	// 6.6.5). A counted HOP's row is in first or loop too, as it plays
	// once its count has run out.
	passed []int
}

// play follows column col (0 transpose and volume, 1-3 an FX column) from
// row 0: a THO moves the columns on its row, HOP only its own (the
// transpose and volume follow FX1's); HOP XY jumps to row Y X times (X 0:
// always), and a HOP to its own row pauses there. A row whose THO or HOP
// moves the column on takes no time: the column goes on at once, and the
// row is not one it plays then. Once a HOP's count has run out, its row is
// an ordinary row: it lasts a row and what is on it plays (seen on the M8,
// 6.6.5); then the count starts again (the manual doesn't say when it
// does).
func play(rows []map[string]string, col int) cycle {
	col = max(col, 1)
	counts := make([]int, len(rows))
	seen := map[string]int{} // state -> rows played when first seen
	var order []int
	passed := map[int]bool{}
	done := func(c cycle) cycle {
		c.passed = slices.Sorted(maps.Keys(passed))
		return c
	}
	key := func(r int) string { return fmt.Sprint(r, counts) }
	r := 0
	for {
		k := key(r)
		if at, ok := seen[k]; ok {
			return done(cycle{first: order[:at], loop: order[at:]})
		}
		seen[k] = len(order)
		next, flow := (r+1)%len(rows), false
		if to, ok := tho(rows[r]); ok {
			next, flow = to, true
		} else if x, y, ok := hop(rows[r], col); ok {
			flow = true
			switch {
			case y == r:
				return done(cycle{first: order, loop: []int{r}, paused: true})
			case x == 0:
				next = y
			case counts[r] < x:
				counts[r]++
				next = y
			default:
				counts[r] = 0
				flow = false
			}
		}
		if flow {
			passed[r] = true
		} else {
			order = append(order, r)
		}
		r = next
	}
}

// tho is the row a THO on this row sends the columns on it to. The M8
// moved the columns on the row when the THO played, not one out of step
// (seen on 6.6.5); play follows each column alone, so it moves a column
// when that column reaches the row: a column put out of step by a HOP,
// reaching the THO row later, was moved too (seen on 6.6.5).
func tho(row map[string]string) (int, bool) {
	for col := 1; col <= 3; col++ {
		if strings.TrimSpace(row[fmt.Sprintf("fx%d", col)]) == "THO" {
			if v, ok := hexOf(row[fmt.Sprintf("fx%d_value", col)]); ok {
				return v % tableRows, true
			}
		}
	}
	return 0, false
}

// hop is the HOP XY in column col of this row: X times to row Y.
func hop(row map[string]string, col int) (x, y int, ok bool) {
	if strings.TrimSpace(row[fmt.Sprintf("fx%d", col)]) != "HOP" {
		return 0, 0, false
	}
	v, ok := hexOf(row[fmt.Sprintf("fx%d_value", col)])
	return v >> 4, v & 0xF, ok
}

// rowsText is "row 3" or "rows 0-2".
func rowsText(rows []int) string {
	if len(rows) == 1 {
		return fmt.Sprintf("row %X", rows[0])
	}
	return "rows " + rowList(rows)
}

// rowList is rows as the M8 numbers them: "0-F", "0, 1, 5".
func rowList(rows []int) string {
	contiguous := true
	for i := 1; i < len(rows); i++ {
		contiguous = contiguous && rows[i] == rows[i-1]+1
	}
	if contiguous && len(rows) > 1 {
		return fmt.Sprintf("%X-%X", rows[0], rows[len(rows)-1])
	}
	s := make([]string, len(rows))
	for i, r := range rows {
		s[i] = fmt.Sprintf("%X", r)
	}
	return strings.Join(s, ", ")
}

// Explain says what the table does.
func (in TableIn) Explain(rules Rules) Table {
	rows := in.Rows
	for len(rows) < tableRows {
		rows = append(rows, map[string]string{})
	}
	fx := fxCells(rows)
	var out Table
	// Only the columns with something in them; all of them when none has.
	var used []int
	for c := range columns {
		if !emptyColumn(rows, c) {
			used = append(used, c)
		}
	}
	if len(used) == 0 {
		used = []int{0, 1, 2, 3}
	}
	paces := in.speed(fx, used, rules, &out)

	// Where each column plays.
	cycles := make([]cycle, len(columns))
	for c := range columns {
		cycles[c] = play(rows, c)
	}
	dur := func(col, n int) string { return in.duration(n, paces[col].tic, rules) }
	describe := func(col int) string {
		c := cycles[col]
		var s string
		if len(c.first) > 0 {
			s = rowsText(c.first) + " once, then "
		}
		switch {
		case c.paused:
			return s + fmt.Sprintf("stops on row %X (a HOP to its own row)", c.loop[0])
		case len(c.loop) == 0:
			return s + fmt.Sprintf("hops on and on between %s, which take no time: what the M8 does then is not known", rowsText(c.passed))
		}
		s += fmt.Sprintf("%s again and again: %d row", rowsText(c.loop), len(c.loop))
		if len(c.loop) > 1 {
			s += "s"
		}
		if d := dur(col, len(c.loop)); d != "" {
			s += ", " + d
		}
		return s
	}
	// The columns that play alike, together.
	var loops []string
	names := map[string][]string{}
	for _, c := range used {
		d := describe(c)
		if _, ok := names[d]; !ok {
			loops = append(loops, d)
		}
		names[d] = append(names[d], columnName(c))
	}
	for _, d := range loops {
		verb := " plays "
		if len(names[d]) > 1 {
			verb = " play "
		}
		out.Loop = append(out.Loop, strings.Join(names[d], ", ")+verb+d)
	}
	var never []int
	for r, row := range rows {
		reached := false
		for _, c := range used {
			reached = reached || slices.Contains(cycles[c].first, r) || slices.Contains(cycles[c].loop, r) ||
				slices.Contains(cycles[c].passed, r)
		}
		if !reached && !emptyRow(row) {
			never = append(never, r)
		}
	}
	if len(never) > 0 {
		s := fmt.Sprintf("rows %s are never played", rowList(never))
		if len(never) == 1 {
			s = fmt.Sprintf("row %X is never played", never[0])
		}
		for _, c := range fx {
			if c.cmd == "TIC" && slices.Contains(never, c.row) {
				s += " (a TIC there still sets the speed)"
				break
			}
		}
		out.Loop = append(out.Loop, s)
	}
	// What a column passes on a HOP or THO row doesn't last a row then: never,
	// unless the column also plays the row (a counted HOP whose count has
	// run out).
	for r, row := range rows {
		var lost, spent []string
		add := func(col int, what string) {
			c := cycles[col]
			switch {
			case !slices.Contains(c.passed, r):
			case slices.Contains(c.first, r) || slices.Contains(c.loop, r):
				spent = append(spent, what)
			default:
				lost = append(lost, what)
			}
		}
		if v := strings.TrimSpace(row["transpose"]); !noTranspose(v) {
			add(0, "transpose "+v)
		}
		if v := strings.TrimSpace(row["volume"]); !empty(v) {
			add(0, "volume "+v)
		}
		for col := 1; col <= 3; col++ {
			if x := cellAt(row, r, col); x != nil && !slices.Contains([]string{"HOP", "THO", "TIC"}, x.cmd) {
				add(col, x.String())
			}
		}
		if len(lost) > 0 {
			verb := "lasts"
			if len(lost) > 1 {
				verb = "last"
			}
			out.Loop = append(out.Loop, fmt.Sprintf("row %X takes no time (a HOP or THO there moves on at once): "+
				"its %s never %s a row (seen on the M8)", r, strings.Join(lost, ", "), verb))
		}
		if len(spent) > 0 {
			verb := "plays"
			if len(spent) > 1 {
				verb = "play"
			}
			out.Loop = append(out.Loop, fmt.Sprintf("row %X takes no time while its HOP hops; once the HOP's count has run out "+
				"it lasts a row and its %s %s (seen on the M8)", r, strings.Join(spent, ", "), verb))
		}
	}

	// How often a cell plays: once each loop of its column.
	often := func(c cell) string {
		cy := cycles[c.col]
		n := 0
		for _, r := range cy.loop {
			if r == c.row {
				n++
			}
		}
		switch {
		case n == 0 && slices.Contains(cy.first, c.row):
			return "once, at the start"
		case n == 0 && slices.Contains(cy.passed, c.row):
			return "never for a row: a HOP or THO on its row moves on at once"
		case n == 0:
			return "never"
		case cy.paused:
			return "on every row tick, paused there"
		}
		s := "once a loop"
		if n > 1 {
			s = fmt.Sprintf("%d times a loop", n)
		}
		if d := dur(c.col, len(cy.loop)); d != "" {
			s += " of " + d
		}
		return s
	}

	for _, c := range fx {
		v, ok := hexOf(c.value)
		switch c.cmd {
		case "CHA":
			if !ok {
				continue
			}
			left := leftOf(rows[c.row], c.col)
			pct := fmt.Sprintf("%s = about %d%% of the time", c, (v*100+127)/255)
			if len(left) == 0 {
				out.Chance = append(out.Chance, fmt.Sprintf("row %X: %s, with nothing to its left", c.row, pct))
			} else {
				out.Chance = append(out.Chance, fmt.Sprintf("row %X: %s plays %s", c.row, strings.Join(left, " "), pct))
			}
		case "RNL", "RND":
			if !ok {
				continue
			}
			ranges := fmt.Sprintf("its first digit by up to %X and its second by up to %X (0 none, F full)", v>>4, v&0xF)
			var what string
			switch {
			case c.cmd == "RNL" && c.col == 1:
				what = "randomizes the row's transpose and volume (which digit moves which is not documented): " +
					fmt.Sprintf("up to %X and %X (0 none, F full)", v>>4, v&0xF)
			case c.cmd == "RNL":
				l := cellAt(rows[c.row], c.row, c.col-1)
				if l == nil {
					what = "has nothing to its left to randomize"
				} else {
					what = fmt.Sprintf("randomizes %s: %s", l, ranges)
				}
			default:
				// RND re-rolls the command above it in its column, not one
				// beside it (seen on the M8, 6.6.5).
				if l := above(rows, c.row, c.col); l != nil {
					what = fmt.Sprintf("randomizes the previous command, %s (row %X): %s", l, l.row, ranges)
				} else {
					what = fmt.Sprintf("randomizes the previous command in FX%d, none above it, not one beside it: %s", c.col, ranges)
				}
			}
			line := fmt.Sprintf("row %X %s: %s, %s", c.row, c, what, often(c))
			if ch := chanceRight(rows[c.row], c.col); ch != "" {
				line += ", " + ch
			}
			out.Random = append(out.Random, line)
		}
	}
	for _, c := range fx {
		if !slices.Contains(rules.SongFX, c.cmd) {
			continue
		}
		name := strings.TrimSpace(strings.SplitN(rules.Help[c.cmd], ":", 2)[0])
		line := fmt.Sprintf("row %X %s (%s) changes the whole song, the player's too: %s", c.row, c, name, often(c))
		if ch := chanceRight(rows[c.row], c.col); ch != "" {
			line += ", " + ch
		}
		out.Song = append(out.Song, line)
	}
	return out
}

// pace is how one column is timed: what to say of it, and the ticks a row
// lasts (0 when not known or not timed by ticks).
type pace struct {
	text string
	tic  int
}

// speed fills in out.Speed for the used columns, and returns each column's
// pace. Each FX column is timed by a TIC in it [p. 24, 72], the transpose
// and volume by FX1's; a column without one doesn't follow another's (seen
// on the M8, 6.6.5: with TIC in FX1 only, FX2 and FX3 ran faster).
func (in TableIn) speed(fx []cell, used []int, rules Rules, out *Table) [4]pace {
	var tics [4][]cell
	any := false
	for _, c := range fx {
		if c.cmd == "TIC" {
			tics[c.col] = append(tics[c.col], c)
			any = true
		}
	}
	var p [4]pace
	for col := 1; col <= 3; col++ {
		p[col] = in.columnPace(tics[col], any, rules)
	}
	p[0] = p[1]
	// The columns timed alike, together.
	var texts []string
	names := map[string][]string{}
	for _, c := range used {
		t := p[c].text
		if _, ok := names[t]; !ok {
			texts = append(texts, t)
		}
		names[t] = append(names[t], columnName(c))
	}
	if len(texts) == 1 {
		out.Speed = texts[0]
		return p
	}
	s := make([]string, len(texts))
	for i, t := range texts {
		s[i] = strings.Join(names[t], ", ") + ": " + t
	}
	out.Speed = strings.Join(s, "; ")
	return p
}

// columnPace is how a column with these TICs is timed; others is whether
// another column has one.
func (in TableIn) columnPace(tics []cell, others bool, rules Rules) pace {
	values := map[string]bool{}
	for _, c := range tics {
		values[c.value] = true
	}
	var value, prefix string
	switch {
	case len(tics) == 0 && others:
		return pace{text: "no TIC in the column: another column's TIC doesn't time it (seen on the M8), so no times are given"}
	case len(tics) == 0 && in.Instrument && in.TIC != "":
		value, prefix = in.TIC, "its instrument's TBL.TIC "+in.TIC+": "
	case len(tics) == 0 && in.Instrument:
		return pace{text: "its instrument's TBL.TIC, not seen yet (m8_read the instrument)"}
	case len(tics) == 0:
		return pace{text: "no TIC: a TIC on the phrase row of its TBX, or in the table, sets its speed"}
	case len(values) > 1:
		var s []string
		for _, c := range tics {
			s = append(s, fmt.Sprintf("%s on row %X", c, c.row))
		}
		return pace{text: strings.Join(s, ", ") + ": its speed changes as it plays, so no times are given"}
	default:
		value = tics[0].value
		var s []string
		for _, c := range tics {
			s = append(s, fmt.Sprintf("%X", c.row))
		}
		rows := "row " + s[0]
		if len(s) > 1 {
			rows = "rows " + strings.Join(s, ", ")
		}
		prefix = fmt.Sprintf("TIC%s on %s: ", value, rows)
	}
	v, ok := hexOf(value)
	switch {
	case !ok:
		return pace{text: prefix + "not a hex value"}
	case v == 0:
		return pace{text: prefix + "a row each time a note triggers the instrument"}
	case v == 0xFC:
		return pace{text: prefix + "the note's octave picks the row"}
	case v == 0xFD:
		return pace{text: prefix + "the note's velocity picks the row"}
	case v == 0xFE:
		return pace{text: prefix + "the note picks the row"}
	case v == 0xFF:
		return pace{text: prefix + "a row every 5 ms (200 Hz), whatever the tempo"}
	}
	return pace{text: prefix + "a row every " + in.duration(1, v, rules), tic: v}
}

// duration is how long n rows of tic ticks last: "96 ticks (4 beats, 2.00 s
// at 120 BPM)"; "" when tic is 0 (not timed by ticks).
func (in TableIn) duration(n, tic int, rules Rules) string {
	if tic == 0 {
		return ""
	}
	t := n * tic
	s := fmt.Sprintf("%d ticks", t)
	if t == 1 {
		s = "1 tick"
	}
	if rules.TicksPerBeat == 0 {
		return s
	}
	beats := float64(t) / float64(rules.TicksPerBeat)
	unit := " beats"
	if beats == 1 {
		unit = " beat"
	}
	s += " (" + beatsText(beats) + unit
	if in.Tempo > 0 {
		s += fmt.Sprintf(", %.2f s at %s BPM", beats*60/in.Tempo, strconv.FormatFloat(in.Tempo, 'f', -1, 64))
	} else {
		s += "; the tempo is not known yet: m8_project reads it"
	}
	return s + ")"
}

// emptyRow is whether a row has nothing in it.
func emptyRow(row map[string]string) bool {
	if !noTranspose(row["transpose"]) || !empty(row["volume"]) {
		return false
	}
	for c := 1; c <= 3; c++ {
		if cellAt(row, 0, c) != nil {
			return false
		}
	}
	return true
}

// cellAt is the effect in column col of a row, or nil.
func cellAt(row map[string]string, r, col int) *cell {
	cmd := strings.TrimSpace(row[fmt.Sprintf("fx%d", col)])
	if col < 1 || empty(cmd) {
		return nil
	}
	return &cell{r, col, cmd, strings.TrimSpace(row[fmt.Sprintf("fx%d_value", col)])}
}

// leftOf is what is left of column col on a row, as the M8 shows it, but
// HOP, which a table's CHA doesn't gate.
func leftOf(row map[string]string, col int) []string {
	var out []string
	if v := strings.TrimSpace(row["transpose"]); !noTranspose(v) {
		out = append(out, "transpose "+v)
	}
	if v := strings.TrimSpace(row["volume"]); !empty(v) {
		out = append(out, "volume "+v)
	}
	for c := 1; c < col && c <= 3; c++ {
		if x := cellAt(row, 0, c); x != nil && x.cmd != "HOP" {
			out = append(out, x.String())
		}
	}
	return out
}

// chanceRight is the chance a CHA right of column col gives it, or "".
func chanceRight(row map[string]string, col int) string {
	for c := col + 1; c <= 3; c++ {
		if x := cellAt(row, 0, c); x != nil && x.cmd == "CHA" {
			if v, ok := hexOf(x.value); ok {
				return fmt.Sprintf("about %d%% of the time (%s)", (v*100+127)/255, x)
			}
		}
	}
	return ""
}

// columnName is how a column is called: "transpose and volume", "FX1".
func columnName(c int) string {
	if c == 0 {
		return "transpose and volume"
	}
	return strings.ToUpper(columns[c])
}

// emptyColumn is whether column c (0 transpose and volume, 1-3 an FX
// column) is empty on every row.
func emptyColumn(rows []map[string]string, c int) bool {
	for _, row := range rows {
		if c == 0 && (!noTranspose(row["transpose"]) || !empty(row["volume"])) {
			return false
		}
		if c > 0 && !empty(row[columns[c]]) {
			return false
		}
	}
	return true
}

// above is the nearest effect above row r in column col, other than RND
// or RNL, or nil: what an RND there re-rolls (m8_docs generative 2.3).
func above(rows []map[string]string, r, col int) *cell {
	for i := r - 1; i >= 0; i-- {
		if c := cellAt(rows[i], i, col); c != nil && c.cmd != "RND" && c.cmd != "RNL" {
			return c
		}
	}
	return nil
}

// beatsText is a number of beats with at most 3 decimals and no trailing
// zeros: "4", "0.25", "0.042" (a tick at 24 a beat).
func beatsText(beats float64) string {
	return strconv.FormatFloat(math.Round(beats*1000)/1000, 'f', -1, 64)
}
