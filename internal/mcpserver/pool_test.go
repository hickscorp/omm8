package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

// m8_instrument_pool reads every instrument from the pool, paging past
// the first screen, and sets levels with receipts.
func TestPoolTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note, m.Phrases[0][0].Instrument = 0, 0, 48, 0
		m.Pool[0] = vm8.PoolSlot{Name: "MACROSYN", Dry: 0x90, RV: 0x70, EQ: -1}
		m.Pool[0x13] = vm8.PoolSlot{Name: "KICK", Dry: 0xC0, EQ: 2}
	})
	out := call(t, cs, "m8_instrument_pool", nil)
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"NAME": "MACROSYN----"`) || !strings.Contains(out, `"13": {`) ||
		!strings.Contains(out, `"EQ": "02"`) || strings.Contains(out, `"01": {`) {
		t.Fatalf("read: %s", out)
	}
	out = call(t, cs, "m8_instrument_pool", map[string]any{"levels": map[string]any{"13": map[string]any{"dry": "a0", "RV": "40"}}, "force": true})
	if !strings.Contains(out, `"cell":"pool 13 DRY","before":"C0","after":"A0"`) || !strings.Contains(out, `"cell":"pool 13 RV","before":"00","after":"40"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if s := m.Pool[0x13]; s.Dry != 0xA0 || s.RV != 0x40 {
			t.Errorf("pool 13 %+v", s)
		}
	})
	for levels, want := range map[string]map[string]any{
		"FAILED: the pool sets DRY, MX, DE, RV, not 'NAME'": {"00": map[string]any{"NAME": "X"}},
		"FAILED: instrument 00 DRY must be hex 00-FF":       {"00": map[string]any{"DRY": "loud"}},
		"FAILED: instrument 05 is an empty slot":            {"05": map[string]any{"DRY": "10"}},
		"FAILED: instruments are 00-7F, not 80":             {"80": map[string]any{"DRY": "10"}},
	} {
		if out := call(t, cs, "m8_instrument_pool", map[string]any{"levels": want, "force": true}); !strings.HasPrefix(out, levels) {
			t.Errorf("%v: %s", want, out)
		}
	}
}
