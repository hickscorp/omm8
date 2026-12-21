package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

func TestTableRecipe(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 50
	})
	out := call(t, cs, "m8_table_recipe", map[string]any{})
	for _, want := range []string{`"vibrato"`, `"transpose"`, `"drift"`, `"gate"`, `"octave"`, `"source": "built-in"`, `"percent"`} {
		if !strings.Contains(out, want) {
			t.Errorf("list: no %s", want)
		}
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"recipe": "flutter", "table": "auto"}, `FAILED: no recipe "flutter" (recipes: drift, gate, octave, transpose, vibrato)`},
		{map[string]any{"recipe": "vibrato", "table": "auto", "settings": map[string]any{"chance": "150"}}, `FAILED: vibrato: chance: "150" is not a chance in percent`},
		{map[string]any{"recipe": "drift", "table": "auto"}, "FAILED: drift: fx is required"},
		{map[string]any{"recipe": "vibrato"}, "FAILED: give either instrument or table"},
	} {
		if out := call(t, cs, "m8_table_recipe", c.args); !strings.HasPrefix(out, c.want) {
			t.Errorf("%v: %s, want %s", c.args, out, c.want)
		}
	}
	out = call(t, cs, "m8_table_recipe", map[string]any{"recipe": "vibrato", "table": "auto", "settings": map[string]any{"chance": "75", "ticks": "48"}})
	for _, want := range []string{`"recipe": "vibrato"`, `"table": "80"`, `"fx3": "CHABF"`, `"picked"`, "TIC30 on row F", "about 75% of the time"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	var cha, tic int
	m8.Do(func(m *vm8.M8) { cha, tic = m.Tables[0x80][0].FX[2].Value, m.Tables[0x80][0xF].FX[0].Value })
	if cha != 0xBF || tic != 0x30 {
		t.Errorf("table 80: CHA%02X, TIC%02X", cha, tic)
	}
}
