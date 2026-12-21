package editor

import (
	"strings"
	"testing"

	"omm8/internal/model"
	"omm8/internal/vm8"
)

func TestSetMixer(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	// OTT is reached only through DJF, the input sends only from INPUT, and
	// the first move after the mixer opens goes nowhere.
	want := map[string]string{"TRACK 3": "A0", "OTT": "40", "INPUT RE": "21", "MIX": "C0", "OUTPUT VOL": "E8"}
	if _, err := ed.SetMixer(want); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		for name, v := range map[string]int{"TRACK 3": 0xA0, "OTT": 0x40, "INPUT RE": 0x21, "MIX": 0xC0, "SPEAKER VOL": 0xE8, "TRACK 1": 0xE0} {
			if m.Mixer[name] != v {
				t.Errorf("%s = %02X, want %02X", name, m.Mixer[name], v)
			}
		}
	})
	got := map[string]string{}
	for _, rc := range ed.Receipts() {
		got[rc.Cell] = rc.Before + ">" + rc.After
	}
	if got["mixer OTT"] != "00>40" || got["mixer TRACK 3"] != "E0>A0" || len(got) != len(want) {
		t.Fatalf("receipts %v", got)
	}
	// Setting TRACK 3 moved the song view's track column: it is put back.
	if v := ed.View(); v.Kind != "song" || v.CursorColumn == nil || *v.CursorColumn != "track1" {
		t.Fatalf("song cursor after the mixer: %s", v.Summary())
	}
	// The model knows the mixer now, as omm8's.
	if e, ok := r.model.Get(model.MixerKey("MIX")); !ok || e.Value != "C0" {
		t.Fatalf("model MIX %+v", e)
	}
	params, err := ed.ReadMixer()
	if err != nil || params["DJF"] != "80" || params["TRACK 3"] != "A0" || len(params) != 24 {
		t.Fatalf("read %v %v", params, err)
	}
	// The output level is answered as the screen labels it (SPEAKER VOL
	// without a headset, on 6.6.5), and set by either name.
	if _, ok := params["OUTPUT VOL"]; ok || params["SPEAKER VOL"] != "E8" || got["mixer SPEAKER VOL"] != "F0>E8" {
		t.Fatalf("output level: read %v, receipts %v", params, got)
	}
	ed = r.editor()
	if _, err := ed.SetMixer(map[string]string{"SPEAKER VOL": "E0"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Mixer["SPEAKER VOL"] != 0xE0 {
			t.Errorf("SPEAKER VOL = %02X, want E0", m.Mixer["SPEAKER VOL"])
		}
	})
	if e, ok := r.model.Get(model.MixerKey("SPEAKER VOL")); !ok || e.Value != "E0" {
		t.Fatalf("model SPEAKER VOL %+v", e)
	}

	// A label the mixer doesn't have changes nothing.
	presses := r.m8.Presses()
	if _, err := ed.SetMixer(map[string]string{"MIX": "10", "VOLUME": "10"}); err == nil ||
		!strings.Contains(err.Error(), `the mixer has no 'VOLUME'; it has DE, DJF, INPUT`) {
		t.Fatalf("bad label: %v", err)
	}
	if _, err := ed.SetMixer(map[string]string{"MIX": "loud"}); err == nil || !strings.Contains(err.Error(), "MIX must be hex 00-FF, got 'loud'") {
		t.Fatalf("bad value: %v", err)
	}
	if r.m8.Presses() != presses {
		t.Fatalf("%d presses for a bad label or value", r.m8.Presses()-presses)
	}
}

func TestSetMixerDroppedPresses(t *testing.T) {
	r := newRig(t)
	r.m8.DropEvery = 4
	ed := r.editor()
	if _, err := ed.SetMixer(map[string]string{"OTT": "30", "TRACK 6": "B0", "USB DE": "10"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Mixer["OTT"] != 0x30 || m.Mixer["TRACK 6"] != 0xB0 || m.Mixer["USB DE"] != 0x10 {
			t.Errorf("OTT %02X, TRACK 6 %02X, USB DE %02X", m.Mixer["OTT"], m.Mixer["TRACK 6"], m.Mixer["USB DE"])
		}
	})
}

// With a headset in the jack, the output row shows OUTPUT VOL, the
// headphones' level, apart from the speaker's (6.6.5): either name sets
// the level shown, and the speaker's is left alone.
func TestSetMixerHeadset(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Headset, m.Mixer["SPEAKER VOL"] = true, 0xE0 })
	ed := r.editor()
	if _, err := ed.SetMixer(map[string]string{"SPEAKER VOL": "D0"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Mixer["OUTPUT VOL"] != 0xD0 || m.Mixer["SPEAKER VOL"] != 0xE0 {
			t.Errorf("OUTPUT VOL %02X, want D0; SPEAKER VOL %02X, want E0", m.Mixer["OUTPUT VOL"], m.Mixer["SPEAKER VOL"])
		}
	})
	if rs := ed.Receipts(); len(rs) != 1 || rs[0].Cell != "mixer OUTPUT VOL" || rs[0].Before != "F0" || rs[0].After != "D0" {
		t.Fatalf("receipts %+v", rs)
	}
	params, err := ed.ReadMixer()
	if _, ok := params["SPEAKER VOL"]; err != nil || ok || params["OUTPUT VOL"] != "D0" {
		t.Fatalf("read %v %v", params, err)
	}
}
