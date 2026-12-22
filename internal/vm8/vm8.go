// Package vm8 is a virtual M8 for tests: a transport.Port that speaks the
// remote display protocol and edits a project with the M8's own button
// gestures: the song (live mode and selections included), chains,
// phrases, grooves, tables, instruments and their modulators (instrument.go,
// a stand-in for the M8's engines), the project, the mixer, the effect
// settings, scales, the EQ editors, the instrument pool, the MIDI mappings
// and the file browsers, one file each.
//
// It is not an emulator. It draws its screens from the profile's layout,
// so the editor can be tested offline against what the parser expects:
// moves, edit+arrows, inserting, deleting, the double tap that creates a
// chain or phrase, and a user pressing buttons in the middle of a write.
package vm8

import (
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"omm8/internal/profile"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// empty marks an unset cell.
const empty = -1

// Step is a phrase step; empty fields are -1.
type Step struct {
	Note, Volume, Instrument int // note: 0-119, or Off
	FX                       [3]FX
}

// Off is a note-off.
const Off = 0x100

// FX is an effect: an index in the profile's FX list, or -1, and a value.
type FX struct{ Command, Value int }

// ChainRow is a chain row.
type ChainRow struct{ Phrase, Transpose int }

// cell is one character on the virtual screen, with its colours.
type cell struct {
	ch     byte
	fg, bg wire.Color
}

// Colours of the virtual screen: the cursor cell is drawn in the accent.
var (
	white  = wire.Color{R: 0xFF, G: 0xFF, B: 0xFF}
	black  = wire.Color{}
	accent = wire.Color{R: 0xF0, G: 0x68, B: 0xC8}
	cursor = wire.Color{R: 0x40, G: 0x40, B: 0x48}
)

// M8 is a virtual M8 on a USB port. It is safe for concurrent use.
type M8 struct {
	mu    sync.Mutex
	prof  profile.Profile
	lay   *profile.Layout
	out   chan []byte
	close chan struct{}
	once  sync.Once

	// The project.
	Song    [256][8]int
	Chains  [256][16]ChainRow
	Phrases [256][16]Step
	// Grooves are ticks per step; empty ends a groove. Each is 06 06, as in
	// a new project.
	Grooves [256][16]int
	Tables  [256][16]TableRow

	kind               string // song, chain, phrase
	chain, phrase      int    // shown in the chain and phrase views
	songRow, songTrack int
	songTop            int
	chainRow, chainCol int
	phraseRow, phrCol  int
	groove, grooveRow  int // shown in the groove view
	inst               int // the current instrument, shown in the instrument view
	instAt, modAt      int // the cursors of the instrument and modulators views (instrument.go)
	table              int // shown in the table view
	tableRow, tableCol int
	last               map[string]int // last value inserted, by column

	buttons    wire.Buttons
	editOnly   bool // EDIT is down and nothing else was pressed with it
	optionOnly bool // OPTION is down and nothing else was pressed with it
	tapAt      time.Time
	tapCell    string

	drawn     [][]cell
	enabled   bool
	blankTill time.Time // Blank: nothing is drawn before then
	// HideCursor: the cursor is not drawn before then.
	cursorOffTill time.Time

	// DropEvery drops every Nth button press, as a busy M8 does.
	DropEvery int
	// DropPresses drops the next presses of a chord, by chord: how many.
	DropPresses map[wire.Buttons]int
	// EmptyTransposes: a transpose showing 00 is empty, as on the M8: the
	// first edit+right inserts the last transpose used plus one.
	EmptyTransposes bool
	// Theme repaints the screen: each colour drawn is replaced by its
	// entry here, the clear's black included (another theme on the M8).
	Theme     map[wire.Color]wire.Color
	presses   int
	interrupt map[int]wire.Buttons

	// PlayRows has tracks play (track 1-8 -> song row): the song view draws a
	// play marker left of that cell. The rows don't advance.
	PlayRows map[int]int
	// Live is live mode: the song view is titled LIVE, and SHIFT+LEFT there
	// toggles it. It lasts while other views show, as on the M8.
	Live bool
	// Preview is a note the track display shows for a track (1-8) that does
	// not play, as keyjazz or a MIDI note would. Stopping playback clears
	// it, as on the M8 (fw 6.6.5).
	Preview map[int]string
	// KeyjazzTrack is the track (1-8) a keyjazz note (K) shows on, as a
	// Preview that stays after its note off; 0 shows none, as when the M8
	// played nothing.
	KeyjazzTrack int
	// StartRows has tracks (1-8) start playing on another song row than the
	// cursor's when PLAY is pressed, as the M8 did with tracks empty on the
	// cursor's row: their play markers are then off screen.
	StartRows map[int]int
	// AfterPress runs after each of omm8's presses, with the lock held.
	AfterPress func(m *M8)
	// MissDoubleTaps misses the next double taps, as a press dropped
	// during playback does: their second tap does nothing, so the first
	// one's insert (the last number used) stays.
	MissDoubleTaps int

	// Naming puts the cursor on a name: EDIT held shows the character
	// picker, the arrows move in it, and letting go closes it (the name
	// itself is not kept).
	Naming       bool
	charOpen     bool // the character picker shows
	charR, charC int  // the character under its cursor, in the layout's CharPicker.Keys
	lastChar     byte // the last character chosen

	picking bool // the effect picker is open (EDIT held on a command)
	pickAt  int  // the command under its cursor

	// Mixer holds the mixer's levels by name (mixer.go): OUTPUT VOL the
	// headphones', SPEAKER VOL the speaker's.
	Mixer map[string]int
	// Headset: a headset is in the headphone jack, so the mixer's output
	// row shows OUTPUT VOL, not SPEAKER VOL.
	Headset    bool
	mixerAt    string // the mixer cell under the cursor
	mixerFresh bool   // the mixer just opened: it ignores the first move

	// Effects holds the effect settings by name (effects.go).
	Effects               map[string]int
	effectsAt, effectsCol int // the effect settings' cursor: row and value (effectLines)

	// Scales are the scales (scale.go).
	Scales [16]Scale

	// EQs are the EQs, by the kind of their editor (eq.go).
	EQs          map[string]*[3]EQBand
	eqFrom       string // the view an EQ editor opened from
	eqRow, eqCol int    // its cursor: parameter and band

	// Instruments are the instruments, by number (instrument.go).
	Instruments [128]Instrument
	losing      *losePrompt // LOSE CHANGES TO INSTRUMENT? shows
	message     string      // the message at the bottom (ASSIGNED MIDIMAP), shown messageFor from messageAt
	messageAt   time.Time
	messageKind string // the view it shows on

	// Pool is the instrument pool, by instrument (pool.go).
	Pool                      [128]PoolSlot
	poolRow, poolCol, poolTop int // the pool's cursor, and the first instrument shown
	// Mappings are the song's MIDI mappings (mappings.go).
	Mappings                  [128]Mapping
	mapRow, mapCol, mapTop    int // the mappings' cursor, and the first row shown
	scale, scaleRow, scaleCol int // the scale shown, and the cursor's row and column

	// Project holds the project view's settings (project.go).
	Project          Project
	projRow, projCol int // the project view's cursor
	// Songs are the songs on the SD card by path ("/SONGS/8.m8s"), Dirs
	// its directories without songs ("/SONGS/OLD"); Saves counts the songs
	// saved over, Loads lists the songs loaded (files.go).
	Songs   map[string]bool
	Dirs    map[string]bool
	Saves   int
	Loads   []string
	saving  int // a save screen shows
	loading int // a load screen shows
	files

	// Clip is the copy buffer of song selections, by row then track
	// (select.go); it outlives a session, as on the M8.
	Clip [][]int
	sel  *selection // a song selection under way
	// cloneArmed: SHIFT has stayed down since SHIFT+OPTION; SHIFT+EDIT then
	// clones (cloneTaps counts the EDIT taps of the gesture).
	cloneArmed bool
	cloneTaps  int
}

// New returns a virtual M8 with an empty project, for profile p.
func New(p profile.Profile) *M8 {
	m := &M8{prof: p, lay: &p.Firmware.Layout, out: make(chan []byte, 4096), close: make(chan struct{}),
		kind: "song", last: map[string]int{"note": 48, "volume": 0x7F},
		Mixer: newMixer(), mixerAt: "MX", Effects: newEffects(), Scales: newScales(), EQs: newEQs(), Project: Project{Tempo: 12000}, Songs: map[string]bool{}, Dirs: map[string]bool{},
		files: files{saveDir: "/SONGS", loadDir: "/SONGS"}}
	for r := range m.Song {
		for t := range m.Song[r] {
			m.Song[r][t] = empty
		}
	}
	for c := range m.Chains {
		for r := range m.Chains[c] {
			m.Chains[c][r] = ChainRow{empty, 0}
		}
	}
	for p := range m.Phrases {
		for r := range m.Phrases[p] {
			m.Phrases[p][r] = emptyStep()
		}
	}
	for t := range m.Tables {
		for r := range m.Tables[t] {
			m.Tables[t][r] = emptyTableRow()
		}
	}
	for i := range m.Instruments {
		m.Instruments[i] = newInstrument()
	}
	for g := range m.Grooves {
		for r := range m.Grooves[g] {
			m.Grooves[g][r] = empty
		}
		m.Grooves[g][0], m.Grooves[g][1] = 6, 6
	}
	return m
}

// emptyStep is a phrase step with nothing in it.
func emptyStep() Step {
	return Step{empty, empty, empty, [3]FX{{empty, 0}, {empty, 0}, {empty, 0}}}
}

// Name is the port's name.
func (m *M8) Name() string { return "virtual M8" }

// Read returns what the M8 sends.
func (m *M8) Read(b []byte) (int, error) {
	select {
	case d := <-m.out:
		return copy(b, d), nil // packets are queued whole, and fit the reader's buffer
	case <-m.close:
		return 0, io.EOF
	}
}

// Close disconnects the M8.
func (m *M8) Close() error {
	m.once.Do(func() { close(m.close) })
	return nil
}

// Write takes a message from omm8: E (SystemInfo, then drawing), R (a full
// redraw) or a button state (C). Others are ignored.
func (m *M8) Write(b []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case len(b) == 1 && b[0] == 'E':
		// SystemInfo: the profile's hardware, the newest firmware its
		// description covers, and the hardware's first font.
		h, f := m.prof.Hardware, m.prof.Firmware.Versions.To
		font := byte(0)
		if len(h.Fonts) > 0 {
			font = h.Fonts[0].ID
		}
		m.send(append([]byte{0xFF, byte(h.ID)}, f.Major, f.Minor, f.Patch, font))
		m.enabled = true
	case len(b) == 1 && b[0] == 'R':
		m.drawn = nil
		m.redraw()
	case len(b) == 2 && b[0] == 'C':
		m.setButtons(wire.Buttons(b[1]))
		if m.AfterPress != nil {
			m.AfterPress(m)
		}
		m.redraw()
	case len(b) == 3 && b[0] == 'K' && b[1] < 0x80 && m.KeyjazzTrack > 0:
		if m.Preview == nil {
			m.Preview = map[int]string{}
		}
		m.Preview[m.KeyjazzTrack] = view.NoteName(int(b[1]))
		m.redraw()
	}
	return len(b), nil
}

// UserPress presses a chord on the M8 itself, as the user would: omm8 does
// not see the press, only the screen.
func (m *M8) UserPress(chord wire.Buttons) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setButtons(chord)
	m.setButtons(0)
	m.redraw()
}

// Hooks, for AfterPress and Do, which hold the lock.

// Empty is an empty cell.
const Empty = empty

// SetLast sets the last value used in a column ("fx_value"), which an
// insert brings.
func (m *M8) SetLast(col string, v int) { m.last[col] = v }

// Kind is the view shown ("mix eq"), for hooks.
func (m *M8) Kind() string { return m.kind }

// Blank clears the screen, as the M8 does before drawing a view anew, and
// draws it again after d: in between, the screen shows no view. The caller
// holds the lock (AfterPress, Do).
func (m *M8) Blank(d time.Duration) {
	size := m.prof.Hardware.Screen
	p := []byte{0xFE}
	p = binary.LittleEndian.AppendUint16(p, 0)
	p = binary.LittleEndian.AppendUint16(p, 0)
	p = binary.LittleEndian.AppendUint16(p, uint16(size.X))
	p = binary.LittleEndian.AppendUint16(p, uint16(size.Y))
	bg := m.paint(black)
	m.send(append(p, bg.R, bg.G, bg.B))
	m.drawn = nil
	m.blankTill = time.Now().Add(d)
	time.AfterFunc(d, func() { m.Do(func(m *M8) { m.redraw() }) })
}

// HideCursor draws the screen without its cursor for d, as the M8's cursor
// animation does between erasing its corners and drawing them again. The
// caller holds the lock (AfterPress, Do).
func (m *M8) HideCursor(d time.Duration) {
	m.cursorOffTill = time.Now().Add(d)
	m.redraw()
	time.AfterFunc(d, func() { m.Do(func(m *M8) { m.redraw() }) })
}

// Repaint draws the whole screen again on the next redraw, as after a
// change of Theme, for hooks.
func (m *M8) Repaint() { m.drawn = nil }

// Picking tells whether the effect picker is open.
func (m *M8) Picking() bool { return m.picking }

// Selecting tells whether a selection is open (select.go).
func (m *M8) Selecting() bool { return m.sel != nil }

// PressLocked is a user's press, made with the lock held.
func (m *M8) PressLocked(chord wire.Buttons) {
	held := m.buttons
	m.buttons = 0
	m.setButtons(chord)
	m.setButtons(0)
	m.buttons = held
	m.editOnly = false
}

// Interrupt has the user press chord on the M8 right after omm8's press
// number n from now.
func (m *M8) Interrupt(n int, chord wire.Buttons) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.interrupt == nil {
		m.interrupt = map[int]wire.Buttons{}
	}
	m.interrupt[m.presses+n] = chord
}

// Presses counts the button presses received.
func (m *M8) Presses() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.presses
}

// Do changes the project as the user would, and redraws.
func (m *M8) Do(f func(m *M8)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f(m)
	m.redraw()
}

// send queues a packet for omm8 to read; it is dropped when nobody reads.
func (m *M8) send(p []byte) {
	select {
	case m.out <- wire.SLIPEncode(p):
	default: // a reader that went away
	}
}

// -- buttons ---------------------------------------------------------------------

// setButtons takes the buttons now held and acts on the ones newly pressed.
// The caller holds the lock.
func (m *M8) setButtons(b wire.Buttons) {
	was := m.buttons
	m.buttons = b
	down := b &^ was
	if down != 0 {
		m.presses++
		if m.DropPresses[b] > 0 {
			m.DropPresses[b]--
			m.buttons = was // dropped
			return
		}
		if m.DropEvery > 0 && m.presses%m.DropEvery == 0 {
			m.buttons = was // dropped
			return
		}
		if chord, ok := m.interrupt[m.presses]; ok {
			delete(m.interrupt, m.presses)
			defer m.PressLocked(chord) // the user's press lands right after this one
		}
	}
	if m.Naming || m.onName() {
		if m.typeName(b, was, down) || m.Naming {
			return
		}
	}
	if m.picking {
		m.pick(b, was, down)
		return
	}
	if b == wire.Edit && was == 0 {
		m.editOnly = true
	} else if b&^wire.Edit != 0 {
		m.editOnly = false
	}
	if b == wire.Option && was == 0 {
		m.optionOnly = true
	} else if b&^wire.Option != 0 {
		m.optionOnly = false
	}
	if m.eqKey(b, down) || m.mappingsKey(b, was) {
		return
	}
	if m.fileKey(down, was == wire.Edit && b == 0 && m.editOnly) || m.loseKey(down, was == wire.Edit && b == 0 && m.editOnly) {
		m.editOnly = b == wire.Edit && was == 0
		return
	}
	if was == wire.Edit && b == 0 && m.editOnly {
		if !m.saveTap() && !m.loadTap() && !m.mappingsTap() {
			m.editTap()
		}
		return
	}
	if m.cloneKey(b, down) {
		return
	}
	if m.selectKey(b, down) {
		return
	}
	dir := down & (wire.Up | wire.Down | wire.Left | wire.Right)
	switch {
	case b&wire.Edit != 0 && b&wire.Option != 0 && down&(wire.Edit|wire.Option) != 0:
		m.clear()
	case dir != 0 && b&wire.Edit != 0:
		if p, col := m.at(); col == "fx" && p != nil && *p != empty && dir&(wire.Up|wire.Down) != 0 {
			m.picking, m.pickAt = true, *p // edit+up/down on a command opens the picker on it
			break
		}
		m.adjust(dir)
	case dir != 0 && b&wire.Shift != 0:
		m.navigate(dir)
	case dir != 0 && b&wire.Option != 0:
		if m.kind == "song" && dir&(wire.Up|wire.Down) != 0 {
			m.move(dir, 16)
		}
		if m.kind == "instrument pool" && dir&(wire.Up|wire.Down) != 0 {
			dr, _ := step(dir)
			m.poolMove(dr*m.lay.Lists["instrument pool"].Jump, 0)
		}
		if m.kind == "midi mapping" && dir&(wire.Up|wire.Down) != 0 {
			dr, _ := step(dir)
			m.mapMove(dr*m.lay.Lists["midi mapping"].Jump, 0)
		}
		if m.kind == "groove" {
			dr, dc := step(dir)
			m.groove = clamp(m.groove+dc-dr*16, 0, 0xFF)
		}
		m.stepNumber(dir)
	case down == wire.Play && b == wire.Play:
		m.play()
	case dir != 0 && b&(wire.Modifiers) == 0:
		m.move(dir, 1)
	}
}

// step turns a direction button into a row and column move.
func step(dir wire.Buttons) (dr, dc int) {
	switch dir {
	case wire.Up:
		return -1, 0
	case wire.Down:
		return 1, 0
	case wire.Left:
		return 0, -1
	case wire.Right:
		return 0, 1
	}
	return 0, 0
}

// clamp keeps n between lo and hi.
func clamp(n, lo, hi int) int { return max(lo, min(hi, n)) }

// columns names the cursor columns of the current view.
func (m *M8) columns() []string {
	switch m.kind {
	case "chain":
		return names(m.lay.Chain.Columns)
	case "phrase":
		return names(m.lay.Phrase.Columns)
	case "groove":
		return names(m.lay.Groove.Columns)
	case "table":
		return names(m.lay.Table.Columns)
	}
	var out []string
	for t := 1; t <= m.lay.Song.Tracks; t++ {
		out = append(out, fmt.Sprintf("track%d", t))
	}
	return out
}

// names lists the names of grid columns.
func names(cs []profile.Column) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

// move moves the cursor n steps in a direction, scrolling the song view.
func (m *M8) move(dir wire.Buttons, n int) {
	dr, dc := step(dir)
	switch m.kind {
	case "song":
		m.songRow = clamp(m.songRow+dr*n, 0, 255)
		m.songTrack = clamp(m.songTrack+dc, 0, m.lay.Song.Tracks-1)
		if n == 16 { // a jump scrolls a page, the cursor keeping its place on screen
			m.songTop = clamp(m.songTop+dr*16, 0, 256-m.lay.GridRows)
		}
		m.scroll()
	case "chain":
		m.chainRow = clamp(m.chainRow+dr, 0, 15)
		m.chainCol = clamp(m.chainCol+dc, 0, len(m.columns())-1)
	case "phrase":
		m.phraseRow = clamp(m.phraseRow+dr, 0, 15)
		m.phrCol = clamp(m.phrCol+dc, 0, len(m.columns())-1)
	case "groove":
		m.grooveRow = clamp(m.grooveRow+dr, 0, 15)
	case "table":
		m.tableRow = clamp(m.tableRow+dr, 0, 15)
		m.tableCol = clamp(m.tableCol+dc, 0, len(m.columns())-1)
	case "mixer":
		m.mixerMove(dir)
	case "effect settings":
		m.effectsMove(dr, dc)
	case "scale":
		m.scaleMove(dr, dc)
	case "instrument pool":
		m.poolMove(dr, dc)
	case "midi mapping":
		m.mapMove(dr, dc)
	case "mix eq", "modfx eq", "delay eq", "reverb eq":
		m.eqMove(dr, dc)
	case "instrument":
		m.instAt = paramMove(m.instCellsNow(), m.instAt, dr, dc)
	case "inst. mods":
		if m.Instruments[m.inst].Type != 0 {
			m.modAt = paramMove(m.modCells(), m.modAt, dr, dc)
		}
	case "project":
		m.projectMove(dir)
	}
}

// navigate is shift+direction: into the chain or phrase under the cursor,
// or back out.
func (m *M8) navigate(dir wire.Buttons) {
	switch {
	case dir == wire.Right && m.kind == "song":
		if c := m.Song[m.songRow][m.songTrack]; c != empty {
			m.kind, m.chain = "chain", c
		}
	case dir == wire.Right && m.kind == "chain":
		if p := m.Chains[m.chain][m.chainRow].Phrase; p != empty {
			m.kind, m.phrase = "phrase", p
		}
	case dir == wire.Left && m.kind == "song":
		m.Live = !m.Live
	case dir == wire.Left && m.kind == "chain":
		m.kind = "song"
	case dir == wire.Left && m.kind == "phrase":
		m.kind = "chain"
	case dir == wire.Right && m.kind == "phrase":
		m.enterInstrument()
	case dir == wire.Right && m.kind == "instrument":
		m.kind, m.table = "table", m.inst
	case dir == wire.Left && m.kind == "table":
		m.kind = "instrument"
	case dir == wire.Up && m.kind == "instrument":
		m.kind = "inst. mods"
	case dir == wire.Down && m.kind == "inst. mods":
		m.kind = "instrument"
	case dir == wire.Up && m.kind == "inst. mods":
		m.kind, m.poolRow = "instrument pool", m.inst // the column stays from the last visit
		m.poolMove(0, 0)
	case dir == wire.Down && m.kind == "instrument pool":
		m.kind = "inst. mods"
	case dir == wire.Left && m.kind == "instrument":
		m.kind = "phrase"
	case dir == wire.Up && m.kind == "phrase":
		m.kind = "groove"
	case dir == wire.Down && m.kind == "groove":
		m.kind = "phrase"
	case dir == wire.Up && m.kind == "groove":
		m.kind, m.scale = "scale", m.Project.Scale
	case dir == wire.Down && m.kind == "scale":
		m.kind = "groove"
	case dir == wire.Down && m.kind == "song":
		m.openMixer()
	case dir == wire.Down && m.kind == "mixer":
		m.kind = "effect settings"
	case dir == wire.Up && m.kind == "effect settings":
		m.kind = "mixer"
	case dir == wire.Up && m.kind == "mixer":
		m.kind = "song"
	case dir == wire.Up && m.kind == "song":
		m.kind = "project"
	case dir == wire.Down && m.kind == "project":
		m.kind = "song"
	}
}

// at points at the value under the cursor, and names its column.
func (m *M8) at() (*int, string) {
	switch m.kind {
	case "song":
		return &m.Song[m.songRow][m.songTrack], "song"
	case "chain":
		r := &m.Chains[m.chain][m.chainRow]
		if m.chainCol == 0 {
			return &r.Phrase, "phrase"
		}
		return &r.Transpose, "transpose"
	case "mixer":
		if _, ok := m.Mixer[m.mixerAt]; !ok {
			return nil, "mixer" // EQ, the second input
		}
		v := m.Mixer[m.mixerLevel(m.mixerAt)]
		return &v, "mixer" // written back by adjust
	case "project":
		return nil, "project" // projectAdjust
	case "effect settings", "scale", "instrument pool", "inst. mods", "mix eq", "modfx eq", "delay eq", "reverb eq":
		return nil, m.kind // effectsAdjust, scaleAdjust
	case "groove":
		return &m.Grooves[m.groove][m.grooveRow], "ticks"
	case "table":
		return m.tableAt()
	case "instrument":
		return nil, "instrument"
	case "phrase":
	default:
		return nil, m.kind // the MIDI mappings, and any view without cells: EDIT does nothing
	}
	s := &m.Phrases[m.phrase][m.phraseRow]
	col := m.columns()[m.phrCol]
	switch col {
	case "note":
		return &s.Note, col
	case "volume":
		return &s.Volume, col
	case "instrument":
		return &s.Instrument, col
	}
	return fxAt(&s.FX, col)
}

// fxSlot is the effect slot (0-2) of a phrase column: 1 in "fx2_value".
func fxSlot(col string) int { return int(col[2] - '1') }

// bringFXValue gives the effect command under the phrase cursor the last
// value used, as a command inserted into an empty slot gets on the M8.
func (m *M8) bringFXValue() {
	if m.kind == "table" {
		m.Tables[m.table][m.tableRow].FX[fxSlot(m.columns()[m.tableCol])].Value = m.last["fx_value"]
		return
	}
	slot := fxSlot(m.columns()[m.phrCol])
	m.Phrases[m.phrase][m.phraseRow].FX[slot].Value = m.last["fx_value"]
}

// cellID identifies the cell under the cursor, to tell a double tap from
// two taps on different cells.
func (m *M8) cellID() string {
	return fmt.Sprintf("%s %d %d %d %d %d %d %d %d %d %d %d", m.kind, m.chain, m.phrase, m.songRow, m.songTrack, m.chainRow, m.chainCol,
		m.phraseRow*16+m.phrCol, m.groove, m.grooveRow, m.table, m.tableRow*16+m.tableCol)
}

// editTap is a lone EDIT press: it inserts the last value used in an empty
// cell, and a second tap on the same cell soon after picks an unused
// chain or phrase.
func (m *M8) editTap() {
	if m.openEQ() {
		return
	}
	p, col := m.at()
	if p == nil {
		return
	}
	id := m.cellID()
	double := id == m.tapCell && time.Since(m.tapAt) < m.prof.Firmware.Edit.DoubleTap
	m.tapCell, m.tapAt = id, time.Now()
	if double && m.MissDoubleTaps > 0 {
		m.MissDoubleTaps--
		m.tapCell = ""
		return
	}
	switch {
	case double && (col == "song" || col == "phrase"):
		*p = empty // the first tap's insert is replaced
		*p = m.unused(col)
		m.last[col] = *p
		m.tapCell = ""
	case *p == empty:
		*p = m.last[col]
		m.fillStep(col)
	}
}

// fillStep: a note inserted on an empty step brings the last volume and
// instrument used (Model:02, firmware 6.6.5).
func (m *M8) fillStep(col string) {
	if col == "fx" && (m.kind == "phrase" || m.kind == "table") { // a command brings the last value used
		m.bringFXValue()
		return
	}
	if col != "note" || m.kind != "phrase" {
		return
	}
	st := &m.Phrases[m.phrase][m.phraseRow]
	if st.Volume == empty {
		st.Volume = m.last["volume"]
	}
	if st.Instrument == empty {
		st.Instrument = m.last["instrument"]
	}
}

// unused is the first chain or phrase that nothing uses and that is empty.
func (m *M8) unused(col string) int {
	used := map[int]bool{}
	if col == "song" {
		for _, r := range m.Song {
			for _, c := range r {
				used[c] = true
			}
		}
		for c := range 0x100 {
			if !used[c] && slices.IndexFunc(m.Chains[c][:], func(r ChainRow) bool { return r.Phrase != empty }) < 0 {
				return c
			}
		}
		return empty
	}
	for _, ch := range m.Chains {
		for _, r := range ch {
			used[r.Phrase] = true
		}
	}
	for p := range 0x100 {
		if !used[p] && slices.IndexFunc(m.Phrases[p][:], func(s Step) bool { return s != emptyStep() }) < 0 {
			return p
		}
	}
	return empty
}

// clear is edit+option: it deletes a value (a note becomes OFF first).
func (m *M8) clear() {
	if m.onName() {
		m.deleteChar()
		return
	}
	p, col := m.at()
	if p == nil {
		return
	}
	switch {
	case col == "note" && *p == empty:
		*p = Off
	case col == "note" && m.kind == "phrase":
		// Deleting a note clears its step's volume and instrument too
		// (Model:02, firmware 6.6.5).
		st := &m.Phrases[m.phrase][m.phraseRow]
		st.Note, st.Volume, st.Instrument = empty, empty, empty
	case col == "transpose" || col == "fx_value":
		*p = 0
	default:
		*p = empty
	}
}

// adjust is edit+direction: small steps for left/right, large for up/down.
func (m *M8) adjust(dir wire.Buttons) {
	dr, dc := step(dir)
	switch m.kind {
	case "project":
		m.projectAdjust(dir)
		return
	case "effect settings":
		m.effectsAdjust(dc - dr*m.prof.Firmware.Edit.BigStep)
		return
	case "scale":
		m.scaleAdjust(dc)
		return
	case "instrument pool":
		m.poolAdjust(dc - dr*m.prof.Firmware.Edit.BigStep)
		return
	case "mix eq", "modfx eq", "delay eq", "reverb eq":
		m.eqAdjust(dr, dc)
		return
	case "instrument":
		m.instAdjust(dr, dc)
		return
	case "inst. mods":
		m.modAdjust(dr, dc)
		return
	case "groove":
		if dr != 0 && m.prof.Firmware.Edit.GrooveSwing {
			m.swing(-dr)
			return
		}
	}
	p, col := m.at()
	if p == nil {
		return
	}
	if col == "transpose" && *p == 0 && m.EmptyTransposes && dir == wire.Right {
		*p = clamp(m.last[col]+1, 0, 0xFF)
		m.last[col] = *p
		return
	}
	if *p == empty {
		// edit+right on an empty note inserts the last note plus a
		// semitone (Model:02, firmware 6.6.5).
		if col == "note" && dir == wire.Right && m.prof.Firmware.Edit.NoteInsertStep {
			*p = clamp(m.last[col]+1, 0, 119)
			m.last[col] = *p
			m.fillStep(col)
		}
		return
	}
	big := m.prof.Firmware.Edit.BigStep
	switch col {
	case "note":
		big = 12
	case "transpose":
		big = m.prof.Firmware.Edit.TransposeStep
	}
	d := dc - dr*big
	switch col {
	case "note":
		switch {
		case *p == Off:
		case dc != 0:
			*p = m.noteStep(*p, dc)
		default:
			*p = clamp(*p+d, 0, 119)
		}
	case "volume": // the M8 stops at its highest volume
		top := 0xFF
		if mv := m.prof.Firmware.Edit.MaxVolume; mv > 0 {
			top = mv
		}
		*p = clamp(*p+d, 0, top)
	case "fx": // within the command's group, as on the M8
		lo, hi := 0, m.mixerFX()
		if *p >= hi {
			lo, hi = hi, len(m.prof.Firmware.FX)
		}
		n := hi - lo
		*p = lo + ((*p-lo+d)%n+n)%n
	default:
		*p = clamp(*p+d, 0, 0xFF)
	}
	m.last[col] = *p
	if col == "mixer" {
		m.Mixer[m.mixerLevel(m.mixerAt)] = *p
	}
}

// -- drawing ---------------------------------------------------------------------

// putFunc writes text on the virtual screen from a cell on, in colours.
type putFunc func(r, c int, s string, fg, bg wire.Color)

// screen draws the current view as a 40x24 grid of cells from the layout:
// the view (or a picker or save screen over it), its title, the cursor in
// the accent, the track display and the view map.
func (m *M8) screen() [][]cell {
	rows, cols := 24, 40
	g := make([][]cell, rows)
	for r := range g {
		g[r] = make([]cell, cols)
		for c := range g[r] {
			g[r][c] = cell{' ', white, black}
		}
	}
	put := func(r, c int, s string, fg, bg wire.Color) {
		for i := range len(s) {
			if r < rows && c+i < cols {
				g[r][c+i] = cell{s[i], fg, bg}
			}
		}
	}
	// What shows: the view, or a picker or a save screen over it, which
	// has no title.
	kind := m.kind
	var title string
	var curRow, curCol, curW int
	if m.picking {
		kind = "picker"
		curRow, curCol, curW = m.drawPicker(put)
	}
	if m.charOpen {
		kind = "charpicker"
		curRow, curCol, curW = m.drawCharPicker(put)
	}
	if m.saving != saveNone || m.loading != saveNone {
		kind = "files"
		curRow, curCol, curW = m.drawFiles(put)
	}
	if m.losing != nil {
		kind = "prompt"
		curRow, curCol, curW = m.drawLose(put)
	}
	switch kind {
	case "song":
		title = "SONG"
		if m.Live {
			title = "LIVE (SHIFT+LEFT TO EXIT)"
		}
		curRow, curCol, curW = m.drawSong(put)
	case "chain":
		title = fmt.Sprintf("CHAIN %02X%s", m.chain, m.mark(m.chainUses(m.chain)))
		curRow, curCol, curW = m.drawChain(put)
	case "phrase":
		title = fmt.Sprintf("PHRASE %02X%s", m.phrase, m.mark(m.phraseUses(m.phrase)))
		curRow, curCol, curW = m.drawPhrase(put)
	case "mixer":
		title = "MIXER"
		curRow, curCol, curW = m.drawMixer(put)
	case "effect settings":
		title = "EFFECT SETTINGS"
		curRow, curCol, curW = m.drawEffects(put)
	case "scale":
		title = m.scaleTitle()
		curRow, curCol, curW = m.drawScale(put)
	case "project":
		title = "PROJECT"
		curRow, curCol, curW = m.drawProject(put)
	case "groove":
		title = fmt.Sprintf("GROOVE %02X", m.groove)
		curRow, curCol, curW = m.drawGroove(put)
	case "instrument":
		title = fmt.Sprintf("INST. %02X", m.inst)
		curRow, curCol, curW = m.drawInstrument(put)
	case "inst. mods":
		title = fmt.Sprintf("INST. MODS %02X", m.inst)
		curRow, curCol, curW = m.drawMods(put)
	case "mix eq", "modfx eq", "delay eq", "reverb eq":
		title = m.eqTitle()
		curRow, curCol, curW = m.drawEQ(put)
	case "instrument pool":
		title = "INSTRUMENT POOL"
		curRow, curCol, curW = m.drawPool(put)
	case "midi mapping":
		title = "MIDI MAPPING"
		curRow, curCol, curW = m.drawMappings(put)
	case "table":
		title = fmt.Sprintf("TABLE %02X", m.table)
		curRow, curCol, curW = m.drawTable(put)
	}
	put(m.lay.TitleRow, 1, title, white, black)
	m.drawMessage(put)
	for i := range curW {
		if time.Now().Before(m.cursorOffTill) {
			break // HideCursor
		}
		g[curRow][curCol+i].fg, g[curRow][curCol+i].bg = accent, cursor
	}
	if !slices.Contains(m.lay.NoTrackDisplay, kind) && kind != "prompt" { // the mappings fill the screen; the EQ editors and a prompt leave it blank
		m.drawTrackDisplay(put)
	}
	if !isEQ(kind) && kind != "midi mapping" && kind != "prompt" { // the EQ editors, the mappings and a prompt have no view map
		m.drawViewMap(g, put)
	}
	return g
}

// hex is a cell's value as two hex digits, or "--" when empty.
func hex(n int) string {
	if n == empty {
		return "--"
	}
	return fmt.Sprintf("%02X", n)
}

// drawSong draws the song view's rows from songTop, with the play markers,
// and returns its cursor. The cursor is not drawn while selecting.
func (m *M8) drawSong(put putFunc) (curRow, curCol, curW int) {
	lay, sl := m.lay, m.lay.Song
	for i := range lay.GridRows {
		r := m.songTop + i
		put(lay.GridTop+i, sl.RowCol, fmt.Sprintf("%02X", r), white, black)
		for t := range sl.Tracks {
			put(lay.GridTop+i, sl.TrackCol+sl.TrackStride*t, hex(m.Song[r][t]), white, black)
			if pr, ok := m.PlayRows[t+1]; ok && pr == r {
				put(lay.GridTop+i, sl.TrackCol+sl.TrackStride*t-1, ">", white, black)
			}
		}
	}
	curRow, curCol, curW = lay.GridTop+m.songRow-m.songTop, sl.TrackCol+sl.TrackStride*m.songTrack, sl.TrackWidth
	if m.sel != nil {
		curW = 0
	}
	return curRow, curCol, curW
}

// drawChain draws the chain view's rows, and returns its cursor, which is not
// drawn while selecting.
func (m *M8) drawChain(put putFunc) (curRow, curCol, curW int) {
	lay, cs := m.lay, m.lay.Chain.Columns
	for r, row := range m.Chains[m.chain] {
		put(lay.GridTop+r, 1, fmt.Sprintf("%X", r), white, black)
		put(lay.GridTop+r, cs[0].Col, hex(row.Phrase), white, black)
		put(lay.GridTop+r, cs[1].Col, fmt.Sprintf("%02X", row.Transpose), white, black)
	}
	c := cs[m.chainCol]
	if m.sel != nil {
		return lay.GridTop + m.chainRow, c.Col, 0
	}
	return lay.GridTop + m.chainRow, c.Col, c.Width
}

// drawPhrase draws the phrase view's steps, and returns its cursor.
func (m *M8) drawPhrase(put putFunc) (curRow, curCol, curW int) {
	lay, cs := m.lay, m.lay.Phrase.Columns
	for r, s := range m.Phrases[m.phrase] {
		row := lay.GridTop + r
		put(row, 1, fmt.Sprintf("%X", r), white, black)
		note := "---"
		if s.Note == Off {
			note = "OFF"
		} else if s.Note != empty {
			note = view.NoteName(s.Note)
		}
		put(row, cs[0].Col, note, white, black)
		put(row, cs[1].Col, hex(s.Volume), white, black)
		put(row, cs[2].Col, hex(s.Instrument), white, black)
		for i, f := range s.FX {
			cmd, val := "---", "00"
			if f.Command != empty {
				cmd, val = m.prof.Firmware.FX[f.Command].Name, fmt.Sprintf("%02X", f.Value)
			}
			put(row, cs[3+2*i].Col, cmd, white, black)
			put(row, cs[4+2*i].Col, val, white, black)
		}
	}
	c := cs[m.phrCol]
	return lay.GridTop + m.phraseRow, c.Col, c.Width
}

// drawCharPicker draws the character picker, which has no title: the keys,
// and RANDOM with the layout switch below them. It returns its cursor.
func (m *M8) drawCharPicker(put putFunc) (curRow, curCol, curW int) {
	cp := m.lay.CharPicker
	for r, keys := range cp.Keys {
		for c := range len(keys) {
			put(cp.FirstRow+r, cp.FirstCol+cp.Stride*c, keys[c:c+1], white, black)
		}
	}
	put(cp.FirstRow+len(cp.Keys)+1, cp.FirstCol, cp.Random+"      "+cp.KeysLayout, white, black)
	return cp.FirstRow + m.charR, cp.FirstCol + cp.Stride*m.charC, 1
}

// drawTrackDisplay draws the note of each playing track (its chain's first
// step), or a preview. The file screens hide it.
func (m *M8) drawTrackDisplay(put putFunc) {
	td := m.lay.TrackDisplay
	if m.saving != saveNone || m.loading != saveNone {
		return
	}
	for t := 1; t <= td.LastRow-td.FirstRow+1; t++ {
		note := "---"
		if n, ok := m.Preview[t]; ok {
			note = n
		}
		if r, ok := m.PlayRows[t]; ok {
			if c := m.Song[r][t-1]; c != empty {
				if p := m.Chains[c][0].Phrase; p != empty && m.Phrases[p][0].Note >= 0 && m.Phrases[p][0].Note != Off {
					note = view.NoteName(m.Phrases[p][0].Note)
				}
			}
		}
		put(td.FirstRow+t-1, td.FirstCol, fmt.Sprintf("%d %s", t, note), white, black)
	}
}

// drawViewMap draws the view map: P above, the main row, V below, with the
// current view in the accent.
func (m *M8) drawViewMap(g [][]cell, put putFunc) {
	vm := m.lay.ViewMap
	put(vm.FirstRow+1, vm.FirstCol, "P", white, black)
	put(vm.FirstRow+2, vm.FirstCol, "SCPIT", white, black)
	put(vm.FirstRow+3, vm.FirstCol, "V", white, black)
	switch m.kind {
	case "mixer": // the row below the main row
		g[vm.FirstRow+3][vm.FirstCol].fg = accent
	case "effect settings": // below the mixer
		put(vm.FirstRow+4, vm.FirstCol, "X", white, black)
		g[vm.FirstRow+4][vm.FirstCol].fg = accent
	case "project": // the row above
		g[vm.FirstRow+1][vm.FirstCol].fg = accent
	case "groove": // above the phrase
		put(vm.FirstRow+1, vm.FirstCol+2, "G", white, black)
		g[vm.FirstRow+1][vm.FirstCol+2].fg = accent
	case "inst. mods": // above the instrument
		put(vm.FirstRow+1, vm.FirstCol+3, "M", white, black)
		g[vm.FirstRow+1][vm.FirstCol+3].fg = accent
	case "instrument pool": // above the modulators
		put(vm.FirstRow+1, vm.FirstCol+3, "M", white, black)
		put(vm.FirstRow, vm.FirstCol+3, "P", white, black)
		g[vm.FirstRow][vm.FirstCol+3].fg = accent
	case "scale": // above the groove
		put(vm.FirstRow+1, vm.FirstCol+2, "G", white, black)
		put(vm.FirstRow, vm.FirstCol+2, "S", white, black)
		g[vm.FirstRow][vm.FirstCol+2].fg = accent
	default:
		i := slices.Index(m.prof.Firmware.Nav.MainRow, m.kind)
		g[vm.FirstRow+2][vm.FirstCol+i].fg = accent
	}
}

// mark is the title mark of an item that is used more than once.
func (m *M8) mark(uses int) string {
	if uses > 1 {
		return "^"
	}
	return ""
}

// chainUses counts the song cells holding chain c.
func (m *M8) chainUses(c int) int {
	n := 0
	for _, r := range m.Song {
		for _, x := range r {
			if x == c {
				n++
			}
		}
	}
	return n
}

// phraseUses counts the chain rows holding phrase p.
func (m *M8) phraseUses(p int) int {
	n := 0
	for _, ch := range m.Chains {
		for _, r := range ch {
			if r.Phrase == p {
				n++
			}
		}
	}
	return n
}

// redraw sends what changed since the last draw. After R, or when the
// title changes (another view), it clears the screen and draws it whole,
// as the M8 does; otherwise only the cells that changed. Nothing is sent
// before E.
func (m *M8) redraw() {
	if !m.enabled || time.Now().Before(m.blankTill) {
		return
	}
	g := m.screen()
	cell := m.prof.Hardware.Fonts[0].Cell
	full := m.drawn == nil || m.title(m.drawn) != m.title(g)
	if full {
		size := m.prof.Hardware.Screen
		p := []byte{0xFE}
		p = binary.LittleEndian.AppendUint16(p, 0)
		p = binary.LittleEndian.AppendUint16(p, 0)
		p = binary.LittleEndian.AppendUint16(p, uint16(size.X))
		p = binary.LittleEndian.AppendUint16(p, uint16(size.Y))
		bg := m.paint(black)
		m.send(append(p, bg.R, bg.G, bg.B))
	}
	for r := range g {
		for c, x := range g[r] {
			if full && x.ch == ' ' && x.bg == black || !full && m.drawn[r][c] == x {
				continue
			}
			p := []byte{0xFD, x.ch}
			p = binary.LittleEndian.AppendUint16(p, uint16(c*cell.X))
			p = binary.LittleEndian.AppendUint16(p, uint16(r*cell.Y))
			fg, bg := m.paint(x.fg), m.paint(x.bg)
			m.send(append(p, fg.R, fg.G, fg.B, bg.R, bg.G, bg.B))
		}
	}
	m.drawn = g
}

// title is the text of the title row, to notice a change of view.
func (m *M8) title(g [][]cell) string {
	var b []byte
	for _, c := range g[m.lay.TitleRow] {
		b = append(b, c.ch)
	}
	return string(b)
}

// Text is the screen as text, for test failures.
func (m *M8) Text() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var lines []string
	for _, r := range m.screen() {
		var b []byte
		for _, c := range r {
			b = append(b, c.ch)
		}
		lines = append(lines, strings.TrimRight(string(b), " "))
	}
	return strings.Join(lines, "\n")
}

// -- the effect picker -------------------------------------------------------------

// mixerFX is where the second group of commands (mixer and effects) starts.
func (m *M8) mixerFX() int {
	return slices.IndexFunc(m.prof.Firmware.FX, func(f profile.FXCommand) bool { return f.Name == "VMV" })
}

// pickerSections are the picker's groups: first and end command indexes.
func (m *M8) pickerSections() [][2]int {
	mid := m.mixerFX()
	return [][2]int{{0, mid}, {mid, len(m.prof.Firmware.FX)}}
}

// pickerPlace is a command's section, row and column in the picker.
func (m *M8) pickerPlace(i int) (sec, row, col int) {
	for s, b := range m.pickerSections() {
		if i >= b[0] && i < b[1] {
			return s, (i - b[0]) / 8, (i - b[0]) % 8
		}
	}
	return 0, 0, 0
}

// pick acts on buttons while the picker is open: arrows move its cursor,
// OPTION deletes the command (edit+option), and letting go of EDIT writes
// the command under the cursor. The caller holds the lock.
func (m *M8) pick(b, was, down wire.Buttons) {
	switch {
	case b&wire.Edit == 0:
		if p, col := m.at(); col == "fx" && p != nil {
			if *p == empty && m.kind == "phrase" {
				// A command picked into an empty slot brings the last value
				// used, as on the M8.
				m.bringFXValue()
			}
			*p = m.pickAt
			m.last[col] = *p
		}
		m.picking = false
		return
	case down&wire.Option != 0:
		m.picking = false
		m.clear()
		return
	}
	secs := m.pickerSections()
	s, r, c := m.pickerPlace(m.pickAt)
	at := func(s, r, c int) int { // the command at a place, clamped to its row
		b := secs[s]
		first := b[0] + r*8
		return min(first+c, b[1]-1)
	}
	rows := func(s int) int { return (secs[s][1] - secs[s][0] + 7) / 8 }
	switch {
	case down&wire.Left != 0 && c > 0:
		m.pickAt = at(s, r, c-1)
	case down&wire.Right != 0 && at(s, r, c+1) != m.pickAt && (at(s, r, c+1)-secs[s][0])/8 == r:
		m.pickAt = at(s, r, c+1)
	case down&wire.Down != 0 && r+1 < rows(s):
		m.pickAt = at(s, r+1, c)
	case down&wire.Down != 0 && s+1 < len(secs):
		m.pickAt = at(s+1, 0, c)
	case down&wire.Up != 0 && r > 0:
		m.pickAt = at(s, r-1, c)
	case down&wire.Up != 0 && s > 0:
		m.pickAt = at(s-1, rows(s-1)-1, c)
	}
}

// drawPicker draws the picker: the section titles, and the open section's
// commands below its title, 8 to a row.
func (m *M8) drawPicker(put putFunc) (curRow, curCol, curW int) {
	p := m.lay.Picker
	names := []string{"SEQUENCER FX", "MIXER/EFFECTS"}
	open, _, _ := m.pickerPlace(m.pickAt)
	put(6, p.FirstCol, m.prof.Firmware.FX[m.pickAt].Help, white, black)
	r := 9
	for s, b := range m.pickerSections() {
		put(r, p.FirstCol, p.HeaderMark+names[s], white, black)
		r++
		if s != open {
			continue
		}
		r++
		for i := b[0]; i < b[1]; i++ {
			row, col := r+(i-b[0])/8, p.FirstCol+p.Stride*((i-b[0])%8)
			put(row, col, m.prof.Firmware.FX[i].Name, white, black)
			if i == m.pickAt {
				curRow, curCol, curW = row, col, p.Width
			}
		}
		r += (b[1]-b[0]+7)/8 + 1
	}
	return curRow, curCol, curW
}

// -- playback ----------------------------------------------------------------------

// play is PLAY: anything playing stops; in the song view, a stopped song
// plays every track with a chain on the cursor row. A track empty there
// plays the chains above, from the first row of their block, with its
// play marker there (6.6.5: from an empty row 01, tracks with a chain on
// row 00 played it). The caller holds the lock.
func (m *M8) play() {
	if len(m.PlayRows) > 0 {
		m.PlayRows, m.Preview = nil, nil
		return
	}
	if m.kind != "song" {
		return
	}
	for t := range m.Song[m.songRow] {
		r := m.songRow
		if m.Song[r][t] == empty {
			for r >= 0 && m.Song[r][t] == empty {
				r--
			}
			if r < 0 {
				continue // no chain on the row or above: silent
			}
			for r > 0 && m.Song[r-1][t] != empty {
				r--
			}
		}
		if m.PlayRows == nil {
			m.PlayRows = map[int]int{}
		}
		m.PlayRows[t+1] = r
	}
	for t, row := range m.StartRows {
		if m.PlayRows == nil {
			m.PlayRows = map[int]int{}
		}
		m.PlayRows[t] = row
	}
}

// Playing tells whether the song plays.
func (m *M8) Playing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.PlayRows) > 0
}

// paint is the colour the theme draws for c.
func (m *M8) paint(c wire.Color) wire.Color {
	if t, ok := m.Theme[c]; ok {
		return t
	}
	return c
}

// The default theme's colours, for a Theme to replace.
var (
	ColorText      = white
	ColorBG        = black
	ColorAccent    = accent
	ColorCursor    = cursor
	ColorLabel     = labelColor
	ColorRowAccent = rowAccent
)

// swing is edit+up (d 1) or edit+down (d -1) on a groove's ticks: a tick
// moves from the next row to the cursor's, or back, as the manual says
// (p. 26). Seen on 6.6.5 on row 0 of a two-step groove only: 06 06 gave
// 07 05, and further edit+up down to 00 on row 1. The cursor's last row
// pairs with the row above, and an empty row changes nothing (guesses).
func (m *M8) swing(d int) {
	g := &m.Grooves[m.groove]
	r, other := m.grooveRow, m.grooveRow+1
	if other == len(g) {
		other = r - 1
	}
	a, b := &g[r], &g[other]
	if *a == empty || *b == empty || *a+d < 0 || *a+d > 0xFF || *b-d < 0 || *b-d > 0xFF {
		return
	}
	*a, *b = *a+d, *b-d
}

// drawGroove draws the groove view's ticks, and returns its cursor.
func (m *M8) drawGroove(put putFunc) (curRow, curCol, curW int) {
	lay, c := m.lay, m.lay.Groove.Columns[0]
	for r, t := range m.Grooves[m.groove] {
		put(lay.GridTop+r, 1, fmt.Sprintf("%X", r), white, black)
		put(lay.GridTop+r, c.Col, hex(t), white, black)
	}
	return lay.GridTop + m.grooveRow, c.Col, c.Width
}
