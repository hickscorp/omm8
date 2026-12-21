package vm8

import (
	"fmt"
	"strings"
)

// The effect settings view, below the mixer (shift+down there, shift+up
// back), as on a Model:02 with firmware 6.6.5: three blocks (MODFX, DELAY,
// REVERB), each with an INPUT EQ button and its settings. Up and down
// move along the rows, stopping on each row's first value; right reaches
// the second value of a pair (TIME L:R) and left comes back.

// effectLines are the rows drawn: the screen row, the block's name (on its
// first row), the label, and the names of the values (those of the
// layout's cells), "" for the INPUT EQ button.
var effectLines = []struct {
	row         int
	head, label string
	cells       []string
}{
	{5, "MODFX", "MOD TYPE", []string{"MODFX MOD TYPE"}},
	{6, "", "INPUT EQ", []string{""}},
	{7, "", "MOD DEPTH:FRQ", []string{"MODFX MOD DEPTH", "MODFX MOD FREQ"}},
	{8, "", "STEREO WIDTH", []string{"MODFX STEREO WIDTH"}},
	{9, "", "REVERB SEND", []string{"MODFX REVERB SEND"}},
	{11, "DELAY", "INPUT EQ", []string{""}},
	{12, "", "TIME L:R", []string{"DELAY TIME L", "DELAY TIME R"}},
	{13, "", "FEEDBACK", []string{"DELAY FEEDBACK"}},
	{14, "", "STEREO WIDTH", []string{"DELAY STEREO WIDTH"}},
	{15, "", "REVERB SEND", []string{"DELAY REVERB SEND"}},
	{17, "REVERB", "INPUT EQ", []string{""}},
	{18, "", "ROOM SIZE", []string{"REVERB ROOM SIZE"}},
	{19, "", "DECAY:SHIMMER", []string{"REVERB DECAY", "REVERB SHIMMER"}},
	{20, "", "MOD DEPTH:FRQ", []string{"REVERB MOD DEPTH", "REVERB MOD FREQ"}},
	{21, "", "STEREO WIDTH", []string{"REVERB STEREO WIDTH"}},
}

// modTypes are MODFX MOD TYPE's names, by value.
var modTypes = []string{"CHORUS", "PHASER", "FLANGER", "COMB"}

// effectsValueCol is the column of the settings' values; a pair's second
// value is 3 further.
const effectsValueCol = 22

// newEffects is a new project's effect settings, as seen on the M8.
func newEffects() map[string]int {
	return map[string]int{
		"MODFX MOD TYPE": 0, "MODFX MOD DEPTH": 0x40, "MODFX MOD FREQ": 0x80, "MODFX STEREO WIDTH": 0xFF,
		"MODFX REVERB SEND": 0, "DELAY TIME L": 0x30, "DELAY TIME R": 0x30, "DELAY FEEDBACK": 0x80,
		"DELAY STEREO WIDTH": 0xFF, "DELAY REVERB SEND": 0, "REVERB ROOM SIZE": 0xFF, "REVERB DECAY": 0xE0,
		"REVERB SHIMMER": 0, "REVERB MOD DEPTH": 0x10, "REVERB MOD FREQ": 0xFF, "REVERB STEREO WIDTH": 0xFF,
	}
}

// effectsMove moves the cursor: up and down along the rows, to their first
// value; left and right within a pair.
func (m *M8) effectsMove(dr, dc int) {
	if dr != 0 {
		m.effectsAt, m.effectsCol = clamp(m.effectsAt+dr, 0, len(effectLines)-1), 0
		return
	}
	m.effectsCol = clamp(m.effectsCol+dc, 0, len(effectLines[m.effectsAt].cells)-1)
}

// effectsCell names the value under the cursor, "" on an INPUT EQ button.
func (m *M8) effectsCell() string {
	return effectLines[m.effectsAt].cells[m.effectsCol]
}

// effectsAdjust is edit+direction on a setting: by 1, or by 16 up and
// down; MOD TYPE steps along its names.
func (m *M8) effectsAdjust(d int) {
	name := m.effectsCell()
	if name == "" {
		return
	}
	top := 0xFF
	if name == "MODFX MOD TYPE" {
		top = len(modTypes) - 1
	}
	m.Effects[name] = clamp(m.Effects[name]+d, 0, top)
}

// drawEffects draws the effect settings, and returns where the cursor is.
func (m *M8) drawEffects(put putFunc) (curRow, curCol, curW int) {
	for i, l := range effectLines {
		put(l.row, 1, l.head, white, black)
		put(l.row, 8, l.label, white, black)
		var texts []string
		for _, c := range l.cells {
			switch {
			case c == "":
				texts = append(texts, "EQ")
			case c == "MODFX MOD TYPE":
				texts = append(texts, fmt.Sprintf("%02X%s", m.Effects[c], modTypes[m.Effects[c]]))
			default:
				texts = append(texts, hex(m.Effects[c]))
			}
		}
		put(l.row, effectsValueCol, strings.Join(texts, ":"), white, black)
		if i == m.effectsAt {
			curRow, curCol, curW = l.row, effectsValueCol+3*m.effectsCol, len(texts[m.effectsCol])
		}
	}
	return curRow, curCol, curW
}
