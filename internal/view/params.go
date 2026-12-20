// Parameter screens (instruments, project, mixer...) have no grid: this file
// finds the labels and values on them.
package view

import (
	"regexp"
	"slices"
	"strings"

	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/wire"
)

// Param is a parameter on a parameter screen: where its value starts, and
// the value's text.
type Param struct {
	Row, Col int
	Value    string
}

// token is a word on a screen row: where it starts, its characters and
// its colour.
type token struct {
	col   int
	text  []rune
	color wire.Color
}

// tokens splits a grid row into words: runs of characters of one colour.
func tokens(row []*raster.Cell, maxCol int) []token {
	var out []token
	cur := -1 // index in out of the word being read
	end := -1 // its last column
	for c := 0; c < len(row) && c < maxCol; c++ {
		cell := row[c]
		if cell == nil || cell.Char == ' ' {
			cur = -1
			continue
		}
		ch := []rune(raster.Glyph(cell.Char))
		if cur >= 0 && out[cur].color == cell.FG && end == c-1 {
			out[cur].text = append(out[cur].text, ch...)
			end = c
			continue
		}
		out = append(out, token{c, ch, cell.FG})
		cur, end = len(out)-1, c
	}
	return out
}

// hexish tells whether a word is a value: '3F', '05TRIANGLE', '--',
// '120.00', '12%'; not 'DEL' or 'DEGRADE'. A word starting with two hex
// digits is a value when one of those two is a decimal digit.
func hexish(t []rune) bool {
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	isHex := func(r rune) bool { return isDigit(r) || r >= 'A' && r <= 'F' }
	startsWithHexPair := len(t) >= 2 && isHex(t[0]) && isHex(t[1])
	if startsWithHexPair && (len(t) == 2 || isDigit(t[0]) || isDigit(t[1])) {
		return true
	}
	return dashesRe.MatchString(string(t)) || numberRe.MatchString(string(t))
}

// Patterns of values (dashes, numbers) and of labels (capitals and digits).
var (
	dashesRe = regexp.MustCompile(`^-+$`)
	numberRe = regexp.MustCompile(`^[0-9.]+%?$`)
	labelRe  = regexp.MustCompile(`^[A-Z][A-Z0-9.]+$`)
	// symbolsRe is a word of symbols only, such as "<>"; dashes are values.
	symbolsRe = regexp.MustCompile(`^[^A-Za-z0-9-]+$`)
)

// ParamLayout reads a parameter screen: label -> where its value is.
//
// Labels have their own theme colour, inferred as the most common colour of
// the words at column 1, away from the cursor's row (where every word takes
// the accent colour). A word at column 1 is always a label.
func ParamLayout(s *raster.Screen, lay *profile.Layout) map[string]Param {
	blocks := false
	if len(lay.Mixer) > 0 || len(lay.Blocks) > 0 {
		text := s.Lines()
		lines := make([]line, len(text))
		for i, t := range text {
			lines[i] = line(t)
		}
		kind, _, _ := title(lines, lay)
		if kind == "mixer" && len(lay.Mixer) > 0 {
			return placedParams(lines, lay.Mixer)
		}
		blocks = slices.Contains(lay.Blocks, kind)
	}
	g := s.Grid()
	type rowToks struct {
		r    int
		toks []token
	}
	var rows []rowToks
	for r := lay.Params.FirstRow; r <= lay.Params.LastRow && r < len(g); r++ {
		rows = append(rows, rowToks{r, tokens(g[r], lay.ContentCols)})
	}
	cursorRows := map[int]bool{}
	type cellAt struct{ r, c int }
	underCursor := map[cellAt]bool{}
	for _, h := range s.Cursor() {
		cursorRows[h.Row] = true
		for c := h.ColStart; c <= h.ColEnd; c++ {
			underCursor[cellAt{h.Row, c}] = true
		}
	}
	var firsts counterColor
	for _, rt := range rows {
		if cursorRows[rt.r] {
			continue
		}
		for _, t := range rt.toks {
			if t.col == lay.Params.FirstCol {
				firsts.add(t.color)
			}
		}
	}
	labelColor, hasLabelColor := firsts.mostCommon()

	// acc collects one parameter while the rows are read: its label, where
	// the label is, and its value.
	type acc struct {
		label              string
		labelRow, labelCol int
		row, start         int
		value              string
	}
	var all []*acc
	for _, rt := range rows {
		var cur *acc // the parameter whose value the row is reading
		end := 0
		for i, t := range rt.toks {
			// nxt is the word after t, if any.
			var nxt *token
			if i+1 < len(rt.toks) {
				nxt = &rt.toks[i+1]
			}
			text := string(t.text)
			closeNext := nxt != nil && nxt.col-(t.col+len(t.text)) <= 4
			// A word after a wide gap, followed closely by a value, is a
			// label whatever its colour.
			spaced := t.col-end >= 3 && closeNext
			// On the cursor's row every word has the accent colour: a word
			// right after a complete value, itself followed by a value, is
			// the next label ('FILTER 01LOWPASS MFX 00').
			afterValue := cur != nil && cur.value != "" && closeNext && labelRe.MatchString(text)
			// nxt is never nil in beforeValue: spaced and afterValue need closeNext.
			// The cursor is on a value: its word in the labels' colour (a
			// theme whose accent is the labels' colour) is no label for that.
			inLabelColor := hasLabelColor && t.color == labelColor && !hexish(t.text) && !underCursor[cellAt{rt.r, t.col}]
			beforeValue := (spaced || afterValue) && !hexish(t.text) && hexish(nxt.text)
			// A word touching the value before it, with no space, is the rest
			// of that value even in the labels' colour: "00" "PULSE" "12%".
			touching := cur != nil && cur.start >= 0 && t.col == end
			isLabel := (t.col == lay.Params.FirstCol || inLabelColor || beforeValue) && !touching
			// A label of two words ("LIVE QUANTIZ", "TIME STATS"): the
			// second follows the first after one space, before any value. On
			// the cursor's row, where labels and values share a colour, it
			// is told by the value right after it.
			labelGoesOn := cur != nil && cur.start < 0 && t.col-end == 1 && !hexish(t.text) &&
				labelRe.MatchString(text) && (isLabel || closeNext && hexish(nxt.text))
			// A name (NAME) is free text: everything after its label on its
			// row is its value, its spaces kept ("OMM8 TEST---").
			inText := cur != nil && cur.labelRow == rt.r && slices.Contains(lay.TextParams, cur.label)
			switch {
			case inText && cur.start < 0:
				cur.start, cur.value = t.col, text
			case inText:
				cur.value += strings.Repeat(" ", t.col-end) + text
			case labelGoesOn:
				cur.label += " " + text
			case isLabel:
				cur = &acc{text, rt.r, t.col, rt.r, -1, ""}
				all = append(all, cur)
			case cur != nil && cur.value != "" && symbolsRe.MatchString(text):
				// A cell of symbols after a value is a button of its own
				// (TEMPO's tap, "<>"), not part of the value.
			case cur != nil && (cur.start < 0 || t.col-end <= 2):
				if cur.start < 0 {
					cur.start = t.col
				}
				// Words that touch on screen are one value drawn in two
				// colours ("05" "TRIANGLE" off the cursor's row): joined as
				// drawn, "05TRIANGLE", as on the cursor's row.
				switch {
				case cur.value == "":
					cur.value = text
				case t.col == end:
					cur.value += text
				default:
					cur.value += " " + text
				}
			default:
				cur = nil // a lone word far from its label: a button (LOAD, SAVE)
			}
			end = t.col + len(t.text)
		}
	}
	// On a view of blocks, a label is named after the head of its block:
	// the label at the top of the labels right above it in its column
	// ("MOD2 DEST"). Elsewhere a label shown again is named so, its first
	// showing (in reading order) keeping the bare label.
	at := map[[2]int]*acc{}
	for _, a := range all {
		at[[2]int{a.labelRow, a.labelCol}] = a
	}
	params := map[string]Param{}
	shown := map[string]bool{}
	for _, a := range all {
		name := a.label
		again := shown[a.label]
		shown[a.label] = true
		if blocks || again {
			head := a
			for r := a.labelRow - 1; at[[2]int{r, a.labelCol}] != nil; r-- {
				head = at[[2]int{r, a.labelCol}]
			}
			if head != a {
				name = head.label + " " + a.label
			}
		}
		if _, taken := params[name]; a.start >= 0 && !taken {
			params[name] = Param{a.row, a.start, a.value}
		}
	}
	return params
}

// counterColor counts colours; the first seen wins a tie.
type counterColor struct {
	n     map[wire.Color]int
	order []wire.Color
}

// add counts one more use of colour k.
func (c *counterColor) add(k wire.Color) {
	if c.n == nil {
		c.n = map[wire.Color]int{}
	}
	if c.n[k] == 0 {
		c.order = append(c.order, k)
	}
	c.n[k]++
}

// mostCommon returns the colour counted most; false when none was counted.
func (c *counterColor) mostCommon() (wire.Color, bool) {
	var best wire.Color
	top := 0
	for _, k := range c.order {
		if c.n[k] > top {
			best, top = k, c.n[k]
		}
	}
	return best, top > 0
}

// placedParams reads values at the places the profile gives (the mixer).
// A value not drawn yet is "".
func placedParams(lines []line, cells []profile.Cell) map[string]Param {
	params := map[string]Param{}
	for _, c := range cells {
		value := ""
		if c.Row < len(lines) {
			value = strings.TrimSpace(lines[c.Row].cell(c.Col, c.Width))
		}
		params[c.Name] = Param{c.Row, c.Col, value}
	}
	return params
}
