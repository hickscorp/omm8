package vm8

import (
	"fmt"
	"strings"
	"time"

	"omm8/internal/wire"
)

// The instrument view and its modulators, enough for the editor's
// SetInstrument, ReadInstrument, ReadMods and MIDIMap to run. No synth
// engine is copied: a few types share a few parameters, laid out as the
// M8 lays out its own (labels, then values), and the modulators view
// above has its four blocks (MOD1 and MOD3 on top, MOD2 and MOD4 below),
// as on a Model:02 with firmware 6.6.5.
//
// A TYPE change on an instrument edited since it got its type asks LOSE
// CHANGES TO INSTRUMENT? (the cursor on OK): EDIT there changes it, OPTION
// keeps it. From NONE nothing is asked. With OPTION held on a value, a MIDI
// CC maps it: the first empty mapping, and the message ASSIGNED MIDIMAP;
// a CC mapped already sets the value it maps (twice the CC's 00-7F).

// instTypes are the instrument types, by value: NONE has only TYPE and NAME.
var instTypes = []string{"NONE", "WAVSYNTH", "MACROSYN", "SAMPLER"}

// instShapes are SHAPE's names, shown after their number ("01TRIANGLE").
var instShapes = []string{"SINE", "TRIANGLE", "SQUARE", "SAW"}

// onOff are TRANSP.'s names, by value.
var onOff = []string{"OFF", "ON"}

// paramCell is a value on a parameter view: its label and the label's
// place; the value is drawn at valueCol.
type paramCell struct {
	label              string
	row, col, valueCol int
}

// instCells are the cells of an instrument of a type other than NONE.
// NONE has the first two.
var instCells = []paramCell{
	{"TYPE", 5, 1, 9},
	{"NAME", 6, 1, 9},
	{"TRANSP.", 7, 1, 9}, {"TBL.TIC", 7, 14, 22},
	{"SHAPE", 9, 1, 9},
	{"CUTOFF", 11, 1, 9}, {"RES", 11, 14, 22},
	{"AMP", 12, 1, 9}, {"PAN", 12, 14, 22},
}

// newInstParams are an instrument's values when it gets a type.
func newInstParams() map[string]int {
	return map[string]int{"TRANSP.": 1, "TBL.TIC": 6, "SHAPE": 0, "CUTOFF": 0xFF, "RES": 0, "AMP": 0, "PAN": 0x80}
}

// Instrument is an instrument: its type (instTypes), its values by label,
// and its modulators.
type Instrument struct {
	Type   int
	Params map[string]int
	Mods   [4]Mod
	// Edited: a value changed since the type was chosen, so a TYPE
	// change loses something and asks first.
	Edited bool
}

// Mod is a modulator: its type (modKinds), destination (modDests), amount
// and its type's values by label.
type Mod struct {
	Type, Dest, Amt int
	Params          map[string]int
}

// modKinds are the modulators' types, by value, with their labels after
// DEST and AMT.
var modKinds = []struct {
	name   string
	labels []string
}{
	{"AHD ENV", []string{"ATK", "HOLD", "DEC"}},
	{"ADSR ENV", []string{"ATK", "DEC", "SUS", "REL"}},
	{"DRUM ENV", []string{"PEAK", "BODY", "DEC"}},
	{"LFO", []string{"OSC", "TRIG", "FREQ"}},
}

// modDests are the modulators' destinations, by value.
var modDests = []string{"OFF", "VOLUME", "PITCH", "CUTOFF", "RES", "AMP", "PAN"}

// newMod is a modulator of type typ, with that type's values.
func newMod(typ int) Mod {
	p := map[string]int{}
	for _, l := range modKinds[typ].labels {
		p[l] = 0x80
	}
	return Mod{Type: typ, Amt: 0xFF, Params: p}
}

// modBlocks are where the modulators' blocks start: MOD1, MOD2 (below
// it), MOD3 and MOD4 (right of them).
var modBlocks = [4][2]int{{5, 1}, {13, 1}, {5, 17}, {13, 17}}

// modValueCol is how far right of a block's labels its values are.
const modValueCol = 5

// newInstrument is an instrument of type NONE.
func newInstrument() Instrument {
	in := Instrument{Params: newInstParams()}
	for i := range in.Mods {
		in.Mods[i] = newMod(0)
	}
	return in
}

// instCellsNow are the cells the current instrument shows.
func (m *M8) instCellsNow() []paramCell {
	if m.Instruments[m.inst].Type == 0 {
		return instCells[:2]
	}
	return instCells
}

// modCells are the cells the current instrument's modulators show, block
// by block.
func (m *M8) modCells() []paramCell {
	var cells []paramCell
	for i, at := range modBlocks {
		labels := append([]string{fmt.Sprintf("MOD%d", i+1), "DEST", "AMT"}, modKinds[m.Instruments[m.inst].Mods[i].Type].labels...)
		for j, l := range labels {
			cells = append(cells, paramCell{l, at[0] + j, at[1], at[1] + modValueCol})
		}
	}
	return cells
}

// paramMove moves a cursor (an index in cells) by dr rows or dc columns:
// to the nearest cell of the next row with cells that way, or along its
// row.
func paramMove(cells []paramCell, at, dr, dc int) int {
	at = clamp(at, 0, len(cells)-1)
	here := cells[at]
	if dc != 0 {
		best := at
		for i, c := range cells {
			if c.row == here.row && (c.col-here.col)*dc > 0 && (best == at || abs(c.col-here.col) < abs(cells[best].col-here.col)) {
				best = i
			}
		}
		return best
	}
	best, bestRow := at, -1
	for i, c := range cells {
		if (c.row-here.row)*dr <= 0 {
			continue
		}
		if bestRow < 0 || abs(c.row-here.row) < abs(bestRow-here.row) ||
			c.row == bestRow && abs(c.col-here.col) < abs(cells[best].col-here.col) {
			best, bestRow = i, c.row
		}
	}
	return best
}

// instValue is the text of a value of the instrument view.
func (m *M8) instValue(label string) string {
	in := &m.Instruments[m.inst]
	switch label {
	case "TYPE":
		return instTypes[in.Type]
	case "NAME":
		return "------------"
	case "TRANSP.":
		return onOff[in.Params[label]]
	case "SHAPE":
		return fmt.Sprintf("%02X%s", in.Params[label], instShapes[in.Params[label]])
	}
	return hex(in.Params[label])
}

// modValue is the text of cell c of the modulators view, in block block.
func (m *M8) modValue(c paramCell, block int) string {
	mod := &m.Instruments[m.inst].Mods[block]
	switch c.label {
	case fmt.Sprintf("MOD%d", block+1):
		return fmt.Sprintf("%02X%s", mod.Type, modKinds[mod.Type].name)
	case "DEST":
		return fmt.Sprintf("%02X%s", mod.Dest, modDests[mod.Dest])
	case "AMT":
		return hex(mod.Amt)
	}
	return hex(mod.Params[c.label])
}

// modBlock is the block of a cell of the modulators view.
func modBlock(c paramCell) int {
	for i, at := range modBlocks {
		if c.col == at[1] && c.row >= at[0] && c.row < at[0]+7 {
			return i
		}
	}
	return 0
}

// drawInstrument draws the instrument view, and returns its cursor.
func (m *M8) drawInstrument(put putFunc) (curRow, curCol, curW int) {
	cells := m.instCellsNow()
	for _, c := range cells {
		put(c.row, c.col, c.label, labelColor, black)
		put(c.row, c.valueCol, m.instValue(c.label), white, black)
	}
	put(5, 23, "LOAD SAVE", white, black)
	c := cells[clamp(m.instAt, 0, len(cells)-1)]
	return c.row, c.valueCol, len(m.instValue(c.label))
}

// drawMods draws the modulators of the current instrument (none for type
// NONE), and returns the cursor.
func (m *M8) drawMods(put putFunc) (curRow, curCol, curW int) {
	if m.Instruments[m.inst].Type == 0 {
		return 5, 1, 0
	}
	cells := m.modCells()
	for _, c := range cells {
		put(c.row, c.col, c.label, labelColor, black)
		put(c.row, c.valueCol, m.modValue(c, modBlock(c)), white, black)
	}
	c := cells[clamp(m.modAt, 0, len(cells)-1)]
	return c.row, c.valueCol, len(m.modValue(c, modBlock(c)))
}

// instAdjust is edit+direction on the instrument view: hex values by 1,
// or 16 up and down; names along their list. TYPE asks first when the
// instrument was edited.
func (m *M8) instAdjust(dr, dc int) {
	in := &m.Instruments[m.inst]
	cells := m.instCellsNow()
	label := cells[clamp(m.instAt, 0, len(cells)-1)].label
	d := dc - dr*m.prof.Firmware.Edit.BigStep
	switch label {
	case "NAME":
		return
	case "TYPE":
		to := clamp(in.Type+dc-dr, 0, len(instTypes)-1)
		if to == in.Type {
			return
		}
		if in.Type != 0 && in.Edited {
			m.losing = &losePrompt{to: to}
			return
		}
		m.setType(to)
		return
	case "TRANSP.":
		in.Params[label] = clamp(in.Params[label]+dc-dr, 0, 1)
	case "SHAPE":
		in.Params[label] = clamp(in.Params[label]+dc-dr, 0, len(instShapes)-1)
	default:
		in.Params[label] = clamp(in.Params[label]+d, 0, 0xFF)
	}
	in.Edited = true
}

// setType gives the current instrument type to, with that type's values.
func (m *M8) setType(to int) {
	in := &m.Instruments[m.inst]
	*in = newInstrument()
	in.Type = to
	m.instAt = 0
}

// modAdjust is edit+direction on the modulators view.
func (m *M8) modAdjust(dr, dc int) {
	in := &m.Instruments[m.inst]
	if in.Type == 0 {
		return
	}
	cells := m.modCells()
	c := cells[clamp(m.modAt, 0, len(cells)-1)]
	mod := &in.Mods[modBlock(c)]
	d := dc - dr*m.prof.Firmware.Edit.BigStep
	switch c.label {
	case fmt.Sprintf("MOD%d", modBlock(c)+1):
		to := clamp(mod.Type+dc-dr, 0, len(modKinds)-1)
		if to != mod.Type {
			*mod = newMod(to)
		}
	case "DEST":
		mod.Dest = clamp(mod.Dest+dc-dr, 0, len(modDests)-1)
	case "AMT":
		mod.Amt = clamp(mod.Amt+d, 0, 0xFF)
	default:
		mod.Params[c.label] = clamp(mod.Params[c.label]+d, 0, 0xFF)
	}
	in.Edited = true
}

// losePrompt is LOSE CHANGES TO INSTRUMENT?, open: the type asked for,
// and whether the cursor is on CANCEL.
type losePrompt struct {
	to     int
	cancel bool
}

// loseKey is a press on LOSE CHANGES TO INSTRUMENT?: left and right move
// between OK and CANCEL, EDIT answers, OPTION cancels. It tells whether
// the prompt took the press.
func (m *M8) loseKey(down wire.Buttons, editTap bool) bool {
	if m.losing == nil {
		return false
	}
	switch {
	case down == wire.Option:
		m.losing = nil
	case down == wire.Left || down == wire.Right:
		m.losing.cancel = down == wire.Right
	case editTap && m.losing.cancel:
		m.losing = nil
	case editTap:
		m.setType(m.losing.to)
		m.losing = nil
	}
	return true
}

// drawLose draws LOSE CHANGES TO INSTRUMENT? on an otherwise blank
// screen, as the M8 does (6.6.5): the question on row 10, OK CANCEL on row
// 12, both from column 2. It returns its cursor.
func (m *M8) drawLose(put putFunc) (curRow, curCol, curW int) {
	p := m.lay.Prompt
	put(10, 2, p.LoseInstrument, white, black)
	put(12, 2, p.OK+" "+p.Cancel, white, black)
	if m.losing.cancel {
		return 12, 3 + len(p.OK), len(p.Cancel)
	}
	return 12, 2, len(p.OK)
}

// MapMessage is the message a mapping shows.
const MapMessage = "ASSIGNED MIDIMAP"

// CC is a MIDI control change arriving on the M8's USB MIDI: with OPTION
// held on a value of the instrument view it maps it, otherwise it sets
// what it is mapped to. channel is 1-16. It makes the virtual M8 an
// editor.CCSender.
func (m *M8) CC(channel, cc, value int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.buttons == wire.Option && m.kind == "instrument" && m.Instruments[m.inst].Type != 0 {
		cells := m.instCellsNow()
		label := cells[clamp(m.instAt, 0, len(cells)-1)].label
		if label == "TYPE" || label == "NAME" {
			return nil
		}
		dest := fmt.Sprintf("I%02X:%s", m.inst, label)
		free := -1
		for i, mp := range m.Mappings {
			if mp.Dest == dest && mp.Channel == channel && mp.CC == cc {
				return nil // mapped already: the M8 says nothing
			}
			if mp.Dest == "" && free < 0 {
				free = i
			}
		}
		if free >= 0 {
			m.Mappings[free] = Mapping{Channel: channel, CC: cc, Value: empty, Min: 0, Max: 0xFF, Dest: dest}
			m.showMessage(MapMessage)
		}
		return nil
	}
	for _, mp := range m.Mappings {
		if mp.Dest == "" || mp.Channel != channel || mp.CC != cc {
			continue
		}
		var n int
		var label string
		if _, err := fmt.Sscanf(mp.Dest, "I%02X:%s", &n, &label); err != nil || n < 0 || n >= len(m.Instruments) {
			continue
		}
		label = strings.TrimSpace(label)
		if _, ok := m.Instruments[n].Params[label]; ok && label != "TRANSP." && label != "SHAPE" {
			m.Instruments[n].Params[label] = clamp(mp.Min+(mp.Max-mp.Min)*value/127, 0, 0xFF)
		}
	}
	m.redraw()
	return nil
}

// messageFor is how long a mapping's message shows: about 4 s on 6.6.5,
// whatever is pressed meanwhile.
const messageFor = 4 * time.Second

// showMessage shows text at the bottom of the screen for messageFor, on the
// current view, and draws the screen again when it goes. The caller holds
// the lock.
func (m *M8) showMessage(text string) {
	m.message, m.messageAt, m.messageKind = text, time.Now(), m.kind
	m.redraw()
	time.AfterFunc(messageFor, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.redraw()
	})
}

// drawMessage draws the message of a mapping for messageFor, on the view
// it showed on: presses don't clear it (6.6.5); another view does (a
// guess: the M8 draws a new view whole).
func (m *M8) drawMessage(put putFunc) {
	if m.message != "" && m.kind == m.messageKind && m.losing == nil && time.Since(m.messageAt) < messageFor {
		put(m.lay.Message.FirstRow, 1, m.message, white, black)
	}
}
