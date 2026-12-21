// Package recipe expands named table patterns into table rows. A recipe is
// JSON: a description, settings with a type and a default, and rows whose
// cells name settings in braces:
//
//	{"description": "a gentle vibrato that changes half the time",
//	 "settings": {"depth": {"type": "digit", "default": "5", "help": "0-F"}},
//	 "rows": [{"row": "0", "fx1": "PVB00", "fx2": "RNL2{depth}"}]}
//
// omm8 has a few (builtin.json); the settings files add more, or replace
// them by name.
package recipe

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Setting is one setting of a recipe.
type Setting struct {
	// Type is how its value is given: see Types.
	Type string `json:"type"`
	// Default is its value when not given; none makes it required.
	Default string `json:"default,omitempty"`
	Help    string `json:"help,omitempty"`
}

// Row is one table row, as m8_set_table takes it; cells may name settings
// in braces.
type Row struct {
	Row       string  `json:"row"`
	Transpose *string `json:"transpose,omitempty"`
	Volume    *string `json:"volume,omitempty"`
	FX1       *string `json:"fx1,omitempty"`
	FX2       *string `json:"fx2,omitempty"`
	FX3       *string `json:"fx3,omitempty"`
}

// cells are a row's cells that take text, by name.
func (r *Row) cells() map[string]**string {
	return map[string]**string{"transpose": &r.Transpose, "volume": &r.Volume, "fx1": &r.FX1, "fx2": &r.FX2, "fx3": &r.FX3}
}

// Recipe is a named table pattern.
type Recipe struct {
	Description string             `json:"description"`
	Settings    map[string]Setting `json:"settings,omitempty"`
	Rows        []Row              `json:"rows"`
	// Source is where it comes from: "built-in", "user" or "project".
	Source string `json:"source,omitempty"`
}

// Types are the types of settings, and what each takes.
var Types = map[string]string{
	"digit":     "one hex digit, 0-F",
	"hex":       "two hex digits, 00-FF",
	"volume":    "a hex volume, 00-7F",
	"percent":   "a chance in percent, 0-100, as a CHA value (100 is FF)",
	"semitones": "semitones, -128 to 127, as a hex transpose (-12 is F4)",
	"ticks":     "ticks, 0-255, in decimal, as a hex TIC value (96 is a bar at the default groove)",
	"fx":        "an effect command and its value, such as LF302",
}

var (
	placeholder = regexp.MustCompile(`\{([a-z_][a-z0-9_]*)\}`)
	fxText      = regexp.MustCompile(`^[A-Z0-9]{3}[0-9A-F]{2}$`)
	hexText     = regexp.MustCompile(`^[0-9A-F]{2}$`)
	rowText     = regexp.MustCompile(`^[0-9A-F]$`)
)

// convert is value, of type typ, as the text it puts in a cell.
func convert(typ, value string) (string, error) {
	v := strings.ToUpper(strings.TrimSpace(value))
	decimal := func(lo, hi int) (int, error) {
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%q is not %s", value, Types[typ])
		}
		return n, nil
	}
	switch typ {
	case "digit":
		if len(v) == 1 && strings.Contains("0123456789ABCDEF", v) {
			return v, nil
		}
	case "hex", "volume":
		if hexText.MatchString(v) {
			if n, _ := strconv.ParseUint(v, 16, 8); typ == "hex" || n <= 0x7F {
				return v, nil
			}
		}
	case "percent":
		n, err := decimal(0, 100)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%02X", (n*255+50)/100), nil
	case "semitones":
		n, err := decimal(-128, 127)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%02X", uint8(int8(n))), nil
	case "ticks":
		n, err := decimal(0, 255)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%02X", n), nil
	case "fx":
		if fxText.MatchString(v) {
			return v, nil
		}
	default:
		return "", fmt.Errorf("no setting type %q (types: %s)", typ, strings.Join(slices.Sorted(maps.Keys(Types)), ", "))
	}
	return "", fmt.Errorf("%q is not %s", value, Types[typ])
}

// Parse reads a recipe's JSON and checks it: every setting has a known
// type and a valid default, every name in braces is a setting, and the rows
// come out as table rows with the defaults.
func Parse(b []byte) (Recipe, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	var r Recipe
	if err := d.Decode(&r); err != nil {
		return r, err
	}
	if strings.TrimSpace(r.Description) == "" {
		return r, errors.New("a recipe needs a description")
	}
	if len(r.Rows) == 0 {
		return r, errors.New("a recipe needs rows")
	}
	for name, s := range r.Settings {
		if _, ok := Types[s.Type]; !ok {
			_, err := convert(s.Type, "")
			return r, fmt.Errorf("setting %s: %w", name, err)
		}
		if s.Default != "" {
			if _, err := convert(s.Type, s.Default); err != nil {
				return r, fmt.Errorf("setting %s: default: %w", name, err)
			}
		}
	}
	for _, row := range r.Rows {
		for _, cell := range row.cells() {
			if *cell == nil {
				continue
			}
			for _, m := range placeholder.FindAllStringSubmatch(**cell, -1) {
				if _, ok := r.Settings[m[1]]; !ok {
					return r, fmt.Errorf("row %s: {%s} is not a setting", row.Row, m[1])
				}
			}
		}
	}
	// The rows must come out right with any valid values: check them with
	// the defaults, and a stand-in for the required settings.
	stand := map[string]string{}
	for name, s := range r.Settings {
		if s.Default == "" {
			stand[name] = map[string]string{"digit": "0", "hex": "00", "volume": "00", "percent": "0",
				"semitones": "0", "ticks": "0", "fx": "PVB00"}[s.Type]
		}
	}
	if _, err := r.Expand(stand); err != nil {
		return r, err
	}
	return r, nil
}

// Expand is the recipe's rows with the settings given, and the defaults
// for the others.
func (r Recipe) Expand(given map[string]string) ([]Row, error) {
	values := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		s, ok := r.Settings[name]
		if !ok {
			return nil, fmt.Errorf("no setting %q (settings: %s)", name, strings.Join(slices.Sorted(maps.Keys(r.Settings)), ", "))
		}
		v, err := convert(s.Type, given[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		values[name] = v
	}
	for _, name := range slices.Sorted(maps.Keys(r.Settings)) {
		if _, ok := values[name]; ok {
			continue
		}
		s := r.Settings[name]
		if s.Default == "" {
			return nil, fmt.Errorf("%s is required: %s", name, Types[s.Type])
		}
		values[name], _ = convert(s.Type, s.Default)
	}
	out := make([]Row, len(r.Rows))
	seen := map[string]bool{}
	for i, row := range r.Rows {
		out[i] = Row{Row: strings.ToUpper(row.Row)}
		if !rowText.MatchString(out[i].Row) {
			return nil, fmt.Errorf("row %q is not 0-F", row.Row)
		}
		if seen[out[i].Row] {
			return nil, fmt.Errorf("row %s is given twice", out[i].Row)
		}
		seen[out[i].Row] = true
		cells := out[i].cells()
		for name, cell := range row.cells() {
			if *cell == nil {
				continue
			}
			text := placeholder.ReplaceAllStringFunc(**cell, func(p string) string {
				return values[p[1:len(p)-1]]
			})
			ok := text == "" || hexText.MatchString(text)
			if strings.HasPrefix(name, "fx") {
				ok = text == "" || fxText.MatchString(text)
			}
			if !ok {
				return nil, fmt.Errorf("row %s %s: %q is not %s", row.Row, name, text, map[bool]string{true: "an effect", false: "a hex value"}[strings.HasPrefix(name, "fx")])
			}
			*cells[name] = &text
		}
	}
	return out, nil
}

//go:embed builtin.json
var builtinJSON []byte

// BuiltIn is omm8's own recipes.
func BuiltIn() map[string]Recipe {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(builtinJSON, &raw); err != nil {
		panic(err)
	}
	out := map[string]Recipe{}
	for name, b := range raw {
		r, err := Parse(b)
		if err != nil {
			panic(fmt.Sprintf("built-in recipe %s: %v", name, err))
		}
		r.Source = "built-in"
		out[name] = r
	}
	return out
}
