package vm8

import (
	"strings"
	"testing"

	"omm8/internal/profile"
	"omm8/internal/wire"
)

// The virtual M8 against what the recordings and md/protocol-notes.md say
// the M8 does (Model:02, firmware 6.6.5).

// newOn is a virtual M8 showing view kind.
func newOn(kind string) *M8 {
	m := New(profile.Fallback())
	m.Do(func(m *M8) { m.kind = kind })
	return m
}

// TestEditOnMappings checks that EDIT, alone or with a direction, does
// nothing on the MIDI mappings: the virtual M8 edits none (it panicked).
func TestEditOnMappings(t *testing.T) {
	m := newOn("midi mapping")
	m.Do(func(m *M8) { m.mapCol = 2 })
	before := m.Text()
	for _, c := range []wire.Buttons{wire.Edit | wire.Right, wire.Edit, wire.Edit | wire.Up} {
		m.UserPress(c)
	}
	if got := m.Text(); got != before {
		t.Fatalf("EDIT changed the mappings:\n%s", got)
	}
}

// TestListPages checks option+up/down on the MIDI mappings and the pool:
// 8 rows, and a cursor that leaves the screen scrolls it by those 8
// (midi-mappings recording: cursor 8 on first row 0, then 16 on 8).
func TestListPages(t *testing.T) {
	m := newOn("midi mapping")
	m.Do(func(m *M8) { m.mapCol = 2 })
	for _, want := range [][2]int{{8, 0}, {16, 8}} {
		m.UserPress(wire.Option | wire.Down)
		if m.mapRow != want[0] || m.mapTop != want[1] {
			t.Fatalf("option+down: cursor %d first row %d, want %v", m.mapRow, m.mapTop, want)
		}
	}
	for _, want := range [][2]int{{8, 8}, {0, 0}} {
		m.UserPress(wire.Option | wire.Up)
		if m.mapRow != want[0] || m.mapTop != want[1] {
			t.Fatalf("option+up: cursor %d first row %d, want %v", m.mapRow, m.mapTop, want)
		}
	}
	// One row at a time, the list scrolls by one (instrument-pool recording).
	m = newOn("midi mapping")
	for range 16 {
		m.UserPress(wire.Down)
	}
	if m.mapRow != 16 || m.mapTop != 1 {
		t.Fatalf("down: cursor %d first row %d, want 16 and 1", m.mapRow, m.mapTop)
	}

	p := newOn("instrument pool")
	p.Do(func(m *M8) {
		for i := range m.Pool {
			m.Pool[i].Name = "X"
		}
	})
	p.UserPress(wire.Option | wire.Down)
	p.UserPress(wire.Option | wire.Down)
	if p.poolRow != 16 || p.poolTop != 8 {
		t.Fatalf("pool option+down twice: cursor %d first row %d, want 16 and 8", p.poolRow, p.poolTop)
	}
}

// TestPoolKeepsColumn checks that the pool's cursor keeps its column
// between visits, and opens on the instrument the instrument view showed.
func TestPoolKeepsColumn(t *testing.T) {
	m := newOn("inst. mods")
	m.UserPress(wire.Shift | wire.Up)
	m.UserPress(wire.Right)
	m.UserPress(wire.Right)
	m.UserPress(wire.Shift | wire.Down)
	if m.kind != "inst. mods" {
		t.Fatalf("shift+down from the pool: %s", m.kind)
	}
	m.UserPress(wire.Shift | wire.Up)
	if m.kind != "instrument pool" || m.poolCol != 2 || m.poolRow != m.inst {
		t.Fatalf("back in the pool: %s, column %d, row %d", m.kind, m.poolCol, m.poolRow)
	}
}

// TestEmptyMappingRow checks an empty mapping's row: DEST is blank, as in
// the midi-mappings recording (" 01 -- --- -- -->--").
func TestEmptyMappingRow(t *testing.T) {
	m := newOn("midi mapping")
	m.Do(func(m *M8) {
		m.Mappings[0] = Mapping{Channel: 1, CC: 74, Value: empty, Min: 0, Max: 0xFF, Dest: "I00:CUTOFF"}
	})
	lines := strings.Split(m.Text(), "\n")
	top := m.lay.GridTop
	if got := lines[top]; !strings.HasSuffix(got, "I00:CUTOFF") {
		t.Fatalf("mapping 00: %q", got)
	}
	if got, want := lines[top+1], " 01 -- --- -- -->--"; got != want {
		t.Fatalf("empty mapping 01: %q, want %q", got, want)
	}
}

// TestPlayFromEmptyRow checks PLAY on a song row where tracks are empty:
// each plays the chains above it, from the first row of their block, with
// its play marker there, and a track with nothing above stays silent (seen
// on 6.6.5: from an empty row 01, tracks 1, 7 and 8 played row 00).
func TestPlayFromEmptyRow(t *testing.T) {
	m := newOn("song")
	m.Do(func(m *M8) {
		m.Song[0][0], m.Song[0][6], m.Song[0][7] = 0x00, 0xFD, 0xFE
		m.Song[2][1], m.Song[3][1] = 0x01, 0x02 // a block on rows 02-03
		m.Song[5][2] = 0x03                     // below the start row
		m.songRow = 4
	})
	m.UserPress(wire.Play)
	var got map[int]int
	m.Do(func(m *M8) { got = m.PlayRows })
	want := map[int]int{1: 0, 2: 2, 7: 0, 8: 0}
	if len(got) != len(want) {
		t.Fatalf("play rows %v, want %v", got, want)
	}
	for track, row := range want {
		if got[track] != row {
			t.Fatalf("play rows %v, want %v", got, want)
		}
	}
	if lines := strings.Split(m.Text(), "\n"); !strings.Contains(lines[m.lay.GridTop], ">") || !strings.Contains(lines[m.lay.GridTop+2], ">") {
		t.Fatalf("no play markers on rows 00 and 02:\n%s", m.Text())
	}
}
