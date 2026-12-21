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
	// Blank: the title row shows nothing, as between two views, when the
	// M8 has cleared the screen and not drawn the next one yet. Such a
	// screen is "unknown" but stands for no view.
	Blank bool `json:"blank,omitempty"`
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
	// SongMarks are the song rows of tracks with more than one marker, in
	// order: in live mode a cued row's marker blinks beside the playing
	// one's, in the same colour, until the cue starts. Those tracks are
	// not in SongPlayRows: one screen can't tell which marker plays.
	SongMarks map[int][]int `json:"song_marks,omitempty"`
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

// Summary is one line for messages: "PHRASE 03, cursor row 4 note 'C-4'",
// "SONG, cursor row 31 (1F) track2 '01'". The row is decimal, as m8_state
// gives it; on a grid or a list its hex follows, as the other tools take
// it, when it reads otherwise. A cursor with no column, or no text, shows
// none.
func (v View) Summary() string {
	name := strings.ToUpper(v.Kind)
	if v.Number != nil {
		name += fmt.Sprintf(" %02X", *v.Number)
	}
	cur := []string{"?"}
	if v.CursorRow != nil {
		cur[0] = fmt.Sprintf("row %d", *v.CursorRow)
		if len(v.Rows) > 0 {
			format := "%02X"
			switch v.Kind {
			case "chain", "phrase", "table", "groove":
				format = "%X"
			}
			if h := fmt.Sprintf(format, *v.CursorRow); h != fmt.Sprint(*v.CursorRow) {
				cur[0] += " (" + h + ")"
			}
		}
	}
	if v.CursorColumn != nil {
		cur = append(cur, *v.CursorColumn)
	}
	if v.CursorText != nil {
		cur = append(cur, raster.Quote(*v.CursorText))
	}
	return fmt.Sprintf("%s, cursor %s", name, strings.Join(cur, " "))
}

// ptr returns a pointer to a copy of v, for the optional fields of View.
func ptr[T any](v T) *T { return &v }

// line is a screen line as runes: columns are characters, and '¤' is one.
type line []rune

// cell returns width characters from column col, padded with spaces when
// the line is shorter or col is off it, so callers need no bounds checks.
func (l line) cell(col, width int) string {
	if col < 0 || len(l) <= col {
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
	lines := toLines(text)
	kind, number, marks := title(lines, lay)
	v := View{
		Kind: kind, Number: number, Shared: marks != "", Marks: marks,
		Rows: []Row{}, Params: map[string]string{}, NowPlaying: trackDisplay(lines, lay.TrackDisplay),
		PlayingTracks: []int{},
	}
	v.Blank = len(lines) <= lay.TitleRow || strings.TrimSpace(string(lines[lay.TitleRow])) == ""
	v.MapLevel = mapLevel(s, lay)
	v.Prompt = PromptText(text, lay.Prompt)
	v.Message = messageText(lines, lay.Message, lay.ViewMap)
	cursor, blank := findCursor(s.Cursor())

	// The pickers have no title: they are told by what they show.
	if kind == "unknown" && charPicker(text, lay.CharPicker) {
		v.Kind = "charpicker"
		if cursor != nil {
			v.CursorRow, v.CursorText = ptr(cursor.Row), ptr(strings.TrimSpace(cursor.Text))
		}
		return v
	}
	if kind == "unknown" && cursor != nil {
		if choices, chosen, ok := pickerChoices(lines, *cursor, lay.Picker, lay.ContentCols); ok {
			v.Kind, v.Choices, v.Chosen = "picker", choices, &chosen
			v.CursorText = ptr(strings.TrimSpace(cursor.Text))
			return v
		}
	}

	switch kind {
	case "song", "live":
		readSong(&v, gridLines(lines, lay), cursor, lay)
	case "chain":
		readGrid(&v, gridLines(lines, lay), cursor, lay, lay.Chain)
	case "phrase":
		readGrid(&v, gridLines(lines, lay), cursor, lay, lay.Phrase)
	case "table":
		readGrid(&v, gridLines(lines, lay), cursor, lay, lay.Table)
	case "groove":
		readGrid(&v, gridLines(lines, lay), cursor, lay, lay.Groove)
	default:
		if list, ok := lay.Lists[kind]; ok {
			readList(&v, gridLines(lines, lay), cursor, lay, list.Grid)
			break
		}
		// A cursor on a blank (a space in a name) has no text: on a known
		// parameter view a lone highlight is still the cursor.
		if cursor == nil && kind != "unknown" {
			cursor = blank
		}
		readParams(&v, s, cursor, lay)
	}
	return v
}

// toLines turns screen text into lines of runes.
func toLines(text []string) []line {
	lines := make([]line, len(text))
	for i, t := range text {
		lines[i] = line(t)
	}
	return lines
}

// lineAt returns screen line r, or nil when the row is off the screen.
func lineAt(lines []line, r int) line {
	if r >= 0 && r < len(lines) {
		return lines[r]
	}
	return nil
}

// gridLines returns the lines of the grid area, where the song, chain,
// phrase or table rows are; nil for rows off the screen.
func gridLines(lines []line, lay *profile.Layout) []line {
	grid := make([]line, lay.GridRows)
	for i := range grid {
		grid[i] = lineAt(lines, lay.GridTop+i)
	}
	return grid
}

// findCursor returns the cursor: the first highlight with text under it.
// When there is none and only one highlight shows, that one is returned as
// blank: a cursor on a space, which a parameter view can still use.
func findCursor(highlights []raster.Highlight) (cursor, blank *raster.Highlight) {
	for i, h := range highlights {
		if strings.TrimSpace(h.Text) != "" {
			return &highlights[i], nil
		}
	}
	if len(highlights) == 1 {
		return nil, &highlights[0]
	}
	return nil, nil
}

// trackDisplay reads the note each track shows ("1 C-4") in the track
// display, right of every main view: track (1-8) -> note, for the tracks
// that show one.
func trackDisplay(lines []line, td profile.Area) map[int]string {
	notes := map[int]string{}
	for t := 0; t <= td.LastRow-td.FirstRow; t++ {
		m := trackRe.FindStringSubmatch(lineAt(lines, td.FirstRow+t).slice(td.FirstCol, td.LastCol+1))
		if m == nil {
			continue
		}
		// A line whose number is not its track's is half drawn, or not the
		// track display at all.
		if n, _ := strconv.Atoi(m[1]); n == t+1 && m[2] != "---" {
			notes[t+1] = m[2]
		}
	}
	return notes
}

// gridCursor sets the cursor fields of v when the cursor is on a grid row,
// naming its column from g. The row is the grid's, not the screen's.
func gridCursor(v *View, cursor *raster.Highlight, lay *profile.Layout, g profile.Grid) {
	if cursor == nil || cursor.Row < lay.GridTop || cursor.Row >= lay.GridTop+lay.GridRows {
		return
	}
	v.CursorRow = ptr(cursor.Row - lay.GridTop)
	if c, ok := g.At(cursor.ColStart); ok {
		v.CursorColumn = ptr(c.Name)
	}
	v.CursorText = ptr(cursor.Text)
}

// readSong reads the song (or live) view: each row's chain per track, the
// play markers, and the cursor, whose row is a song row.
func readSong(v *View, grid []line, cursor *raster.Highlight, lay *profile.Layout) {
	sl := lay.Song
	if len(grid) == 0 {
		return // a layout without grid rows: nothing to read
	}
	firstOK := false
	if n, ok := HexValue(grid[0].cell(sl.RowCol, sl.RowWidth)); ok {
		v.FirstRow, firstOK = n, true
	}
	// Each track is a column named track1, track2...
	cols := make([]profile.Column, sl.Tracks)
	for t := range cols {
		cols[t] = profile.Column{Name: fmt.Sprintf("track%d", t+1), Col: sl.TrackCol + sl.TrackStride*t, Width: sl.TrackWidth}
	}
	marks := map[int][]int{} // track -> the song rows with its marker
	for i, l := range grid {
		row := Row{Row: v.FirstRow + i, Tracks: []string{}}
		for t, col := range cols {
			// A '>' just left of a track's cell marks it as playing, or the
			// row as cued in live mode (md/protocol-notes.md).
			if l.cell(col.Col-1, 1) == ">" {
				if !slices.Contains(v.PlayingTracks, t+1) {
					v.PlayingTracks = append(v.PlayingTracks, t+1)
				}
				if firstOK {
					marks[t+1] = append(marks[t+1], v.FirstRow+i)
				}
			}
			row.Tracks = append(row.Tracks, l.cell(col.Col, col.Width))
		}
		// A row whose label is half drawn, or not the next one, would file
		// its cells under the wrong song row: leave it out.
		if n, ok := HexValue(l.cell(sl.RowCol, sl.RowWidth)); firstOK && ok && n == v.FirstRow+i {
			v.Rows = append(v.Rows, row)
		}
	}
	// One marker is the playing row. Two or more are the playing row and a
	// cued one, drawn alike: the model tells them apart (SongMarks).
	for t, rows := range marks {
		if len(rows) == 1 {
			if v.SongPlayRows == nil {
				v.SongPlayRows = map[int]int{}
			}
			v.SongPlayRows[t] = rows[0]
			continue
		}
		if v.SongMarks == nil {
			v.SongMarks = map[int][]int{}
		}
		v.SongMarks[t] = rows
	}
	gridCursor(v, cursor, lay, profile.Grid{Columns: cols})
	if v.CursorRow != nil {
		*v.CursorRow += v.FirstRow
	}
}

// readGrid reads a chain, phrase or table view laid out as g: its rows,
// the playing row and the cursor.
func readGrid(v *View, grid []line, cursor *raster.Highlight, lay *profile.Layout, g profile.Grid) {
	for i, l := range grid {
		if l.cell(lay.PlayMarkerCol, 1) == ">" {
			v.PlayRow = ptr(i)
			break
		}
	}
	for i, l := range grid {
		row := Row{Row: i, Cells: map[string]string{}}
		for _, c := range g.Columns {
			row.Cells[c.Name] = l.cell(c.Col, c.Width)
		}
		v.Rows = append(v.Rows, row)
	}
	gridCursor(v, cursor, lay, g)
}

// readList reads a list view (the instrument pool, the MIDI mappings): a
// row per number, numbered at the song view's row column, and the cursor,
// whose row is a number.
func readList(v *View, grid []line, cursor *raster.Highlight, lay *profile.Layout, g profile.Grid) {
	sl := lay.Song
	if len(grid) == 0 {
		return
	}
	n, ok := HexValue(grid[0].cell(sl.RowCol, sl.RowWidth))
	if !ok {
		return // half drawn
	}
	v.FirstRow = n
	for i, l := range grid {
		// A row whose number is half drawn, or not the next one, would
		// file its cells under the wrong number: leave it out.
		if n, ok := HexValue(l.cell(sl.RowCol, sl.RowWidth)); !ok || n != v.FirstRow+i {
			continue
		}
		row := Row{Row: v.FirstRow + i, Cells: map[string]string{}}
		for _, c := range g.Columns {
			row.Cells[c.Name] = l.cell(c.Col, c.Width)
		}
		v.Rows = append(v.Rows, row)
	}
	gridCursor(v, cursor, lay, g)
	if v.CursorRow != nil {
		*v.CursorRow += v.FirstRow
	}
}

// readParams reads a parameter view (instrument, project, mixer...): its
// parameters, and the one under the cursor.
func readParams(v *View, s *raster.Screen, cursor *raster.Highlight, lay *profile.Layout) {
	params := ParamLayout(s, lay)
	for k, p := range params {
		v.Params[k] = p.Value
	}
	if cursor == nil {
		return
	}
	v.CursorRow = ptr(cursor.Row)
	v.CursorText = ptr(strings.TrimSpace(cursor.Text))
	// The parameter whose value starts nearest left of the cursor, on its
	// row; the larger label wins a tie (labels are tried in order). The
	// values of the views the profile places (mixer, effect settings,
	// scale) are where it says: the cursor is on one, when it starts within
	// its cell (a scale OFFSET's cell has the sign left of the cursor), or
	// on none (an EQ button, a value the profile leaves out).
	cells := lay.Placed[v.Kind]
	placed := len(cells) > 0
	best, bestCol := "", -1
	for _, k := range slices.Sorted(maps.Keys(params)) {
		p := params[k]
		if placed && !slices.ContainsFunc(cells, func(c profile.Cell) bool {
			return c.Row == p.Row && c.Col == p.Col && c.Col <= cursor.ColStart && cursor.ColStart < c.Col+max(c.Width, 1)
		}) {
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

// messageText joins the non-blank lines of the message area into one string.
// Where the view map reaches into the area, its columns are left out: its X
// below the mixer and the effect settings is no message.
func messageText(lines []line, area, viewMap profile.Area) string {
	var parts []string
	for r := area.FirstRow; r <= area.LastRow; r++ {
		l := lineAt(lines, r)
		if r >= viewMap.FirstRow && r <= viewMap.LastRow && len(l) > viewMap.FirstCol {
			l = l[:viewMap.FirstCol]
		}
		if t := strings.TrimSpace(string(l)); t != "" {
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
	type letter struct {
		r  int
		fg wire.Color
	}
	var cells []letter
	colours := map[wire.Color]int{}
	for r := lay.ViewMap.FirstRow; r <= lay.ViewMap.LastRow && r < len(g); r++ {
		for c := lay.ViewMap.FirstCol; c <= lay.ViewMap.LastCol && c < len(g[r]); c++ {
			if cell := g[r][c]; cell != nil && cell.Char != ' ' {
				cells = append(cells, letter{r, cell.FG})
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
	// One letter in the accent, all the others in one colour: anything else
	// is not the map (a theme whose accent is its text colour, a half drawn map).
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
	mainRow := rows[0]
	for _, r := range rows {
		if perRow[r] > perRow[mainRow] {
			mainRow = r
		}
	}
	// The main row names several views: fewer letters are not the map.
	if perRow[mainRow] < 4 {
		return nil
	}
	return ptr(unique[0] - mainRow)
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

// noteNames are the names of the notes in an octave, as the M8 writes them.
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
var cellRe = regexp.MustCompile(`^(?:[0-9A-F]{2}(?:[/.]?[0-9A-F]{2})?>?|-+)$`)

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
