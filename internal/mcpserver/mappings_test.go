package mcpserver

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"omm8/internal/model"
	"omm8/internal/vm8"
)

// m8_midi_mappings reads the song's mappings from PROJECT > MIDI >
// MAPPINGS, all pages, learns which parameter each CC moves, and goes
// back.
func TestMIDIMappings(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	read := func() (got struct {
		Count    int       `json:"count"`
		Mappings []mapping `json:"mappings"`
	}) {
		t.Helper()
		out := call(t, cs, "m8_midi_mappings", nil)
		body, ok := strings.CutPrefix(out, "ok\n")
		if !ok {
			t.Fatal(out)
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return got
	}
	if got := read(); got.Count != 0 || len(got.Mappings) != 0 {
		t.Fatalf("none: %+v", got)
	}
	m8.Do(func(m *vm8.M8) {
		m.Mappings[0x00] = vm8.Mapping{Channel: 16, CC: 119, Value: -1, Min: 0, Max: 0xFF, Dest: "I00:CUTOFF"}
		m.Mappings[0x25] = vm8.Mapping{Channel: 1, CC: 7, Value: 0x40, Min: 0x10, Max: 0xF0, Dest: "I03:VOLUME"}
		m.Mappings[0x7F] = vm8.Mapping{Channel: 2, CC: 1, Value: -1, Max: 0x80, Dest: "MIX:VOL"}
	})
	v64 := 64
	want := []mapping{
		{Row: "00", Channel: "16", CC: 119, Min: "00", Max: "FF", Destination: "I00:CUTOFF"},
		{Row: "25", Channel: "01", CC: 7, Value: &v64, Min: "10", Max: "F0", Destination: "I03:VOLUME"},
		{Row: "7F", Channel: "02", CC: 1, Min: "00", Max: "80", Destination: "MIX:VOL"},
	}
	if got := read(); got.Count != 3 || !reflect.DeepEqual(got.Mappings, want) {
		t.Fatalf("got %+v", got)
	}
	if screen := call(t, cs, "m8_screen", nil); !strings.Contains(screen, " 3  SONG") {
		t.Errorf("not put back on the song view: %s", screen)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if k := s.midiMaps[7]; k != model.InstrumentKey(3, "VOLUME") {
		t.Errorf("CC 7 moves %+v", k)
	}
	if _, ok := s.midiMaps[1]; ok {
		t.Error("a mixer mapping was taken for an instrument's")
	}
}
