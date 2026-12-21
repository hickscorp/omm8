package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

func TestConductor(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 50
	})
	call(t, cs, "m8_project", map[string]any{})
	if out := call(t, cs, "m8_conductor", map[string]any{"track": 1, "song_row": "00", "groove": "1F",
		"events": []any{map[string]any{"bar": 2, "tbx": "81"}}}); !strings.Contains(out, "song row 00 track 1 holds chain 00") {
		t.Errorf("a cell in use: %s", out)
	}
	out := call(t, cs, "m8_conductor", map[string]any{"track": 8, "song_row": "00", "groove": "1F", "bars": 20, "events": []any{
		map[string]any{"time": "0:08", "tbx": "81"},
		map[string]any{"bar": 17, "fade": map[string]any{"from": "E0", "to": "00", "bars": 3}},
	}})
	for _, want := range []string{
		`"bar 1 (0:00): GRV1F"`, `"bar 5 (0:08): TBX81"`, `"bar 17 (0:32): VMVE0"`, `"bar 20 (0:38): VMV00 HOP00"`,
		`"phrases": 2`, "VMV and TSP change the whole song", "no stop: after bar 20",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	var chain int
	var groove [16]int
	var hop vm8.FX
	m8.Do(func(m *vm8.M8) {
		chain = m.Song[0][7]
		p := m.Chains[chain][1].Phrase
		hop = m.Phrases[p][3].FX[1]
		copy(groove[:], m.Grooves[0x1F][:])
	})
	if chain < 0 || hop.Command < 0 || hop.Value != 0 || groove[0] != 96 || groove[1] != -1 && groove[1] != 0 {
		t.Errorf("chain %d, second phrase step 3 fx2 %+v, groove 1F %v", chain, hop, groove)
	}
}

// replace rewrites only the conductor omm8 last wrote.
func TestConductorReplace(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 50
	})
	first := map[string]any{"track": 8, "song_row": "00", "groove": "1F", "events": []any{map[string]any{"bar": 3, "tbx": "81"}}}
	call(t, cs, "m8_conductor", first)
	c := s.Conductor()
	if c == nil || c.Track != 8 || !strings.Contains(string(c.Request), `"tbx":"81"`) {
		t.Fatalf("conductor kept: %+v", c)
	}
	if out := call(t, cs, "m8_conductor", first); !strings.Contains(out, "replace=true rewrites") {
		t.Errorf("without replace: %s", out)
	}
	out := call(t, cs, "m8_conductor", map[string]any{"track": 8, "song_row": "00", "groove": "1F", "replace": true,
		"events": []any{map[string]any{"bar": 5, "volume": "80"}}})
	if !strings.Contains(out, `"bar 5: VMV80"`) || strings.Contains(out, "TBX81") {
		t.Errorf("replaced: %s", out)
	}
	var tbx int
	m8.Do(func(m *vm8.M8) { tbx = m.Phrases[m.Chains[m.Song[0][7]][0].Phrase][2].FX[0].Command })
	if tbx >= 0 {
		t.Errorf("the old TBX81 is still on bar 3")
	}
	if out := call(t, cs, "m8_conductor", map[string]any{"track": 1, "song_row": "00", "groove": "1F", "replace": true,
		"events": []any{map[string]any{"bar": 5, "volume": "80"}}}); !strings.Contains(out, "not the conductor omm8 last wrote") {
		t.Errorf("replacing the player's chain: %s", out)
	}
}
