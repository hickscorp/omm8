package vm8

import (
	"fmt"
	"strings"

	"omm8/internal/wire"
)

// The mixer view, as toured on a Model:02 with firmware 6.6.5: its cursor
// moves are not a grid, and its track column is the song view's.

// mixerStops are the places the mixer's cursor stops at that hold no level
// omm8 sets: the EQ button and the second input ('--' until dual mono).
var mixerStops = map[string][2]int{"EQ": {16, 28}, "INPUT2": {17, 16}}

// mixerMoves is where each move goes; a move not listed goes nowhere. The
// moves seen on the M8 are here as seen (right from OUTPUT VOL to track 8,
// right along the tracks to EQ, MIX, LIM and DJF, left back to track 1,
// the send rows); the others are guesses that keep the shape.
var mixerMoves = map[string]map[wire.Buttons]string{
	"OUTPUT VOL": {wire.Right: "TRACK 8", wire.Down: "TRACK 5"},
	"EQ":         {wire.Up: "TRACK 8", wire.Left: "TRACK 8", wire.Right: "MIX", wire.Down: "MIX"},
	"MX":         {wire.Up: "TRACK 1", wire.Left: "TRACK 1", wire.Right: "DE"},
	"DE":         {wire.Up: "TRACK 2", wire.Left: "MX", wire.Right: "RE"},
	"RE":         {wire.Up: "TRACK 3", wire.Left: "DE", wire.Right: "INPUT"},
	"INPUT":      {wire.Up: "TRACK 5", wire.Left: "RE", wire.Right: "INPUT2", wire.Down: "INPUT MX"},
	"INPUT2":     {wire.Up: "TRACK 6", wire.Left: "INPUT", wire.Right: "USB", wire.Down: "INPUT MX"},
	"USB":        {wire.Up: "TRACK 7", wire.Left: "INPUT2", wire.Right: "MIX", wire.Down: "USB MX"},
	"MIX":        {wire.Up: "EQ", wire.Left: "USB", wire.Right: "LIM", wire.Down: "LIM"},
	"LIM":        {wire.Up: "MIX", wire.Left: "MIX", wire.Right: "DJF", wire.Down: "DJF"},
	"DJF":        {wire.Up: "LIM", wire.Left: "LIM", wire.Down: "OTT"},
	"OTT":        {wire.Up: "DJF", wire.Left: "DJF"},
	"INPUT MX":   {wire.Up: "INPUT", wire.Down: "INPUT DE", wire.Right: "USB MX"},
	"INPUT DE":   {wire.Up: "INPUT MX", wire.Down: "INPUT RE", wire.Right: "USB DE"},
	"INPUT RE":   {wire.Up: "INPUT DE", wire.Right: "USB RE"},
	"USB MX":     {wire.Up: "USB", wire.Down: "USB DE", wire.Left: "INPUT MX"},
	"USB DE":     {wire.Up: "USB MX", wire.Down: "USB RE", wire.Left: "INPUT DE"},
	"USB RE":     {wire.Up: "USB DE", wire.Left: "INPUT RE"},
}

// init adds the track volumes to mixerMoves: a row of eight, each above
// its block of sends.
func init() {
	below := []string{"MX", "DE", "RE", "INPUT", "INPUT", "INPUT2", "USB", "USB"}
	for t := 1; t <= 8; t++ {
		moves := map[wire.Buttons]string{wire.Up: "OUTPUT VOL", wire.Down: below[t-1],
			wire.Left: trackCell(max(t-1, 1)), wire.Right: trackCell(t + 1)}
		if t == 8 {
			moves[wire.Right] = "EQ"
		}
		mixerMoves[trackCell(t)] = moves
	}
}

// trackCell names track t's volume.
func trackCell(t int) string { return fmt.Sprintf("TRACK %d", t) }

// newMixer is a new project's mixer. OUTPUT VOL is the headphone jack's
// level, SPEAKER VOL the speaker's: two levels, on one row (mixerLevel).
func newMixer() map[string]int {
	levels := map[string]int{"OUTPUT VOL": 0xF0, "SPEAKER VOL": 0xF0, "MX": 0xE0, "DE": 0xE0, "RE": 0xE0, "INPUT": 0, "USB": 0,
		"INPUT MX": 0, "INPUT DE": 0, "INPUT RE": 0, "USB MX": 0, "USB DE": 0, "USB RE": 0,
		"MIX": 0xF0, "LIM": 0, "DJF": 0x80, "OTT": 0}
	for t := 1; t <= 8; t++ {
		levels[trackCell(t)] = 0xE0
	}
	return levels
}

// mixerLevel is the level a mixer cell shows: the output row shows the
// headphone level, labelled OUTPUT VOL, with a headset in the jack, and
// the speaker's, labelled SPEAKER VOL, without (6.6.5).
func (m *M8) mixerLevel(name string) string {
	if name == "OUTPUT VOL" && !m.Headset {
		return "SPEAKER VOL"
	}
	return name
}

// openMixer is shift+down from the song view. The cursor is where it was
// left, but on the track row it follows the song view's track.
func (m *M8) openMixer() {
	m.kind, m.mixerFresh = "mixer", true
	if strings.HasPrefix(m.mixerAt, "TRACK ") {
		m.mixerAt = trackCell(m.songTrack + 1)
	}
}

// mixerMove moves the mixer's cursor. The first move after the mixer opens
// is ignored, as on the M8; a move on the track row moves the song view's
// track too.
func (m *M8) mixerMove(dir wire.Buttons) {
	if m.mixerFresh {
		m.mixerFresh = false
		return
	}
	next, ok := mixerMoves[m.mixerAt][dir]
	if !ok {
		return
	}
	m.mixerAt = next
	var t int
	if _, err := fmt.Sscanf(next, "TRACK %d", &t); err == nil {
		m.songTrack = t - 1
	}
}

// drawMixer draws the mixer's labels and levels, and returns its cursor.
func (m *M8) drawMixer(put putFunc) (curRow, curCol, curW int) {
	for _, l := range []struct {
		r, c int
		s    string
	}{
		{5, 1, m.mixerLevel("OUTPUT VOL")}, {16, 28, "EQ"}, {17, 16, "--"},
		{18, 1, "MX DE RE"}, {18, 13, "INPUT USB"},
		{19, 10, "MX"}, {20, 10, "DE"}, {21, 10, "RE"},
		{17, 24, "MIX"}, {18, 24, "LIM"}, {19, 24, "DJF"}, {20, 24, "OTT"},
	} {
		put(l.r, l.c, l.s, white, black)
	}
	for _, c := range m.lay.Placed["mixer"] {
		put(c.Row, c.Col, fmt.Sprintf("%02X", m.Mixer[m.mixerLevel(c.Name)]), white, black)
		if c.Name == m.mixerAt {
			curRow, curCol, curW = c.Row, c.Col, c.Width
		}
	}
	if at, ok := mixerStops[m.mixerAt]; ok {
		curRow, curCol, curW = at[0], at[1], 2
	}
	return curRow, curCol, curW
}
