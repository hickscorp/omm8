// Package raster rebuilds the M8's display as a grid of characters from its
// draw commands.
//
// The M8 draws almost all of its interface with characters on a fixed grid.
// The screen keeps the last character drawn at each position, erases those
// a background-coloured rectangle covers, and keeps other rectangles
// (cursor corners, selections, meters) to find the cursor.
//
// The grid comes from the profile's font. When the font is unknown, it is
// inferred from the positions characters are drawn at.
package raster

import (
	"cmp"
	"image"
	"math"
	"slices"
	"strings"

	"omm8/internal/profile"
	"omm8/internal/wire"
)

// maxRects bounds the rectangles kept; the oldest goes first.
const maxRects = 4000

// Config is what the screen needs from the profile.
type Config struct {
	// Size of the display in pixels.
	Size image.Point
	// Cell and Origin of the character grid; a zero Cell means unknown, and
	// the grid is inferred.
	Cell, Origin image.Point
	// Cursor tells how the cursor is drawn.
	Cursor profile.Cursor
}

// defaultCell is the guess before anything is known: the fallback
// profile's font.
var defaultCell = profile.Fallback().Font.Cell

// ConfigFor returns the screen configuration of a profile.
func ConfigFor(p profile.Profile) Config {
	size := p.Hardware.Screen
	if size == (image.Point{}) {
		// Unknown hardware: assume the fallback model's screen.
		size = profile.Fallback().Hardware.Screen
	}
	return Config{Size: size, Cell: p.Font.Cell, Origin: p.Font.Origin, Cursor: p.Hardware.Cursor}
}

// DefaultConfig is used until the M8 sends its SystemInfo.
func DefaultConfig() Config { return ConfigFor(profile.Fallback()) }

// Metrics is the character grid: col = (x - X0) / CW, row = (y - Y0) / RH.
type Metrics struct {
	CW, RH, X0, Y0 int
}

// Cell is one drawn character.
type Cell struct {
	Char   byte
	FG, BG wire.Color
}

// pt is a pixel position.
type pt struct{ x, y int }

// rectKey is a rectangle in pixels: its top left corner and its size.
type rectKey struct{ x, y, w, h int }

// Highlight is a run of cells on one row: the cursor, or text in the
// accent colour.
type Highlight struct {
	Row, ColStart, ColEnd int // ColEnd included
	Color                 wire.Color
	Text                  string
}

// Screen is the M8's display, rebuilt from draw commands. It is not safe
// for concurrent use: the connection owns it and publishes copies.
type Screen struct {
	cfg   Config
	chars *omap[pt, Cell]
	rects *omap[rectKey, wire.Color]
	bg    wire.Color
	hasBG bool

	// Info is the last SystemInfo, and Profile its resolution.
	Info    *wire.SystemInfo
	Profile *profile.Profile
	// Waveform and Joypad are the last ones received.
	Waveform *wire.Waveform
	Joypad   *wire.Joypad
	// Version changes on every character or rectangle change.
	Version int
	// Clears counts full-screen clears (a redraw starts with one).
	Clears int
	// UnknownGlyphs counts characters outside printable ASCII.
	UnknownGlyphs map[byte]int

	lastMetrics Metrics
	accent      wire.Color
	hasAccent   bool
}

// NewScreen returns an empty screen.
func NewScreen(cfg Config) *Screen {
	s := &Screen{
		chars:         newOmap[pt, Cell](),
		rects:         newOmap[rectKey, wire.Color](),
		UnknownGlyphs: map[byte]int{},
	}
	s.Configure(cfg)
	return s
}

// Configure changes the screen's configuration (a new profile).
func (s *Screen) Configure(cfg Config) {
	s.cfg = cfg
	s.lastMetrics = Metrics{defaultCell.X, defaultCell.Y, 0, 0}
	if cfg.Cell != (image.Point{}) {
		s.lastMetrics = Metrics{cfg.Cell.X, cfg.Cell.Y, cfg.Origin.X, cfg.Origin.Y}
	}
}

// Size is the display size in pixels.
func (s *Screen) Size() image.Point { return s.cfg.Size }

// Clear forgets every character and rectangle.
func (s *Screen) Clear() {
	s.chars.Clear()
	s.rects.Clear()
	s.Version++
}

// Apply updates the screen with one packet.
func (s *Screen) Apply(p wire.Packet) {
	switch p := p.(type) {
	case wire.DrawChar:
		s.drawChar(p)
	case wire.DrawRect:
		s.drawRect(p)
	case wire.Waveform:
		s.Waveform = &p
	case wire.Joypad:
		s.Joypad = &p
	case wire.SystemInfo:
		if s.Info == nil || *s.Info != p {
			s.Info = &p
			prof := profile.Resolve(p)
			s.Profile = &prof
			s.Configure(ConfigFor(prof))
			s.Clear()
		}
	}
}

// CellAt is the character drawn at pixel (x, y), if any.
func (s *Screen) CellAt(x, y int) (Cell, bool) { return s.chars.Get(pt{x, y}) }

// drawChar keeps the character at its position, replacing an older one.
func (s *Screen) drawChar(c wire.DrawChar) {
	if c.Char < 32 || c.Char >= 127 {
		s.UnknownGlyphs[c.Char]++
	}
	s.chars.Set(pt{c.X, c.Y}, Cell{c.Char, c.FG, c.BG})
	s.Version++
}

// drawRect applies a rectangle: a screen clear, an erase in the background
// colour, or a mark to keep (cursor corners, selections, meters).
func (s *Screen) drawRect(r wire.DrawRect) {
	sw, sh := s.cfg.Size.X, s.cfg.Size.Y
	full := r.X <= 0 && r.Y <= 0 && r.W >= sw && r.H >= sh
	// Before the background colour is known, a rectangle covering nearly
	// all of the screen is taken for a clear too.
	nearlyFull := !s.hasBG && float64(r.W*r.H) >= float64(sw*sh)*0.9
	if full || nearlyFull {
		s.bg, s.hasBG = r.Color, true
		s.Clears++
		s.Clear()
		return
	}
	x1, y1 := r.X+r.W, r.Y+r.H
	if s.hasBG && r.Color == s.bg {
		// Erase characters whose glyph centre is inside. Tiny rectangles
		// erase cursor corners: they never erase text.
		if r.W*r.H > s.cfg.Cursor.TinyArea {
			m := s.lastMetrics
			cx, cy := m.CW/2, m.RH/2
			s.chars.DeleteFunc(func(k pt, _ Cell) bool {
				return r.X <= k.x+cx && k.x+cx < x1 && r.Y <= k.y+cy && k.y+cy < y1
			})
		}
		// ... and the part of every rectangle it covers.
		s.erase(rectKey{r.X, r.Y, r.W, r.H})
	} else {
		if s.rects.Len() >= maxRects {
			if k, ok := s.rects.First(); ok {
				s.rects.Delete(k)
			}
		}
		s.rects.Set(rectKey{r.X, r.Y, r.W, r.H}, r.Color)
	}
	s.Version++
}

// erase takes a background-coloured rectangle off the rectangles kept: one
// fully inside goes, one it overlaps keeps only what is left outside it, in
// its place. The M8 wipes a view one pixel row at a time, so without the
// cut a separator line or a curve crossing those rows stayed behind on the
// next view, where the browser drew it.
func (s *Screen) erase(e rectKey) {
	ex1, ey1 := e.x+e.w, e.y+e.h
	cut := false
	s.rects.All(func(k rectKey, _ wire.Color) bool {
		cut = k.x < ex1 && e.x < k.x+k.w && k.y < ey1 && e.y < k.y+k.h
		return !cut
	})
	if !cut {
		return
	}
	kept := newOmap[rectKey, wire.Color]()
	s.rects.All(func(k rectKey, c wire.Color) bool {
		for _, p := range k.minus(e) {
			kept.Set(p, c)
		}
		return true
	})
	for kept.Len() > maxRects {
		k, _ := kept.First()
		kept.Delete(k)
	}
	s.rects = kept
}

// minus is what is left of k outside e: k itself when they don't overlap,
// else up to four rectangles (above, below, left and right of e).
func (k rectKey) minus(e rectKey) []rectKey {
	kx1, ky1 := k.x+k.w, k.y+k.h
	ex1, ey1 := e.x+e.w, e.y+e.h
	if k.x >= ex1 || e.x >= kx1 || k.y >= ey1 || e.y >= ky1 {
		return []rectKey{k}
	}
	// The overlap.
	x0, y0, x1, y1 := max(k.x, e.x), max(k.y, e.y), min(kx1, ex1), min(ky1, ey1)
	var out []rectKey
	if y0 > k.y {
		out = append(out, rectKey{k.x, k.y, k.w, y0 - k.y})
	}
	if x0 > k.x {
		out = append(out, rectKey{k.x, y0, x0 - k.x, y1 - y0})
	}
	if kx1 > x1 {
		out = append(out, rectKey{x1, y0, kx1 - x1, y1 - y0})
	}
	if ky1 > y1 {
		out = append(out, rectKey{k.x, y1, k.w, ky1 - y1})
	}
	return out
}

// Metrics returns the character grid: the profile's font, or inferred from
// the drawing. False when it is unknown and nothing is drawn.
func (s *Screen) Metrics() (Metrics, bool) {
	if s.cfg.Cell != (image.Point{}) {
		return s.lastMetrics, true
	}
	if s.chars.Len() == 0 {
		return Metrics{}, false
	}
	var xs, ys []int
	s.chars.All(func(k pt, _ Cell) bool {
		xs, ys = append(xs, k.x), append(ys, k.y)
		return true
	})
	cw, ok := step(xs)
	if !ok {
		cw = s.lastMetrics.CW
	}
	rh, ok := step(ys)
	if !ok {
		rh = s.lastMetrics.RH
	}
	s.lastMetrics = Metrics{cw, rh, origin(xs, cw), origin(ys, rh)}
	return s.lastMetrics, true
}

// cellAt returns the grid cell of a pixel position. Halves round to even.
func (m Metrics) cellAt(x, y int) (row, col int) {
	return int(math.RoundToEven(float64(y-m.Y0) / float64(m.RH))),
		int(math.RoundToEven(float64(x-m.X0) / float64(m.CW)))
}

// Grid returns the cells by row and column; nil where nothing is drawn.
func (s *Screen) Grid() [][]*Cell {
	m, ok := s.Metrics()
	if !ok || s.chars.Len() == 0 {
		return nil
	}
	// The grid is at least the screen's size, and grows to hold characters
	// drawn beyond it.
	rows, cols := s.cfg.Size.Y/m.RH, s.cfg.Size.X/m.CW
	type placed struct {
		p pt
		c Cell
	}
	var all []placed
	s.chars.All(func(k pt, c Cell) bool {
		r, col := m.cellAt(k.x, k.y)
		rows, cols = max(rows, r+1), max(cols, col+1)
		all = append(all, placed{k, c})
		return true
	})
	g := make([][]*Cell, rows)
	for i := range g {
		g[i] = make([]*Cell, cols)
	}
	// In (y, x) order, so a misaligned character never hides an aligned one.
	sortPlaced(all, func(a placed) (int, int) { return a.p.y, a.p.x })
	for i := range all {
		r, c := m.cellAt(all[i].p.x, all[i].p.y)
		if r >= 0 && r < rows && c >= 0 && c < cols {
			g[r][c] = &all[i].c
		}
	}
	return g
}

// Glyph is how a character shows in text: printable ASCII, or '¤'.
func Glyph(ch byte) string {
	if ch >= 32 && ch < 127 {
		return string(rune(ch))
	}
	return "¤"
}

// Lines returns the screen as text, without trailing blanks.
func (s *Screen) Lines() []string {
	var out []string
	for _, row := range s.Grid() {
		var b strings.Builder
		for _, c := range row {
			if c != nil {
				b.WriteString(Glyph(c.Char))
			} else {
				b.WriteByte(' ')
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Text is the screen as one string.
func (s *Screen) Text() string { return strings.Join(s.Lines(), "\n") }

// box is a pixel rectangle, the end excluded.
type box struct{ x0, y0, x1, y1 int }

// cellsIn returns the grid cells whose centre is inside a pixel box.
func (s *Screen) cellsIn(m Metrics, b box) []rc {
	var out []rc
	for r := 0; r < s.cfg.Size.Y/m.RH+2; r++ {
		cy := m.Y0 + r*m.RH + m.RH/2
		if cy < b.y0 || cy >= b.y1 {
			continue
		}
		for c := 0; c < s.cfg.Size.X/m.CW+1; c++ {
			cx := m.X0 + c*m.CW + m.CW/2
			if b.x0 <= cx && cx < b.x1 {
				out = append(out, rc{r, c})
			}
		}
	}
	return out
}

// rc is a grid position: row and column.
type rc struct{ r, c int }

// cursorBoxes returns the pixel boxes framed by corner brackets: four bars
// of one colour at the corners of a rectangle. Other bars of that colour
// are no cursor: an EQ editor draws its curve in the cursor's colour, with
// bars of the same size here and there.
func (s *Screen) cursorBoxes() []box {
	bar := s.cfg.Cursor.Bar
	// Group the bars by colour, in the order the colours first appeared.
	barsByColor := newOmap[wire.Color, []rectKey]()
	s.rects.All(func(k rectKey, c wire.Color) bool {
		if k.w == bar.X && k.h == bar.Y {
			bars, _ := barsByColor.Get(c)
			barsByColor.Set(c, append(bars, k))
		}
		return true
	})
	var boxes []box
	barsByColor.All(func(_ wire.Color, bars []rectKey) bool {
		boxes = append(boxes, bracketed(bars)...)
		return true
	})
	return boxes
}

// bracketed finds the rectangles whose four corners are bars of one
// colour, from the top left: each the smallest from its top-left bar, and
// each bar in one rectangle at most.
func bracketed(bars []rectKey) []box {
	sorted := slices.Clone(bars)
	slices.SortFunc(sorted, func(a, b rectKey) int { return cmp.Or(a.y-b.y, a.x-b.x) })
	// The bars by place, and by row and column, so a screen with many
	// bars of one colour is searched quickly.
	at := map[[2]int]rectKey{}
	byY, byX := map[int][]rectKey{}, map[int][]rectKey{}
	for _, k := range sorted {
		at[[2]int{k.x, k.y}] = k
		byY[k.y] = append(byY[k.y], k)
		byX[k.x] = append(byX[k.x], k)
	}
	used := map[[2]int]bool{}
	var boxes []box
	for _, tl := range sorted {
		if used[[2]int{tl.x, tl.y}] {
			continue
		}
		best := box{x1: math.MaxInt, y1: math.MaxInt}
		var corners [][2]int
		for _, tr := range byY[tl.y] {
			if tr.x <= tl.x || used[[2]int{tr.x, tr.y}] {
				continue
			}
			for _, bl := range byX[tl.x] {
				br, ok := at[[2]int{tr.x, bl.y}]
				if bl.y <= tl.y || !ok || used[[2]int{bl.x, bl.y}] || used[[2]int{br.x, br.y}] {
					continue
				}
				if b := (box{tl.x, tl.y, br.x + br.w, br.y + br.h}); b.x1 < best.x1 || b.x1 == best.x1 && b.y1 < best.y1 {
					best, corners = b, [][2]int{{tl.x, tl.y}, {tr.x, tr.y}, {bl.x, bl.y}, {br.x, br.y}}
				}
			}
		}
		if corners != nil {
			for _, c := range corners {
				used[c] = true
			}
			boxes = append(boxes, best)
		}
	}
	return boxes
}

// hasStyle tells whether the hardware draws its cursor in this style.
func (s *Screen) hasStyle(st profile.CursorStyle) bool {
	return slices.Contains(s.cfg.Cursor.Styles, st)
}

// runs joins cells into runs of one colour on one row, with their text.
func (s *Screen) runs(cells *omap[rc, wire.Color]) []Highlight {
	g := s.Grid()
	var keys []rc
	cells.All(func(k rc, _ wire.Color) bool {
		keys = append(keys, k)
		return true
	})
	sortRC(keys)
	var out []Highlight
	for _, k := range keys {
		color, _ := cells.Get(k)
		if n := len(out); n > 0 && out[n-1].Row == k.r && out[n-1].ColEnd == k.c-1 && out[n-1].Color == color {
			out[n-1].ColEnd = k.c
			continue
		}
		out = append(out, Highlight{Row: k.r, ColStart: k.c, ColEnd: k.c, Color: color})
	}
	for i := range out {
		h := &out[i]
		var row []*Cell
		if h.Row < len(g) {
			row = g[h.Row]
		}
		var b strings.Builder
		for c := h.ColStart; c <= h.ColEnd; c++ {
			if c < len(row) && row[c] != nil {
				b.WriteString(Glyph(row[c].Char))
			} else {
				b.WriteByte(' ')
			}
		}
		h.Text = b.String()
	}
	return out
}

// Cursor returns the cells inside the cursor's brackets, or drawn on a
// highlight background.
func (s *Screen) Cursor() []Highlight {
	m, ok := s.Metrics()
	if !ok || s.chars.Len() == 0 {
		return nil
	}
	cells := newOmap[rc, wire.Color]()
	if s.hasStyle(profile.CursorBrackets) {
		for _, b := range s.cursorBoxes() {
			for _, k := range s.cellsIn(m, b) {
				cells.Set(k, wire.Color{})
			}
		}
	}
	if s.hasStyle(profile.CursorBackground) {
		bg := s.bg
		if !s.hasBG {
			var cnt Counter[wire.Color]
			s.chars.All(func(_ pt, c Cell) bool { cnt.Add(c.BG); return true })
			bg, _ = cnt.MostCommon()
		}
		s.chars.All(func(k pt, c Cell) bool {
			if c.BG != c.FG && c.BG != bg {
				r, col := m.cellAt(k.x, k.y)
				cells.Set(rc{r, col}, c.BG)
			}
			return true
		})
	}
	return s.runs(cells)
}

// inside returns the set of cells the highlights cover.
func inside(hs []Highlight) map[rc]bool {
	in := map[rc]bool{}
	for _, h := range hs {
		for c := h.ColStart; c <= h.ColEnd; c++ {
			in[rc{h.Row, c}] = true
		}
	}
	return in
}

// AccentColor is the text colour of the cursor's cells: the theme's
// "selected" colour. It is remembered from the last time the cursor was
// found.
func (s *Screen) AccentColor() (wire.Color, bool) {
	return s.accentColor(inside(s.Cursor()))
}

// accentColor is AccentColor for cursor cells already found.
func (s *Screen) accentColor(in map[rc]bool) (wire.Color, bool) {
	m, ok := s.Metrics()
	if !ok || s.chars.Len() == 0 { // a cleared screen has no accent
		return wire.Color{}, false
	}
	var cnt Counter[wire.Color]
	s.chars.All(func(k pt, c Cell) bool {
		if r, col := m.cellAt(k.x, k.y); c.Char != ' ' && in[rc{r, col}] {
			cnt.Add(c.FG)
		}
		return true
	})
	if c, ok := cnt.MostCommon(); ok {
		s.accent, s.hasAccent = c, true
	}
	return s.accent, s.hasAccent
}

// Accents returns the runs of text in the accent colour outside the cursor:
// the current row, the current view in the map, playing positions...
func (s *Screen) Accents() []Highlight {
	m, ok := s.Metrics()
	in := inside(s.Cursor())
	accent, has := s.accentColor(in)
	if !ok || !has {
		return nil
	}
	cells := newOmap[rc, wire.Color]()
	text := 0
	s.chars.All(func(k pt, c Cell) bool {
		if c.Char != ' ' {
			text++
		}
		if c.FG == accent && c.Char != ' ' {
			r, col := m.cellAt(k.x, k.y)
			cells.Set(rc{r, col}, accent)
		}
		return true
	})
	cells.DeleteFunc(func(k rc, _ wire.Color) bool { return in[k] })
	// A theme whose accent is the text's colour accents nothing: most of
	// the text would be listed. (A prompt, all in the accent but short,
	// keeps its accents.)
	if cells.Len() > 80 && cells.Len()*2 > text {
		return nil
	}
	var out []Highlight
	for _, h := range s.runs(cells) {
		if strings.TrimSpace(h.Text) != "" {
			out = append(out, h)
		}
	}
	return out
}

// BG is the background colour, once a clear has shown it.
func (s *Screen) BG() (wire.Color, bool) { return s.bg, s.hasBG }

// Chars calls f for each drawn character, oldest first.
func (s *Screen) Chars(f func(x, y int, c Cell) bool) {
	s.chars.All(func(k pt, c Cell) bool { return f(k.x, k.y, c) })
}

// FallbackName describes the profile assumed before the M8 says what it is.
func FallbackName() string { return profile.Fallback().String() }

// Rects calls f for each rectangle kept (cursor corners, bars, meters),
// oldest first, until f returns false.
func (s *Screen) Rects(f func(x, y, w, h int, c wire.Color) bool) {
	s.rects.All(func(k rectKey, c wire.Color) bool { return f(k.x, k.y, k.w, k.h, c) })
}

// CharCount is how many characters are on screen.
func (s *Screen) CharCount() int { return s.chars.Len() }
