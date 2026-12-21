package profile

import (
	"image"
	"reflect"
	"strings"
	"testing"

	"omm8/internal/wire"
)

// info is a SystemInfo packet.
func info(hw uint8, major, minor, patch uint8, font uint8) wire.SystemInfo {
	return wire.SystemInfo{Hardware: hw, Firmware: wire.Version{Major: major, Minor: minor, Patch: patch}, Font: font}
}

// The measured Model:02 resolves verified, with its font and layout.
func TestModel02Verified(t *testing.T) {
	for _, v := range []wire.SystemInfo{info(3, 6, 2, 0, 1), info(3, 6, 6, 5, 1)} {
		p := Resolve(v)
		if !p.Verified() {
			t.Fatalf("%s: not verified: %v", v.Firmware, p.Notes)
		}
		if p.Font.Cell != image.Pt(12, 14) || p.Hardware.Screen != image.Pt(480, 320) {
			t.Fatalf("font %+v screen %v", p.Font, p.Hardware.Screen)
		}
		if p.Firmware.Layout.Phrase.Index("fx2_value") != 6 {
			t.Fatal("phrase column order")
		}
	}
}

// Whatever was not measured is listed in Notes, with a layout anyway.
func TestUnverified(t *testing.T) {
	cases := []struct {
		name string
		info wire.SystemInfo
		note string
	}{
		{"newer firmware", info(3, 6, 7, 0, 1), "firmware 6.7.0 is not described"},
		{"small font", info(3, 6, 6, 5, 0), "font 0"},
		{"Model:01", info(2, 6, 6, 5, 0), "M8 Model:01 was never measured"},
		{"headless", info(0, 6, 6, 5, 0), "M8 Headless was never measured"},
		{"unknown hardware", info(9, 6, 6, 5, 0), "hardware 9 is unknown"},
		{"older firmware", info(3, 5, 0, 0, 1), "firmware 5.0.0 is not described"},
	}
	for _, c := range cases {
		p := Resolve(c.info)
		if p.Verified() {
			t.Errorf("%s: verified", c.name)
			continue
		}
		if !strings.Contains(strings.Join(p.Notes, "; "), c.note) {
			t.Errorf("%s: notes %q lack %q", c.name, p.Notes, c.note)
		}
		// Whatever is unknown, there is a layout to read the screen with.
		if p.Firmware.Layout.GridRows != 16 {
			t.Errorf("%s: no layout", c.name)
		}
	}
}

// Capabilities come from the hardware.
func TestCapabilities(t *testing.T) {
	if Resolve(info(0, 6, 6, 5, 0)).Hardware.OwnButtons {
		t.Error("a headless M8 has no buttons of its own")
	}
	if !Resolve(info(3, 6, 6, 5, 1)).Hardware.OwnButtons {
		t.Error("a Model:02 has buttons")
	}
}

// A patch applies to its hardware only, on a copy.
func TestPatches(t *testing.T) {
	r := &Registry{
		Hardware: Default.Hardware,
		Firmware: Default.Firmware,
		Patches: []Patch{{
			Name:     "clone-wide-title",
			Why:      "a clone draws the title one row lower",
			Hardware: []HardwareID{Headless},
			Apply:    func(p *Profile) { p.Firmware.Layout.TitleRow = 4 },
		}},
	}
	if p := r.Resolve(info(0, 6, 6, 5, 0)); p.Firmware.Layout.TitleRow != 4 || p.Patches[0] != "clone-wide-title" {
		t.Fatalf("patch not applied: %+v", p.Patches)
	}
	if p := r.Resolve(info(3, 6, 6, 5, 1)); p.Firmware.Layout.TitleRow != 3 || len(p.Patches) != 0 {
		t.Fatal("patch applied to the wrong hardware")
	}
	// Patches work on copies: the shared description is untouched.
	if Default.Firmware[0].Layout.TitleRow != 3 {
		t.Fatal("a patch changed the shared description")
	}
}

// A patch changing a slice leaves the registry alone.
func TestPatchesDoNotLeak(t *testing.T) {
	r := &Registry{Hardware: Default.Hardware, Firmware: Default.Firmware, Patches: []Patch{{
		Name:  "drop-column",
		Apply: func(p *Profile) { p.Firmware.Layout.Phrase.Columns[0].Name = "changed" },
	}}}
	r.Resolve(info(3, 6, 6, 5, 1))
	if Default.Firmware[0].Layout.Phrase.Columns[0].Name != "note" {
		t.Fatal("a patch changed a shared slice")
	}
}

// Every map and slice of a resolved profile is its own copy, so a patch
// can change any of them without touching the registry. The Mixer and
// TextParams slices were once shared.
func TestCloneSharesNothing(t *testing.T) {
	p := Resolve(info(3, 6, 6, 5, 1))
	checkShared(t, "Firmware", reflect.ValueOf(p.Firmware), reflect.ValueOf(Default.Firmware[0]))
	checkShared(t, "Hardware", reflect.ValueOf(p.Hardware), reflect.ValueOf(Default.Hardware[0]))
}

// checkShared fails for each non-empty map or slice that a and b (values of
// the same type) share, walking through structs.
func checkShared(t *testing.T, path string, a, b reflect.Value) {
	t.Helper()
	switch a.Kind() {
	case reflect.Struct:
		for i := range a.NumField() {
			checkShared(t, path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i))
		}
	case reflect.Map, reflect.Slice:
		if a.Len() > 0 && a.UnsafePointer() == b.UnsafePointer() {
			t.Errorf("%s is shared with the registry", path)
		}
	}
}

// Discovery looks for each USB ID once.
func TestUSBIDs(t *testing.T) {
	ids := Default.USBIDs()
	if len(ids) != 1 || ids[0].String() != "16c0:048a" {
		t.Fatalf("%v", ids)
	}
}

// The effect commands of firmware 6 are all there, in order.
func TestFX(t *testing.T) {
	fx := Resolve(info(3, 6, 6, 5, 1)).Firmware.FX
	if len(fx) != 78 || fx[0].Name != "ARP" || fx[len(fx)-1].Name != "OTI" {
		t.Fatalf("%d commands", len(fx))
	}
}

// Placed values are drawn when not blank and in their format: the scale
// as seen on 6.6.5 is, the groove view under a new scale title is not.
func TestPlacedDrawn(t *testing.T) {
	lay := Fallback().Firmware.Layout
	for _, c := range []struct {
		kind, name, value string
		drawn             bool
	}{
		{"scale", "KEY", "C#", true}, {"scale", "KEY", "24", false},
		{"scale", "C# EN", "--", true}, {"scale", "C EN", "ON", true}, {"scale", "D EN", "6", false},
		{"scale", "C OFFSET", "00", true}, {"scale", "C OFFSET", "-01", true}, {"scale", "C# CENTS", "--", true}, {"scale", "TUNE", "440", true}, {"scale", "TUNE", "440.", false},
		{"scale", "TUNE CENTS", "00", true}, {"scale", "NAME", "MINOR-----------", true}, {"scale", "NAME", "", false},
		{"effect settings", "MODFX MOD TYPE", "00CHORUS", true}, {"effect settings", "DELAY FEEDBACK", "80", true},
		{"effect settings", "REVERB SHIMMER", "JF", false}, {"effect settings", "DELAY TIME R", "", false},
		{"mix eq", "LOW GAIN", "-03.00", true}, {"mixer", "MIX", "C0", true}, {"mixer", "MIX", "", false},
	} {
		if got := lay.PlacedDrawn(c.kind, c.name, c.value); got != c.drawn {
			t.Errorf("%s %s %q: drawn %v", c.kind, c.name, c.value, got)
		}
	}
}

// Every grid column has a format, so the model leaves out a row caught
// half drawn. The model takes a column without one as drawn (a new
// model's profile still records): this test is where a missing one shows.
func TestGridColumnsHaveFormats(t *testing.T) {
	lay := Fallback().Firmware.Layout
	if lay.CellFormats["song"] == "" {
		t.Error("no format for song cells")
	}
	for kind, g := range map[string]Grid{"chain": lay.Chain, "phrase": lay.Phrase, "table": lay.Table, "groove": lay.Groove} {
		for _, c := range g.Columns {
			family := c.Name
			switch {
			case strings.HasSuffix(family, "_value"):
				family = "fx_value"
			case strings.HasPrefix(family, "fx"):
				family = "fx"
			}
			if lay.CellFormats[family] == "" {
				t.Errorf("%s column %s has no format", kind, c.Name)
			}
		}
	}
	for kind := range lay.Placed {
		for _, c := range lay.Placed[kind] {
			w := strings.Fields(c.Name)
			if lay.CellFormats[kind] == "" && lay.CellFormats[kind+" "+w[len(w)-1]] == "" {
				t.Errorf("%s %s has no format", kind, c.Name)
			}
		}
	}
}
