package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

func TestMixerTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	// Reading presses its way to the mixer, then puts the user back.
	out := call(t, cs, "m8_mixer", nil)
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"DJF": "80"`) || !strings.Contains(out, `"TRACK 8": "E0"`) {
		t.Fatalf("read: %s", out)
	}
	out = call(t, cs, "m8_mixer", map[string]any{"params": map[string]any{"mix": "c0", "TRACK 2": "90"}, "force": true})
	if !strings.Contains(out, `"cell":"mixer MIX","before":"F0","after":"C0"`) ||
		!strings.Contains(out, `"cell":"mixer TRACK 2","before":"E0","after":"90"`) || !strings.Contains(out, `"MIX": "C0"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if m.Mixer["MIX"] != 0xC0 || m.Mixer["TRACK 2"] != 0x90 {
			t.Errorf("MIX %02X, TRACK 2 %02X", m.Mixer["MIX"], m.Mixer["TRACK 2"])
		}
	})
	// The user was in the song view, on track 1: they are back there.
	if out := call(t, cs, "m8_screen", nil); !strings.Contains(out, " 3  SONG") || !strings.Contains(out, "cursor: row 6 col 4-5") {
		t.Fatalf("not put back:\n%s", out)
	}
	if out := call(t, cs, "m8_mixer", map[string]any{"params": map[string]any{"VOLUME": "10"}, "force": true}); !strings.Contains(out,
		"FAILED: the mixer has no 'VOLUME'") {
		t.Fatalf("typo: %s", out)
	}
}

func TestMixerNameGivenTwice(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	if out := call(t, cs, "m8_mixer", map[string]any{"params": map[string]any{"mix": "10", "MIX": "20"}}); out != "FAILED: MIX is given twice" {
		t.Fatalf("%s", out)
	}
}
