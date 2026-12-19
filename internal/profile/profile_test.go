package profile

import (
	"image"
	"strings"
	"testing"

	"omm8/internal/wire"
)

func info(hw uint8, major, minor, patch uint8, font uint8) wire.SystemInfo {
	return wire.SystemInfo{Hardware: hw, Firmware: wire.Version{Major: major, Minor: minor, Patch: patch}, Font: font}
}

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

func TestCapabilities(t *testing.T) {
	if Resolve(info(0, 6, 6, 5, 0)).Hardware.OwnButtons {
		t.Error("a headless M8 has no buttons of its own")
	}
	if !Resolve(info(3, 6, 6, 5, 1)).Hardware.OwnButtons {
		t.Error("a Model:02 has buttons")
	}
}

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

func TestUSBIDs(t *testing.T) {
	ids := Default.USBIDs()
	if len(ids) != 1 || ids[0].String() != "16c0:048a" {
		t.Fatalf("%v", ids)
	}
}

func TestFX(t *testing.T) {
	fx := Resolve(info(3, 6, 6, 5, 1)).Firmware.FX
	if len(fx) != 78 || fx[0].Name != "ARP" || fx[len(fx)-1].Name != "OTI" {
		t.Fatalf("%d commands", len(fx))
	}
}
