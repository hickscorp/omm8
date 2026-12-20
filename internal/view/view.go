// Package view understands M8 screens: which view is showing, its grid or
// parameters, the cell under the cursor, playback and prompts. Every
// position comes from the profile's layout.
package view

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/wire"
)

// View is what the M8 is showing. Optional values are nil when unknown.
type View struct {
	// Kind is song, live, chain, phrase, instrument, table, project, mixer...,
	// "picker" (effect commands), "charpicker" (the characters of a name) or
	// "unknown".
	Kind string `json:"kind"`
	// Number of the chain, phrase, instrument or table.
	Number *int `json:"number"`
	// Shared: a mark after the title says the item is used elsewhere.
	Shared bool   `json:"shared"`
	Marks  string `json:"marks"`
	// CursorRow is the grid row (song: the song row), or the screen row on
	// parameter views. CursorColumn is a column name (note, fx2_value,
	// track3) or a parameter label.
	CursorRow    *int    `json:"cursor_row"`
	CursorColumn *string `json:"cursor_column"`
	CursorText   *string `json:"cursor_text"`
	// Rows of a grid view.
	Rows []Row `json:"rows"`
	// FirstRow is the song row on the first grid line.
	FirstRow int `json:"first_row"`
	// Params of a parameter view: label -> value text.
	Params map[string]string `json:"params"`
	// Message is the help or status text at the bottom.
	Message string `json:"message"`
	// NowPlaying is the note each track shows (1-8), while playing.
	NowPlaying map[int]string `json:"now_playing"`
	// PlayingTracks have a play marker in the song view.
	PlayingTracks []int `json:"playing_tracks"`
	// SongPlayRows is the song row each playing track's marker is on (track
	// 1-8 -> song row), for the rows on screen.
	SongPlayRows map[int]int `json:"song_play_rows,omitempty"`
	// PlayRow is the playing row of a chain, phrase or table.
	PlayRow *int `json:"play_row"`
	// MapLevel is where the view sits in the view map: -1 above the main
	// row (project, groove...), 0 on it, 1 below (mixer...).
	MapLevel *int `json:"map_level"`
	// Prompt is the question of an open confirmation prompt.
	Prompt *string `json:"prompt"`
	// Choices are the commands of the effect picker's open section, row by
	// row (kind "picker"); Chosen is the cursor's place in them.
	Choices [][]string `json:"choices,omitempty"`
	Chosen  *[2]int    `json:"chosen,omitempty"`
}

// Row is a grid row: its number and its cells by column name, or, in the
// song view, the chain of each track.
type Row struct {
	Row    int
	Cells  map[string]string
	Tracks []string
}

// MarshalJSON writes {"row": n, column: text...}, or {"row": n, "tracks": [...]}.
func (r Row) MarshalJSON() ([]byte, error) {
	m := map[string]any{"row": r.Row}
	if r.Tracks != nil {
		m["tracks"] = r.Tracks
	}
	for k, v := range r.Cells {
		m[k] = v
	}
	return json.Marshal(m)
}

// Position is where the cursor is: view, number, row and column.
type Position struct {
	Kind   string
	Number int // -1: none
	Row    int // -1: none
	Column string
}

// Position of the cursor.
func (v View) Position() Position {
	p := Position{Kind: v.Kind, Number: -1, Row: -1}
	if v.Number != nil {
		p.Number = *v.Number
	}
	if v.CursorRow != nil {
		p.Row = *v.CursorRow
	}
	if v.CursorColumn != nil {
		p.Column = *v.CursorColumn
	}
	return p
}

// Summary is one line for messages: "PHRASE 03, cursor row 4 note 'C-4'".
func (v View) Summary() string {
	name := strings.ToUpper(v.Kind)
	if v.Number != nil {
		name += fmt.Sprintf(" %02X", *v.Number)
	}
	cur := "?"
	if v.CursorRow != nil {
		cur = fmt.Sprintf("row %X", *v.CursorRow)
	}
	col, text := "None", "None"
	if v.CursorColumn != nil {
		col = *v.CursorColumn
	}
	if v.CursorText != nil {
		text = raster.Quote(*v.CursorText)
	}
	return fmt.Sprintf("%s, cursor %s %s %s", name, cur, col, text)
}

// ptr returns a pointer to a copy of v, for the optional fields of View.
func ptr[T any](v T) *T { return &v }

// line is a screen line as runes: columns are characters, and '¤' is one.
type line []rune

// cell returns width characters from column col, padded with spaces when
// the line is shorter, so callers can slice without bounds checks.
func (l line) cell(col, width int) string {
	if len(l) <= col {
		return strings.Repeat(" ", width)
	}
	s := string(l[col:min(col+width, len(l))])
	return s + strings.Repeat(" ", width-len([]rune(s)))
}

// slice returns the characters from column from up to (not including) to,
// clipped to the line.
func (l line) slice(from, to int) string {
	if from >= len(l) {
		return ""
	}
	return string(l[from:min(to, len(l))])
}

// Parse reads the screen with the layout of the screen's profile (the
// fallback one until the M8 says what it is).
func Parse(s *raster.Screen) View {
	p := profile.Fallback()
	if s.Profile != nil {
		p = *s.Profile
	}
	return ParseWith(s, &p.Firmware.Layout)
}

// ParseWith reads the screen with a given layout.
func ParseWith(s *raster.Screen, lay *profile.Layout) View {
	text := s.Lines()
	lines := make([]line, len(text))
	for i, t := range text {
		lines[i] = line(t)
	}
	// at returns a screen line, or nil when the row is off the screen.
	at := func(r int) line {
		if r >= 0 && r < len(lines) {
			return lines[r]
		}
		return nil
	}

	kind, number, marks := title(lines, lay)
	v := View{
		Kind: kind, Number: number, Shared: marks != "", Marks: marks,
		Rows: []Row{}, Params: map[string]string{}, NowPlaying: map[int]string{},
		PlayingTracks: []int{},
	}
	v.MapLevel = mapLevel(s, lay)
	v.Prompt = PromptText(text, lay.Prompt)
	v.Message = messageText(at, lay.Message)

	// The cursor is the first highlight that has text under it.
	var cursor *raster.Highlight
	highlights := s.Cursor()
	for _, h := range highlights {
		if strings.TrimSpace(h.Text) != "" {
			cursor = &h
			break
		}
	}
	// A cursor on a blank (a space in a name) has no text: on parameter
	// views a lone highlight is still the cursor.
	var blank *raster.Highlight
	if cursor == nil && len(highlights) == 1 {
		blank = &highlights[0]
	}

	// The track display, right of every main view: "1 C-4" per track.
	td := lay.TrackDisplay
	for t := 0; t <= td.LastRow-td.FirstRow; t++ {
		if m := trackRe.FindStringSubmatch(at(td.FirstRow+t).slice(td.FirstCol, td.LastCol+1)); m != nil {
			if n, _ := strconv.Atoi(m[1]); n == t+1 && m[2] != "---" {
				v.NowPlaying[t+1] = m[2]
			}
		}
	}

	// The grid area: the lines of the song, chain, phrase or table rows.
	grid := make([]line, lay.GridRows)
	for i := range grid {
		grid[i] = at(lay.GridTop + i)
	}
	if kind == "chain" || kind == "phrase" || kind == "table" {
		for i, l := range grid {
			if l.cell(lay.PlayMarkerCol, 1) == ">" {
				v.PlayRow = ptr(i)
				break
			}
		}
	}
	// cursorInGrid sets the cursor fields when the cursor is on a grid row,
	// naming its column from grid g.
	cursorInGrid := func(g profile.Grid) {
		if cursor != nil && cursor.Row >= lay.GridTop && cursor.Row < lay.GridTop+lay.GridRows {
			v.CursorRow = ptr(cursor.Row - lay.GridTop)
			if c, ok := g.At(cursor.ColStart); ok {
				v.CursorColumn = ptr(c.Name)
			}
			v.CursorText = ptr(cursor.Text)
		}
	}

	if kind == "unknown" && charPicker(text, lay.CharPicker) {
		v.Kind = "charpicker"
		if cursor != nil {
			v.CursorRow, v.CursorText = ptr(cursor.Row), ptr(strings.TrimSpace(cursor.Text))
		}
		return v
	}
	if kind == "unknown" && cursor != nil {
		if choices, at, ok := pickerChoices(lines, *cursor, lay.Picker, lay.ContentCols); ok {
			v.Kind, v.Choices, v.Chosen = "picker", choices, &at
			v.CursorText = ptr(strings.TrimSpace(cursor.Text))
			return v
		}
	}

	switch kind {
	case "song", "live":
		sl := lay.Song
		if len(grid) == 0 {
			break // a layout without grid rows: nothing to read
		}
		firstOK := false
		if n, ok := HexValue(grid[0].cell(sl.RowCol, sl.RowWidth)); ok {
			v.FirstRow, firstOK = n, true
		}
		// Each track is a column named track1, track2...
		var cols []profile.Column
		for t := range sl.Tracks {
			col := sl.TrackCol + sl.TrackStride*t
			name := fmt.Sprintf("track%d", t+1)
			cols = append(cols, profile.Column{Name: name, Col: col, Width: sl.TrackWidth})
		}
		for i, l := range grid {
			row := Row{Row: v.FirstRow + i, Tracks: []string{}}
			for t := range sl.Tracks {
				col := sl.TrackCol + sl.TrackStride*t
				// A '>' just left of a track's cell marks it as playing.
				if l.cell(col-1, 1) == ">" && !slices.Contains(v.PlayingTracks, t+1) {
					v.PlayingTracks = append(v.PlayingTracks, t+1)
					if firstOK {
						if v.SongPlayRows == nil {
							v.SongPlayRows = map[int]int{}
						}
						v.SongPlayRows[t+1] = v.FirstRow + i
					}
				}
				row.Tracks = append(row.Tracks, l.cell(col, sl.TrackWidth))
			}
			// A row whose label is half drawn, or not the next one, would file
			// its cells under the wrong song row: leave it out.
			if n, ok := HexValue(l.cell(sl.RowCol, sl.RowWidth)); firstOK && ok && n == v.FirstRow+i {
				v.Rows = append(v.Rows, row)
			}
		}
		cursorInGrid(profile.Grid{Columns: cols})
		// The song cursor row is a song row, not a screen line.
		if v.CursorRow != nil {
			*v.CursorRow += v.FirstRow
		}
	case "chain", "phrase", "table":
		var g profile.Grid
		switch kind {
		case "chain":
			g = lay.Chain
		case "phrase":
			g = lay.Phrase
		default:
			g = lay.Table
		}
		for i, l := range grid {
			row := Row{Row: i, Cells: map[string]string{}}
			for _, c := range g.Columns {
				row.Cells[c.Name] = l.cell(c.Col, c.Width)
			}
			v.Rows = append(v.Rows, row)
		}
		cursorInGrid(g)
	default:
		params := ParamLayout(s, lay)
		for k, p := range params {
			v.Params[k] = p.Value
		}
		if cursor == nil && kind != "unknown" {
			cursor = blank
		}
		if cursor != nil {
			v.CursorRow = ptr(cursor.Row)
			v.CursorText = ptr(strings.TrimSpace(cursor.Text))
			// The parameter whose value starts nearest left of the cursor,
			// on its row; the larger label wins a tie. The mixer's values
			// are placed: the cursor is on one or on none (the EQ button, a
			// value the profile leaves out).
			placed := kind == "mixer" && len(lay.Mixer) > 0
			best, bestCol := "", -1
			for _, k := range slices.Sorted(maps.Keys(params)) {
				p := params[k]
				if placed && p.Col != cursor.ColStart {
					continue
				}
				if p.Row == cursor.Row && p.Col <= cursor.ColStart && p.Col >= bestCol {
					best, bestCol = k, p.Col
				}
			}
			if bestCol >= 0 {
				v.CursorColumn = ptr(best)
			}
		}
	}
	return v
}

// messageText joins the non-blank lines of the message area into one string.
func messageText(at func(int) line, area profile.Area) string {
	var parts []string
	for r := area.FirstRow; r <= area.LastRow; r++ {
		if t := strings.TrimSpace(string(at(r))); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// trackRe matches one track's entry in the track display: "1 C-4".
var trackRe = regexp.MustCompile(`^([1-8]) (\S{3})`)

// title reads the view's title: kind, number and marks.
func title(lines []line, lay *profile.Layout) (string, *int, string) {
	if len(lines) <= lay.TitleRow {
		return "unknown", nil, ""
	}
	t := string(lines[lay.TitleRow])
	if strings.HasPrefix(strings.TrimSpace(t), lay.LiveTitle) {
		return "live", nil, "" // "LIVE (SHIFT+LEFT TO EXIT)"
	}
	m := titleRe(lay).FindStringSubmatch(t)
	if m == nil {
		return "unknown", nil, ""
	}
	word := strings.TrimSpace(m[1])
	kind, ok := lay.Titles[word]
	if !ok {
		kind = strings.ToLower(word)
	}
	var number *int
	if m[2] != "" {
		n, _ := strconv.ParseInt(m[2], 16, 0)
		number = ptr(int(n))
	}
	return kind, number, m[3]
}

// titleRes caches the compiled title patterns, by pattern.
var titleRes sync.Map

// titleRe matches a title: a known word or any word in capitals, an
// optional hex number, and marks. Known titles come first, longest first.
func titleRe(lay *profile.Layout) *regexp.Regexp {
	words := slices.Collect(maps.Keys(lay.Titles))
	slices.SortFunc(words, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	var alts []string
	for _, w := range words {
		alts = append(alts, regexp.QuoteMeta(w))
	}
	alts = append(alts, `[A-Z][A-Z .]+?`)
	pattern := `^\s*(` + strings.Join(alts, "|") + `)(?:\s+([0-9A-F]{2}))?([` +
		regexp.QuoteMeta(lay.SharedMarks) + `]*)\s*$`
	if re, ok := titleRes.Load(pattern); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(pattern)
	titleRes.Store(pattern, re)
	return re
}

// HexValue reads a hex cell: '3F' is 63; '--', '---' and blanks are empty.
func HexValue(text string) (int, bool) {
	t := strings.TrimSpace(text)
	if t == "" || strings.Trim(t, "-") == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(t, 16, 0)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

// mapLevel finds the current view in the map at the bottom right: the one
// letter whose colour no other letter shares (the accent, whatever the
// theme), relative to the main row, the one with the most letters.
func mapLevel(s *raster.Screen, lay *profile.Layout) *int {
	g := s.Grid()
	type rc struct {
		r  int
		fg wire.Color
	}
	var cells []rc
	colours := map[wire.Color]int{}
	for r := lay.ViewMap.FirstRow; r <= lay.ViewMap.LastRow && r < len(g); r++ {
		for c := lay.ViewMap.FirstCol; c <= lay.ViewMap.LastCol && c < len(g[r]); c++ {
			if cell := g[r][c]; cell != nil && cell.Char != ' ' {
				cells = append(cells, rc{r, cell.FG})
				colours[cell.FG]++
			}
		}
	}
	var unique []int
	for _, c := range cells {
		if colours[c.fg] == 1 {
			unique = append(unique, c.r)
		}
	}
	if len(unique) != 1 || len(colours) != 2 {
		return nil
	}
	perRow, rows := map[int]int{}, []int{}
	for _, c := range cells {
		if perRow[c.r] == 0 {
			rows = append(rows, c.r)
		}
		perRow[c.r]++
	}
	main := rows[0]
	for _, r := range rows {
		if perRow[r] > perRow[main] {
			main = r
		}
	}
	if perRow[main] < 4 {
		return nil
	}
	return ptr(unique[0] - main)
}

// PromptText returns the question of a confirmation prompt on screen, if
// any: a line starting with OK that holds CANCEL.
func PromptText(lines []string, p profile.Prompt) *string {
	var text []string
	for _, l := range lines {
		if t := strings.TrimFunc(l, unicode.IsSpace); t != "" {
			text = append(text, t)
		}
	}
	for _, l := range text {
		if strings.HasPrefix(l, p.OK) && strings.Contains(l, p.Cancel) {
			for _, q := range text {
				if strings.HasSuffix(q, "?") {
					return ptr(q)
				}
			}
			return ptr("a confirmation prompt")
		}
	}
	return nil
}

var noteNames = []string{"C-", "C#", "D-", "D#", "E-", "F-", "F#", "G-", "G#", "A-", "A#", "B-"}

// NoteNumber reads a note: "C-4" is 48 (C-0 is 0). Octaves above 9 are
// shown in hex.
func NoteNumber(text string) (int, bool) {
	if len(text) != 3 {
		return 0, false
	}
	i := slices.Index(noteNames, text[:2])
	if i < 0 {
		return 0, false
	}
	oct, err := strconv.ParseInt(text[2:], 16, 0)
	if err != nil {
		return 0, false
	}
	return int(oct)*12 + i, true
}

// NoteName writes a note number: 48 is "C-4". A negative number has no
// name: "".
func NoteName(n int) string {
	if n < 0 {
		return ""
	}
	return fmt.Sprintf("%s%X", noteNames[n%12], n/12)
}

// pickerChoices reads the effect picker: the rows of commands around the
// cursor, and the cursor's place in them. It is the picker when the cursor
// is on such a row and a section title shows.
func pickerChoices(lines []line, cursor raster.Highlight, p profile.Picker, contentCols int) ([][]string, [2]int, bool) {
	if p.Stride == 0 || p.HeaderMark == "" || cursor.Row >= len(lines) {
		return nil, [2]int{}, false
	}
	row := func(l line) []string {
		t := strings.TrimRight(l.slice(p.FirstCol, contentCols), " ")
		if t == "" {
			return nil
		}
		var out []string
		for i := 0; i < len(t); i += p.Stride {
			w := strings.TrimSpace(t[i:min(i+p.Width, len(t))])
			if !commandRe.MatchString(w) || (i+p.Width < len(t) && t[i+p.Width] != ' ') {
				return nil
			}
			out = append(out, w)
		}
		return out
	}
	if row(lines[cursor.Row]) == nil || (cursor.ColStart-p.FirstCol)%p.Stride != 0 {
		return nil, [2]int{}, false
	}
	titled := false
	for _, l := range lines {
		if strings.HasPrefix(l.slice(p.FirstCol, contentCols), p.HeaderMark) {
			titled = true
		}
	}
	if !titled {
		return nil, [2]int{}, false
	}
	first := cursor.Row
	for first > 0 && row(lines[first-1]) != nil {
		first--
	}
	var choices [][]string
	for r := first; r < len(lines) && row(lines[r]) != nil; r++ {
		choices = append(choices, row(lines[r]))
	}
	return choices, [2]int{cursor.Row - first, (cursor.ColStart - p.FirstCol) / p.Stride}, true
}

// charPicker tells whether the character picker of names shows: a line
// with its RANDOM button and its layout switch.
func charPicker(lines []string, p profile.CharPicker) bool {
	if p.Random == "" {
		return false
	}
	for _, l := range lines {
		if !strings.Contains(l, p.Random) {
			continue
		}
		for _, layout := range p.Layouts {
			if strings.Contains(l, layout) {
				return true
			}
		}
	}
	return false
}

// MultiCell tells whether a parameter's value is several cells side by
// side, such as an FM synth's LEV/FB ("80/00 80/00 80/00 80/00", one per
// operator): it is not one value to set, nor a name to step to.
func MultiCell(value string) bool {
	words := strings.Fields(value)
	if len(words) < 2 {
		return false
	}
	for _, w := range words {
		if !cellRe.MatchString(w) {
			return false
		}
	}
	return true
}

// cellRe is one plain cell of a multi-cell value: "80", "80/00", "01.00",
// "--". Not "00PULSE" or "12%", which are one value with its unit or name.
var cellRe = regexp.MustCompile(`^(?:[0-9A-F]{2}(?:[/.][0-9A-F]{2})?|-+)$`)

// commandRe is an effect command's name.
var commandRe = regexp.MustCompile(`^[A-Z0-9]{3}$`)

// ParseNote reads a note as agents write it, in any case: the M8's own
// spelling (C-4, C#4), and also C4, D#-4 and flats (Eb4, Db-4). Octaves
// above 9 are hex, as the M8 shows them; the highest note is 127 (G-A).
func ParseNote(text string) (int, bool) {
	s := strings.ToUpper(strings.TrimSpace(text))
	if len(s) < 2 {
		return 0, false
	}
	i, ok := map[byte]int{'C': 0, 'D': 2, 'E': 4, 'F': 5, 'G': 7, 'A': 9, 'B': 11}[s[0]]
	if !ok {
		return 0, false
	}
	s = s[1:]
	switch {
	case s[0] == '#':
		i, s = i+1, s[1:]
	case s[0] == 'B' && len(s) >= 2: // a flat; a lone B is octave B
		i, s = i-1, s[1:]
	}
	s = strings.TrimPrefix(s, "-")
	if len(s) != 1 {
		return 0, false
	}
	oct, err := strconv.ParseInt(s, 16, 0)
	if err != nil {
		return 0, false
	}
	n := int(oct)*12 + i
	return n, n >= 0 && n <= 127
}
