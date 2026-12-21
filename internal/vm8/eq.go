package vm8

import (
	"fmt"
	"math"
	"strings"

	"omm8/internal/wire"
)

// The EQ editors, as on a Model:02 with firmware 6.6.5: EDIT on the
// mixer's EQ button opens the mix's, EDIT on an effect's INPUT EQ that
// effect's; OPTION goes back. A table of three bands (LOW, MID, HIGH) by
// GAIN, FREQ, Q, TYPE and MODE, and no view map. edit+left/right is a
// small step, edit+up/down a large one: GAIN 0.25 and 1 dB, from -40 to
// 40 dB (the profile's EQGain), its sign drawn left of the cursor, and
// FREQ by ratios (about ×1.012 and ×1.12), as seen on the device; Q's
// steps weren't seen.

// EQBand is one band of an EQ.
type EQBand struct {
	Gain       int // hundredths of a dB
	Freq, Q    int
	Type, Mode int // indexes in the profile's EQTypes and EQModes
}

// newEQ is an EQ as a new project has it (seen on the mixer's).
func newEQ(lowType, highType int) *[3]EQBand {
	return &[3]EQBand{
		{Freq: 100, Q: 50, Type: lowType},
		{Freq: 1000, Q: 50, Type: 2},
		{Freq: 5000, Q: 50, Type: highType},
	}
}

// newEQs are a new project's EQs, by the kind of their editor.
func newEQs() map[string]*[3]EQBand {
	return map[string]*[3]EQBand{
		"mix eq": newEQ(1, 4), "modfx eq": newEQ(0, 4), "delay eq": newEQ(0, 5), "reverb eq": newEQ(0, 5),
	}
}

// eqRows are the editor's rows, top to bottom.
var eqRows = []string{"GAIN", "FREQ", "Q", "TYPE", "MODE"}

// eqInputRows are the effect settings' INPUT EQ rows, and the EQ each opens.
var eqInputRows = map[int]string{6: "modfx eq", 11: "delay eq", 17: "reverb eq"}

// isEQ tells whether kind is an EQ editor.
func isEQ(kind string) bool { return strings.HasSuffix(kind, " eq") }

// openEQ is a lone EDIT on an EQ button: it opens that EQ; false when the
// cursor is on none.
func (m *M8) openEQ() bool {
	if m.kind == "mixer" && m.mixerFresh { // the mixer ignores its first press, EDIT too
		m.mixerFresh = false
		return m.mixerAt == "EQ"
	}
	kind := ""
	switch {
	case m.kind == "mixer" && m.mixerAt == "EQ":
		kind = "mix eq"
	case m.kind == "effect settings" && m.effectsCell() == "":
		kind = eqInputRows[effectLines[m.effectsAt].row]
	}
	if kind == "" {
		return false
	}
	m.eqFrom, m.kind, m.eqRow, m.eqCol = m.kind, kind, 0, 0
	return true
}

// eqKey is OPTION on an EQ editor: back where it opened from.
func (m *M8) eqKey(b, down wire.Buttons) bool {
	if !isEQ(m.kind) || down != wire.Option || b != wire.Option {
		return false
	}
	m.kind = m.eqFrom
	return true
}

// eqMove moves the cursor: along the rows, across the bands.
func (m *M8) eqMove(dr, dc int) {
	m.eqRow = clamp(m.eqRow+dr, 0, len(eqRows)-1)
	m.eqCol = clamp(m.eqCol+dc, 0, 2)
}

// eqAdjust is edit+direction on the value under the cursor: dc small
// steps, dr large ones (up is -1).
func (m *M8) eqAdjust(dr, dc int) {
	b := &m.EQs[m.kind][m.eqCol]
	switch eqRows[m.eqRow] {
	case "GAIN":
		lo, hi := int(math.Round(m.lay.EQGain[0]*100)), int(math.Round(m.lay.EQGain[1]*100))
		b.Gain = clamp(b.Gain+25*dc-100*dr, lo, hi)
	case "FREQ":
		// By ratios: what FREQ can reach depends on where it starts.
		next := float64(b.Freq) * math.Pow(1.0122, float64(dc)) * math.Pow(1.12, float64(-dr))
		b.Freq = clamp(int(math.Round(next)), 20, 20000)
	case "Q":
		b.Q = clamp(b.Q+dc-10*dr, 1, 100)
	case "TYPE":
		b.Type = clamp(b.Type+dc-dr, 0, len(m.lay.EQTypes)-1)
	case "MODE":
		b.Mode = clamp(b.Mode+dc-dr, 0, len(m.lay.EQModes)-1)
	}
}

// eqTitle is an EQ editor's title: "MIX EQ".
func (m *M8) eqTitle() string { return strings.ToUpper(m.kind) }

// drawEQ draws an EQ editor's frequency scale and table, and returns the
// cursor.
func (m *M8) drawEQ(put putFunc) (curRow, curCol, curW int) {
	put(5, 1, "50  100  200  500   1K  2K    5K  10K", white, black)
	cols := []int{7, 18, 29}
	for i, name := range []string{"LOW", "MID", "HIGH"} {
		put(16, cols[i], name, white, black)
	}
	for r, name := range eqRows {
		put(17+r, 1, name, white, black)
	}
	for i, b := range m.EQs[m.kind] {
		// A gain below zero has its sign left of the value, out of the
		// cursor (-02.25, the cursor on 02.25), as on 6.6.5.
		gain := fmt.Sprintf("%02d.%02d", abs(b.Gain)/100, abs(b.Gain)%100)
		if b.Gain < 0 {
			put(17, cols[i]-1, "-", white, black)
		}
		texts := []string{gain, fmt.Sprint(b.Freq), fmt.Sprint(b.Q), m.lay.EQTypes[b.Type], m.lay.EQModes[b.Mode]}
		for r, t := range texts {
			put(17+r, cols[i], t, white, black)
			if r == m.eqRow && i == m.eqCol {
				curRow, curCol, curW = 17+r, cols[i], len(t)
			}
		}
	}
	return curRow, curCol, curW
}

// abs is n without its sign.
func abs(n int) int { return max(n, -n) }
