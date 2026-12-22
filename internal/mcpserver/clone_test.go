package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"omm8/internal/vm8"
)

// A deep clone answers its new phrases, by the original's, so a follow-up
// edit needs no read first.
func TestDeepCloneListsPhrases(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Chains[0][1].Phrase, m.Chains[0][2].Phrase = 0, 0, 0, 3
		m.Phrases[0][0].Note, m.Phrases[3][0].Note = 48, 50
	})
	out := call(t, cs, "m8_clone", map[string]any{"song_row": "00", "track": 1, "deep": true})
	c := m8.Song[0][0]
	p0, p3 := m8.Chains[c][0].Phrase, m8.Chains[c][2].Phrase
	if p0 <= 0 || p0 == 3 || p3 <= 0 || p3 == 3 || p3 == p0 {
		t.Fatalf("deep clone: %s\nchain %X %+v", out, c, m8.Chains[c][:3])
	}
	for _, want := range []string{`"phrases": {`, fmt.Sprintf(`"00": "%02X"`, p0), fmt.Sprintf(`"03": "%02X"`, p3)} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	} // A background batch that ends well keeps what its clones and writes
	// made: the M8 chose the numbers.
	call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_clone", "args": map[string]any{"song_row": "00", "track": 1, "deep": true}},
		{"tool": "m8_write_chain", "args": map[string]any{"track": 2, "song_row": "01", "phrases": []map[string]any{
			{"chain_row": "0", "steps": []map[string]any{{"row": "0", "note": "C-4"}}}}}},
	}})
	out = call(t, cs, "m8_batch", map[string]any{"wait_s": 60})
	c = m8.Song[0][0]
	for _, want := range []string{"batch 1 ended: ok: 2 steps", fmt.Sprintf(`-- step 1: m8_clone made {"chain":"%02X","phrases":{`, c),
		"-- step 2: m8_write_chain made chain "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in %s", want, out)
		}
	}
}
