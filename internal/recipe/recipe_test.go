package recipe

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"omm8/internal/explain"
)

// rows is rows as "0 fx1=PVB00 fx2=RNL25" lines, for comparing.
func rows(rs []Row) string {
	var out []string
	for _, r := range rs {
		line := r.Row
		for _, c := range []struct {
			name string
			v    *string
		}{{"transpose", r.Transpose}, {"volume", r.Volume}, {"fx1", r.FX1}, {"fx2", r.FX2}, {"fx3", r.FX3}} {
			if c.v != nil {
				line += " " + c.name + "=" + *c.v
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func TestBuiltIn(t *testing.T) {
	b := BuiltIn()
	for _, name := range []string{"vibrato", "transpose", "drift", "gate", "octave"} {
		if _, ok := b[name]; !ok {
			t.Errorf("no built-in %s", name)
		}
	}
	got, err := b["vibrato"].Expand(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "0 fx1=PVB00 fx2=RNL25 fx3=CHA80\n1 fx1=HOP00 fx2=HOP00 fx3=HOP00\nF fx1=TIC60 fx2=TIC60 fx3=TIC60"
	if rows(got) != want {
		t.Errorf("vibrato:\n%s\nwant\n%s", rows(got), want)
	}
	got, err = b["transpose"].Expand(map[string]string{"from": "-12", "range": "c", "chance": "100", "ticks": "48"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "0 fx1=TSPF4 fx2=RNL0C fx3=CHAFF"; !strings.HasPrefix(rows(got), want) || !strings.HasSuffix(rows(got), "TIC30") {
		t.Errorf("transpose:\n%s", rows(got))
	}
	if _, err := b["drift"].Expand(nil); err == nil || !strings.Contains(err.Error(), "fx is required") {
		t.Errorf("drift without fx: %v", err)
	}
	got, _ = b["octave"].Expand(map[string]string{"interval": "-12"})
	if !strings.Contains(rows(got), "1 transpose=F4 fx1=CHA80\n2 fx2=THO00\nF fx1=TIC00 fx2=TIC00 fx3=TIC00") {
		t.Errorf("octave down:\n%s", rows(got))
	}
}

func TestRefused(t *testing.T) {
	vibrato := BuiltIn()["vibrato"]
	for given, want := range map[string]string{
		`{"speed": "G"}`:     `speed: "G" is not one hex digit`,
		`{"chance": "101"}`:  `chance: "101" is not a chance in percent`,
		`{"ticks": "256"}`:   `ticks: "256" is not ticks`,
		`{"sped": "2"}`:      `no setting "sped" (settings: chance, depth, speed, ticks)`,
		`{"chance": "half"}`: `"half" is not a chance`,
	} {
		var m map[string]string
		json.Unmarshal([]byte(given), &m)
		if _, err := vibrato.Expand(m); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", given, err, want)
		}
	}
	for doc, want := range map[string]string{
		`{"rows": [{"row": "0"}]}`: "needs a description",
		`{"description": "x"}`:     "needs rows",
		`{"description": "x", "rows": [{"row": "0", "fx1": "PVB{d}"}]}`:                                                         "{d} is not a setting",
		`{"description": "x", "settings": {"d": {"type": "nibble"}}, "rows": [{"row": "0"}]}`:                                   `no setting type "nibble"`,
		`{"description": "x", "settings": {"d": {"type": "digit", "default": "10"}}, "rows": [{"row": "0"}]}`:                   "default",
		`{"description": "x", "settings": {"d": {"type": "hex", "default": "10"}}, "rows": [{"row": "0", "fx1": "PVB{d}{d}"}]}`: `"PVB1010" is not an effect`,
		`{"description": "x", "rows": [{"row": "G"}]}`:                                                                          `row "G" is not 0-F`,
		`{"description": "x", "rows": [{"row": "0"}, {"row": "0"}]}`:                                                            "row 0 is given twice",
		`{"description": "x", "rows": [{"row": "0", "fx4": "PVB00"}]}`:                                                          "unknown field",
		`{"description": "x", "rows": [{"row": "0", "volume": "PVB00"}]}`:                                                       "is not a hex value",
	} {
		if _, err := Parse([]byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", doc, err, want)
		}
	}
}

// Every built-in recipe does what it says on the M8: no row's volume,
// transpose or command is lost on a HOP or THO row, which takes no time,
// and every column runs at the recipe's ticks, as a column without a TIC
// doesn't follow another's (seen on the M8, 6.6.5: the gate and octave,
// with THO00 on their second row and TIC in FX1 only, did nothing).
func TestBuiltInsPlay(t *testing.T) {
	rules := explain.Rules{TicksPerBeat: 24}
	for name, r := range BuiltIn() {
		given := map[string]string{}
		if name == "drift" {
			given["fx"] = "LF302"
		}
		got, err := r.Expand(given)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		table := make([]map[string]string, 16)
		for i := range table {
			table[i] = map[string]string{}
		}
		for _, row := range got {
			n, _ := strconv.ParseUint(row.Row, 16, 8)
			cells := table[n]
			for k, v := range map[string]*string{"transpose": row.Transpose, "volume": row.Volume, "fx1": row.FX1, "fx2": row.FX2, "fx3": row.FX3} {
				switch {
				case v == nil:
				case strings.HasPrefix(k, "fx"):
					cells[k], cells[k+"_value"] = (*v)[:3], (*v)[3:]
				default:
					cells[k] = *v
				}
			}
		}
		does := explain.TableIn{Rows: table, Tempo: 120}.Explain(rules)
		b, _ := json.MarshalIndent(does, "", " ")
		if s := string(b); strings.Contains(s, "takes no time") || strings.Contains(does.Speed, "no TIC in the column") {
			t.Errorf("%s:\n%s\n%s", name, rows(got), s)
		}
	}
}
