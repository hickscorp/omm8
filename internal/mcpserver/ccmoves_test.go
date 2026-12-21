package mcpserver

import (
	"strings"
	"testing"
	"time"

	"omm8/internal/vm8"
)

// vm8MIDI is the virtual M8's USB MIDI input: CCs set what they are
// mapped to; notes do nothing.
type vm8MIDI struct{ m8 *vm8.M8 }

func (v vm8MIDI) CC(channel, cc, value int) error { return v.m8.CC(channel, cc, value) }
func (vm8MIDI) NoteOn(_, _, _ int) error          { return nil }
func (vm8MIDI) NoteOff(_, _ int) error            { return nil }
func (vm8MIDI) Close() error                      { return nil }

// A CC omm8 sends through a mapping it read moves the instrument out of
// sight; seen later, the change is omm8's, so the instrument omm8 set up
// from NONE is still its own, and a TYPE change confirms LOSE CHANGES
// (device pass: refused as the player's).
func TestOwnCCMovesKeepTheInstrument(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	s.midi = vm8MIDI{m8}
	m8.Do(func(m *vm8.M8) { // a phrase, which the instrument views open from
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
	})
	if out := call(t, cs, "m8_instrument", map[string]any{"number": "00", "type": "WAVSYNTH",
		"params": map[string]any{"CUTOFF": "20"}}); !strings.HasPrefix(out, "ok") {
		t.Fatalf("set up: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		m.Mappings[0] = vm8.Mapping{Channel: 1, CC: 20, Value: -1, Min: 0, Max: 0xFF, Dest: "I00:CUTOFF"}
	})
	if out := call(t, cs, "m8_midi_mappings", nil); !strings.Contains(out, `"count": 1`) {
		t.Fatalf("mappings: %s", out)
	}
	call(t, cs, "m8_goto", map[string]any{"view": "song"})
	if out := call(t, cs, "m8_midi_cc", map[string]any{"cc": 20, "value": 127}); !strings.Contains(out, "(instrument 00 CUTOFF)") {
		t.Fatalf("cc: %s", out)
	}
	time.Sleep(1500 * time.Millisecond) // past the move and its settle
	call(t, cs, "m8_read", map[string]any{"what": "instrument", "number": "00"})
	out := call(t, cs, "m8_instrument", map[string]any{"number": "00", "type": "MACROSYN"})
	if !strings.HasPrefix(out, "ok") || !strings.Contains(out, "confirmed LOSE CHANGES") {
		t.Fatalf("type change: %s", out)
	}
	if strings.Contains(out, `"source":"user"`) {
		t.Fatalf("omm8's CC taken for the player's: %s", out)
	}
	var typ int
	m8.Do(func(m *vm8.M8) { typ = m.Instruments[0].Type })
	if typ != 2 {
		t.Fatalf("instrument 00 type %d", typ)
	}
}
