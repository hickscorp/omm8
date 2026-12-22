package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

func TestEffectsTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_effects", nil)
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"MODFX MOD TYPE": "00CHORUS"`) ||
		!strings.Contains(out, `"REVERB STEREO WIDTH": "FF"`) {
		t.Fatalf("read: %s", out)
	}
	out = call(t, cs, "m8_effects", map[string]any{"params": map[string]any{
		"delay  feedback": "a0", "MODFX MOD TYPE": "phaser", "DELAY TIME L:R": "20:40"}, "force": true})
	if !strings.Contains(out, `"cell":"effects DELAY FEEDBACK","before":"80","after":"A0"`) ||
		!strings.Contains(out, `"MODFX MOD TYPE": "01PHASER"`) || !strings.Contains(out, `"DELAY TIME R": "40"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if m.Effects["DELAY FEEDBACK"] != 0xA0 || m.Effects["MODFX MOD TYPE"] != 1 || m.Effects["DELAY TIME L"] != 0x20 {
			t.Errorf("effects %v", m.Effects)
		}
	})
	// A name close to one setting only is taken for it; the receipt names the cell.
	if out := call(t, cs, "m8_effects", map[string]any{"params": map[string]any{"REVERB SIZE": "C0"}, "force": true}); !strings.Contains(out,
		`"cell":"effects REVERB ROOM SIZE","before":"FF","after":"C0"`) {
		t.Fatalf("REVERB SIZE: %s", out)
	}
	if out := call(t, cs, "m8_screen", nil); !strings.Contains(out, " 3  SONG") {
		t.Fatalf("not put back:\n%s", out)
	}
	for params, want := range map[string]string{
		"DELAY SIZE":     "FAILED: no 'DELAY SIZE' in the effect settings",
		"DELAY FEEDBACK": "FAILED: DELAY FEEDBACK is hex 00-FF",
		"DELAY TIME L:R": "FAILED: DELAY TIME L:R is two values",
	} {
		if out := call(t, cs, "m8_effects", map[string]any{"params": map[string]any{params: "LOUD"}, "force": true}); !strings.HasPrefix(out, want) {
			t.Errorf("%s: %s", params, out)
		}
	}
	// A name MOD TYPE doesn't take is refused before any press, not stepped
	// through every type (dev-write-14).
	presses := m8.Presses()
	if out := call(t, cs, "m8_effects", map[string]any{"params": map[string]any{"MODFX MOD TYPE": "WAH"}, "force": true}); !strings.HasPrefix(out, "FAILED: MODFX MOD TYPE is one of CHORUS, PHASER, FLANGER, COMB") {
		t.Errorf("WAH: %s", out)
	}
	if n := m8.Presses() - presses; n != 0 {
		t.Errorf("%d presses for WAH", n)
	}
	if out := call(t, cs, "m8_effects", map[string]any{"params": map[string]any{"MODFX MOD TYPE": "03comb"}, "force": true}); !strings.Contains(out, `"MODFX MOD TYPE": "03COMB"`) {
		t.Errorf("COMB: %s", out)
	}
}

func TestScaleTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	out := call(t, cs, "m8_scale", map[string]any{"number": "02"})
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"NAME": "MINOR-----------"`) || !strings.Contains(out, `"C# EN": "--"`) {
		t.Fatalf("read: %s", out)
	}
	out = call(t, cs, "m8_scale", map[string]any{"number": "03", "params": map[string]any{"key": "F#", "C# EN": "off", "D EN": "OFF"}, "force": true})
	// KEY is the project's, which every scale shows: so says its receipt
	// (dev-write-1).
	if !strings.Contains(out, `"KEY": "F#"`) || !strings.Contains(out, `"cell":"scale 03 D EN","before":"ON","after":"--"`) ||
		!strings.Contains(out, `"cell":"project KEY","before":"C","after":"F#"`) || strings.Contains(out, `"scale 03 KEY"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if s := m.Scales[3]; s.Key != 6 || s.On[1] || s.On[2] || !s.On[3] {
			t.Errorf("scale 03 %+v", s)
		}
		if m.Scales[2].Key != 6 {
			t.Errorf("scale 02 KEY %d: the key is the project's", m.Scales[2].Key)
		}
	})
	for label, want := range map[string]string{
		"KEY":      "FAILED: KEY is one of",
		"C OFFSET": "FAILED: omm8 can't set a scale's C OFFSET",
		"H EN":     "FAILED: no 'H EN' in a scale",
	} {
		if out := call(t, cs, "m8_scale", map[string]any{"number": "03", "params": map[string]any{label: "H"}, "force": true}); !strings.HasPrefix(out, want) {
			t.Errorf("%s: %s", label, out)
		}
	}
	if out := call(t, cs, "m8_scale", map[string]any{"number": "10"}); !strings.HasPrefix(out, "FAILED: number must be 00-0F") {
		t.Errorf("number: %s", out)
	}
}
