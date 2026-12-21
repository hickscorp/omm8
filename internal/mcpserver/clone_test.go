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
	}
}
