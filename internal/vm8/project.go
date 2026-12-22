package vm8

import (
	"fmt"
	"strings"

	"omm8/internal/wire"
)

// The project view, as seen on a Model:02 with firmware 6.6.5: shift+up
// from the song view. TEMPO is two decimal cells (the beats per minute and
// their hundredths) and a tap button; edit+left/right steps by 1,
// edit+up/down by 10. TRANSPOSE, GROOVE, SCALE and LIVE QUANTIZ are hex
// numbers, with a name after the last three. Of the rows below, MIDI
// (SETTINGS opens nothing here, MAPPINGS the mappings), NAME and PROJECT
// LOAD SAVE NEW are drawn; the others are left out.

// Project holds the project's settings.
type Project struct {
	Tempo     int // hundredths of a beat per minute: 12000 is 120.00
	Transpose int
	Groove    int
	Scale     int
	Quantize  int
	Name      [12]byte // 0 for an empty character, shown '-'
}

// projectCells are the cursor's stops, by row.
var projectCells = [][]string{
	{"tempo", "tempo_fraction", "tap"}, {"transpose"}, {"groove"}, {"scale"}, {"quantize"},
	{"midi_settings", "midi_mappings"},
	{"name", "name", "name", "name", "name", "name", "name", "name", "name", "name", "name", "name"},
	{"load", "save", "new"},
}

// projectRows are the screen rows of projectCells.
var projectRows = []int{5, 6, 7, 8, 9, 11, 13, 14}

// songName is the project's name as a file name.
func (m *M8) songName() string {
	var b []byte
	for _, c := range m.Project.Name {
		if c != 0 {
			b = append(b, c)
		}
	}
	return string(b)
}

// saveTap opens the save browser: a lone EDIT on PROJECT > SAVE. It
// tells whether it did.
func (m *M8) saveTap() bool {
	if m.kind != "project" || projectCells[m.projRow][m.projCol] != "save" {
		return false
	}
	m.saving, m.saveAt = saveBrowsing, 0
	return true
}

// nameRow is the NAME row in projectCells.
const nameRow = 6

// onName tells whether the cursor is on a character of the project's name.
func (m *M8) onName() bool { return m.kind == "project" && m.projRow == nameRow }

// typeName handles the buttons on a name: EDIT held shows the character
// picker, on the character under the cursor (on an empty one, the last
// chosen), the arrows move in it, and letting go writes the character and
// moves to the next. It tells whether it took the buttons.
func (m *M8) typeName(b, was, down wire.Buttons) bool {
	switch {
	case b&wire.Edit != 0 && b&wire.Option == 0:
		if !m.charOpen {
			m.charOpen = true
			c := m.lastChar
			if m.onName() && m.Project.Name[m.projCol] != 0 {
				c = m.Project.Name[m.projCol]
			}
			m.charR, m.charC = 0, 0
			for r, keys := range m.lay.CharPicker.Keys {
				if i := strings.IndexByte(keys, c); i >= 0 {
					m.charR, m.charC = r, i
				}
			}
		}
		if dr, dc := step(down & (wire.Up | wire.Down | wire.Left | wire.Right)); dr != 0 || dc != 0 {
			m.charR = clamp(m.charR+dr, 0, len(m.lay.CharPicker.Keys)-1)
			m.charC = clamp(m.charC+dc, 0, len(m.lay.CharPicker.Keys[m.charR])-1)
		}
		return true
	case m.charOpen && was&wire.Edit != 0 && b&wire.Edit == 0:
		m.charOpen = false
		m.lastChar = m.lay.CharPicker.Keys[m.charR][m.charC]
		if m.onName() {
			m.Project.Name[m.projCol] = m.lastChar
			m.projCol = min(m.projCol+1, len(m.Project.Name)-1)
		}
		return true
	}
	return false
}

// deleteChar is edit+option on a name: the last character becomes empty,
// any other a space.
func (m *M8) deleteChar() {
	n := &m.Project.Name
	last := -1
	for i, c := range n {
		if c != 0 {
			last = i
		}
	}
	switch {
	case m.projCol == last:
		n[m.projCol] = 0
	case n[m.projCol] != 0:
		n[m.projCol] = ' '
	}
}

// labelColor is the colour of the labels on parameter views, rowAccent
// that of the cursor's row.
var (
	labelColor = wire.Color{R: 0x90, G: 0x90, B: 0x90}
	rowAccent  = wire.Color{R: 0xF8, G: 0xC8, B: 0x00}
)

// projectMove moves the project view's cursor: up and down to the first
// cell of the row, left and right along it.
func (m *M8) projectMove(dir wire.Buttons) {
	dr, dc := step(dir)
	if dr != 0 {
		m.projRow, m.projCol = clamp(m.projRow+dr, 0, len(projectCells)-1), 0
		return
	}
	m.projCol = clamp(m.projCol+dc, 0, len(projectCells[m.projRow])-1)
}

// projectAdjust is edit+direction on the project view.
func (m *M8) projectAdjust(dir wire.Buttons) {
	dr, dc := step(dir)
	d := dc - dr*10
	p := &m.Project
	switch projectCells[m.projRow][m.projCol] {
	case "tempo":
		p.Tempo = clamp(p.Tempo/100+d, 40, 300)*100 + p.Tempo%100
	case "tempo_fraction":
		p.Tempo = p.Tempo/100*100 + clamp(p.Tempo%100+d, 0, 99)
	case "transpose":
		d = dc - dr*m.prof.Firmware.Edit.BigStep
		p.Transpose = (p.Transpose + d + 0x100) % 0x100
	case "groove":
		d = dc - dr*m.prof.Firmware.Edit.BigStep
		p.Groove = clamp(p.Groove+d, 0, 0x1F)
	case "scale":
		d = dc - dr*m.prof.Firmware.Edit.BigStep
		// The cell holds the project's key (high digit) and the scale.
		v := clamp(m.Scales[0].Key<<4|p.Scale+d, 0, 0xBF)
		for i := range m.Scales {
			m.Scales[i].Key = v >> 4
		}
		p.Scale = v & 0x0F
	case "quantize":
		d = dc - dr*m.prof.Firmware.Edit.BigStep
		p.Quantize = clamp(p.Quantize+d, 0, 0x40)
	}
}

// scaleNames are the scales of a new project, shown after the key.
var scaleNames = []string{"CHROMATIC", "MAJOR", "MINOR"}

// projectLine is a row of the project view: its label, its cells (the
// cursor's stops) and a text after them.
type projectLine struct {
	label string
	cells []string
	after string
}

// projectLines are the project view's rows, as projectCells and
// projectRows place them.
func (m *M8) projectLines() []projectLine {
	p := m.Project
	groove, scale, quantize := "", "", "STEPS"
	if p.Groove == 0 {
		groove = "DEFAULT"
	}
	key := m.Scales[0].Key // the project's: every scale shows it
	if p.Scale < len(scaleNames) {
		scale = fmt.Sprintf("%-2s", noteNames[key]) + scaleNames[p.Scale]
	}
	if p.Quantize == 0 {
		quantize = "CHAIN LEN"
	}
	name := make([]byte, len(p.Name))
	for i, c := range p.Name {
		name[i] = c
		if c == 0 {
			name[i] = '-'
		}
	}
	return []projectLine{
		{"TEMPO", []string{fmt.Sprintf("%03d", p.Tempo/100), fmt.Sprintf(".%02d", p.Tempo%100), "<>"}, ""},
		{"TRANSPOSE", []string{fmt.Sprintf("%02X", p.Transpose)}, ""},
		{"GROOVE", []string{fmt.Sprintf("%02X", p.Groove)}, groove},
		{"SCALE", []string{fmt.Sprintf("%02X", key<<4|p.Scale)}, scale},
		{"LIVE QUANTIZ", []string{fmt.Sprintf("%02X", p.Quantize)}, quantize},
		{"MIDI", []string{"SETTINGS", " MAPPINGS"}, ""},
		{"NAME", strings.Split(string(name), ""), ""},
		{"PROJECT", []string{"LOAD", " SAVE", " NEW"}, ""},
	}
}

// drawProject draws the project view, and returns its cursor. A cell
// starting with a space is a button after a space, and one starting with
// '.' has the point outside the cursor.
func (m *M8) drawProject(put putFunc) (curRow, curCol, curW int) {
	for i, r := range m.projectLines() {
		row := projectRows[i]
		// The cursor's row is all in one colour, labels included; the
		// cursor's cell is in another, which splits its words.
		lc, vc := labelColor, white
		if i == m.projRow {
			lc, vc = rowAccent, rowAccent
		}
		put(row, 1, r.label, lc, black)
		col := 14
		for j, c := range r.cells {
			if j == 2 && i == 0 { // the tap button, after a space
				col++
			}
			text, at := c, col
			if c[0] == ' ' && len(c) > 1 {
				text, at = c[1:], col+1
			}
			if c[0] == '.' {
				put(row, col, ".", vc, black)
				text, at = c[1:], col+1
			}
			put(row, at, text, vc, black)
			if i == m.projRow && j == m.projCol {
				curRow, curCol, curW = row, at, len(text)
			}
			col = at + len(text)
		}
		if r.after != "" {
			put(row, col, r.after, vc, black)
		}
	}
	return curRow, curCol, curW
}
