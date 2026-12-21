package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"omm8/internal/profile"
	"omm8/internal/vm8"
)

func TestGenerativeMap(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	fx := func(name string, v int) vm8.FX {
		i := slices.IndexFunc(profile.Fallback().Firmware.FX, func(c profile.FXCommand) bool { return c.Name == name })
		return vm8.FX{Command: i, Value: v}
	}
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[0][7] = 0x00, 0x01
		m.Chains[0][0].Phrase, m.Chains[1][0].Phrase = 0x00, 0x01
		m.Phrases[0][0].Note = 50
		m.Phrases[0][0].FX = [3]vm8.FX{fx("PVB", 0), fx("RNL", 0xFF), fx("TBX", 0x80)}
		m.Phrases[1][0].FX[0] = fx("GRV", 0x1F)
		m.Phrases[1][0].FX[1] = fx("VMV", 0xE0)
		m.Phrases[1][0xF].FX[0] = fx("HOP", 0xFF)
		m.Tables[0x80][0].FX = [3]vm8.FX{fx("PVB", 0), fx("RNL", 0x25), fx("CHA", 0x80)}
		m.Tables[0x80][1].FX = [3]vm8.FX{fx("HOP", 0), fx("HOP", 0), fx("HOP", 0)}
		m.Grooves[0x1F][0], m.Grooves[0x1F][1] = 0x60, -1
	})
	out := call(t, cs, "m8_read", map[string]any{"what": "song", "rows": 2, "generative": true})
	for _, want := range []string{
		`"started_by": [`, `phrase 00 step 0 (row 00 track 1) TBX80`,
		`RNLFF randomizes PVB00`,
		`row 0: PVB00 RNL25 plays CHA80 = about 50% of the time`,
		`track 8 plays no note: phrases 01, with GRV, HOP, VMV`,
		`groove 1F, set by GRV at phrase 01 step 0 (row 00 track 8): 60 ticks a step (4 beats a step)`,
		`phrase 01 step 0 (row 00 track 8): VMVE0 (MIX VOLUME)`,
		`phrase 01 step F (row 00 track 8): HOPFF stops the track`,
		`"read": {`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
}
