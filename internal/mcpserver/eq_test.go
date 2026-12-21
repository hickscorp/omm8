package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

// m8_eq reads an EQ editor, sets names and numbers (stepping to the
// nearest the M8 has), and goes back.
func TestEQTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_eq", map[string]any{"eq": "mix"})
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"LOW TYPE": "LOWSHELF"`) || !strings.Contains(out, `"MID FREQ": "1000"`) {
		t.Fatalf("read: %s", out)
	}
	// Again: the mixer opens with its cursor on EQ, and ignores the first
	// EDIT, as on the M8.
	if out := call(t, cs, "m8_eq", map[string]any{"eq": "mix"}); !strings.HasPrefix(out, "ok\n") {
		t.Fatalf("read again: %s", out)
	}
	// FREQ steps by ratios: 1500 has no step from 1000, 1492 is the nearest.
	out = call(t, cs, "m8_eq", map[string]any{"eq": "DELAY", "params": map[string]any{
		"low gain": "-3", "MID FREQ": "1.5k", "HIGH TYPE": "bell", "MID Q": "53", "LOW MODE": "SIDE"}, "force": true})
	for _, want := range []string{`"LOW GAIN": "-03.00"`, `"MID FREQ": "1492"`, `"HIGH TYPE": "BELL"`, `"MID Q": "53"`, `"LOW MODE": "SIDE"`,
		`"cell":"delay eq LOW GAIN","before":"00.00","after":"-03.00"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("write: no %s in %s", want, out)
		}
	}
	m8.Do(func(m *vm8.M8) {
		if b := m.EQs["delay eq"]; b[0].Gain != -300 || b[1].Freq != 1492 || b[2].Type != 2 {
			t.Errorf("delay eq %+v", *b)
		}
	})
	// A value the M8 doesn't have: the nearest (GAIN steps by 0.25 here).
	out = call(t, cs, "m8_eq", map[string]any{"eq": "REVERB", "params": map[string]any{"MID GAIN": "1.1"}, "force": true})
	if !strings.Contains(out, `"MID GAIN": "01.00"`) {
		t.Fatalf("nearest: %s", out)
	}
	if out := call(t, cs, "m8_screen", nil); !strings.Contains(out, " 3  SONG") {
		t.Fatalf("not put back:\n%s", out)
	}
	for params, want := range map[string]string{
		"LOW SHAPE": "FAILED: no 'LOW SHAPE' in an EQ",
		"MID TYPE":  "FAILED: MID TYPE is one of LOWCUT",
		"HIGH GAIN": "FAILED: HIGH GAIN is a number",
	} {
		if out := call(t, cs, "m8_eq", map[string]any{"eq": "MIX", "params": map[string]any{params: "LOUD"}, "force": true}); !strings.HasPrefix(out, want) {
			t.Errorf("%s: %s", params, out)
		}
	}
	if out := call(t, cs, "m8_eq", map[string]any{"eq": "INST"}); !strings.HasPrefix(out, "FAILED: no EQ 'INST'; there are DELAY, MIX, MODFX, REVERB") {
		t.Errorf("unknown EQ: %s", out)
	}
}

// A GAIN below zero has its sign left of the cursor, as on the M8
// (device pass 2 on 6.6.5): m8_eq reads it with its sign and steps to it,
// and a gain past -40 dB is refused before any press.
func TestEQToolNegativeGain(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_eq", map[string]any{"eq": "MIX", "params": map[string]any{"LOW GAIN": "-10"}, "force": true})
	if !strings.Contains(out, `"LOW GAIN": "-10.00"`) || !strings.Contains(out, `"cell":"mix eq LOW GAIN","before":"00.00","after":"-10.00"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if g := m.EQs["mix eq"][0].Gain; g != -1000 {
			t.Errorf("LOW GAIN %d, want -1000", g)
		}
	})
	if out := call(t, cs, "m8_eq", map[string]any{"eq": "MIX"}); !strings.Contains(out, `"LOW GAIN": "-10.00"`) {
		t.Fatalf("read back: %s", out)
	}
	presses := m8.Presses()
	out = call(t, cs, "m8_eq", map[string]any{"eq": "MIX", "params": map[string]any{"LOW GAIN": "-41"}, "force": true})
	if !strings.HasPrefix(out, "FAILED: LOW GAIN is -40 to 40 dB, got '-41'") {
		t.Fatalf("-41: %s", out)
	}
	if n := m8.Presses() - presses; n != 0 {
		t.Errorf("-41 pressed %d buttons", n)
	}
	m8.Do(func(m *vm8.M8) {
		if g := m.EQs["mix eq"][0].Gain; g != -1000 {
			t.Errorf("LOW GAIN %d after -41, want -1000", g)
		}
	})
}
