package wire

import (
	"fmt"
	"strings"
)

// Buttons is the button state, one bit per button, as sent in 'C' messages.
type Buttons uint8

// The M8's buttons.
const (
	Edit Buttons = 1 << iota
	Option
	Right
	Play
	Shift
	Down
	Up
	Left
)

// Modifiers go down first and come up last in a chord.
const Modifiers = Shift | Edit | Option

// buttonNames are the words ParseChord accepts, with their short forms.
var buttonNames = map[string]Buttons{
	"edit": Edit, "e": Edit,
	"option": Option, "opt": Option, "o": Option,
	"shift": Shift, "s": Shift,
	"play": Play, "p": Play,
	"up": Up, "down": Down, "left": Left, "right": Right,
}

// chordOrder is the order buttons are named in a chord.
var chordOrder = []struct {
	name string
	b    Buttons
}{
	{"shift", Shift}, {"edit", Edit}, {"option", Option}, {"play", Play},
	{"up", Up}, {"down", Down}, {"left", Left}, {"right", Right},
}

// ParseChord reads a chord such as "shift+up" or "edit+right".
func ParseChord(s string) (Buttons, error) {
	var b Buttons
	for _, part := range strings.Split(strings.ToLower(s), "+") {
		bit, ok := buttonNames[strings.TrimSpace(part)]
		if !ok {
			return 0, fmt.Errorf("unknown button %q in %q", part, s)
		}
		b |= bit
	}
	if b == 0 {
		return 0, fmt.Errorf("empty chord %q", s)
	}
	return b, nil
}

// String names the chord, "shift+up", or "none".
func (b Buttons) String() string {
	var parts []string
	for _, c := range chordOrder {
		if b&c.b != 0 {
			parts = append(parts, c.name)
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, "+")
}
