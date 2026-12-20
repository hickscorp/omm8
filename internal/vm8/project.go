package vm8

import (
	"fmt"

	"omm8/internal/wire"
)

// The project view, as seen on a Model:02 with firmware 6.6.5: shift+up
// from the song view. TEMPO is two decimal cells (the beats per minute and
// their hundredths) and a tap button; edit+left/right steps by 1,
// edit+up/down by 10. TRANSPOSE, GROOVE, SCALE and LIVE QUANTIZ are hex
// numbers, with a name after the last three. The rows below (MIDI, NAME,
// PROJECT LOAD SAVE NEW...) are left out.

// Project holds the project's settings.
type Project struct {
	Tempo     int // hundredths of a beat per minute: 12000 is 120.00
	Transpose int
	Groove    int
	Scale     int
	Quantize  int
}

// projectCells are the cursor's stops, by row.
var projectCells = [][]string{{"tempo", "tempo_fraction", "tap"}, {"transpose"}, {"groove"}, {"scale"}, {"quantize"}}

// labelColor is the colour of the labels on parameter views.
var labelColor = wire.Color{R: 0x90, G: 0x90, B: 0x90}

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
		p.Scale = clamp(p.Scale+d, 0, 0x0F)
	case "quantize":
		d = dc - dr*m.prof.Firmware.Edit.BigStep
		p.Quantize = clamp(p.Quantize+d, 0, 0x40)
	}
}

// scaleNames are the scales of a new project.
var scaleNames = []string{"C CHROMATIC", "C MAJOR", "C MINOR"}

// drawProject draws the project view, and returns its cursor.
func (m *M8) drawProject(put func(r, c int, s string, fg, bg wire.Color)) (curRow, curCol, curW int) {
	p := m.Project
	groove, scale, quantize := "", "", "STEPS"
	if p.Groove == 0 {
		groove = "DEFAULT"
	}
	if p.Scale < len(scaleNames) {
		scale = scaleNames[p.Scale]
	}
	if p.Quantize == 0 {
		quantize = "CHAIN LEN"
	}
	rows := []struct {
		label string
		cells []string
		after string
	}{
		{"TEMPO", []string{fmt.Sprintf("%03d", p.Tempo/100), fmt.Sprintf(".%02d", p.Tempo%100), "<>"}, ""},
		{"TRANSPOSE", []string{fmt.Sprintf("%02X", p.Transpose)}, ""},
		{"GROOVE", []string{fmt.Sprintf("%02X", p.Groove)}, groove},
		{"SCALE", []string{fmt.Sprintf("%02X", p.Scale)}, scale},
		{"LIVE QUANTIZ", []string{fmt.Sprintf("%02X", p.Quantize)}, quantize},
	}
	for i, r := range rows {
		row := 5 + i
		// The cursor's row is all in the accent colour, labels included.
		lc, vc := labelColor, white
		if i == m.projRow {
			lc, vc = accent, accent
		}
		put(row, 1, r.label, lc, black)
		col := 14
		for j, c := range r.cells {
			if j == 2 { // the tap button, after a space
				col++
			}
			text, at := c, col
			if c[0] == '.' { // the point is not part of the cursor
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
