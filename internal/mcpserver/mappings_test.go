package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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
	if l := s.midiMaps[ccOn{1, 7}]; len(l) != 1 || l[0].key != model.InstrumentKey(3, "VOLUME") {
		t.Errorf("CC 7 on channel 1 moves %+v", l)
	}
	if _, ok := s.midiMaps[ccOn{2, 1}]; ok {
		t.Error("a mixer mapping was taken for an instrument's")
	}
}

// omm8 knows each mapping by its channel and CC: one CC on two channels
// moves two parameters, m8_midi_cc sends on the channel a CC is mapped
// on, a sweep on one channel leaves the other's, and what omm8 learned is
// replaced by the next reading, and forgotten once the model goes stale.
func TestMappingsByChannel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	t.Cleanup(s.Close)
	out := &logMIDI{}
	s.midi = out
	one, two := 1, 2
	cc := func(channel *int) string {
		t.Helper()
		res, err := s.midiCC(20, 64, nil, 0, channel)
		if err != nil {
			t.Fatal(err)
		}
		return contentText(res)
	}
	s.mappings(map[string]map[string]string{
		"00": {"CH": "01", "CTL": "20", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "I00:CUTOFF"},
		"01": {"CH": "02", "CTL": "20", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "I05:RES"},
		"02": {"CH": "16", "CTL": "21", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "I01:VOLUME"},
	})
	if got := cc(&one); got != "ok: CC 20 = 64 on channel 1 (instrument 00 CUTOFF)" {
		t.Errorf("channel 1: %s", got)
	}
	if got := cc(&two); got != "ok: CC 20 = 64 on channel 2 (instrument 05 RES)" {
		t.Errorf("channel 2: %s", got)
	}
	if got := cc(nil); !strings.HasPrefix(got, "FAILED: CC 20 is mapped on channels 1 and 2") {
		t.Errorf("no channel: %s", got)
	}
	res, _ := s.midiCC(21, 10, nil, 0, nil)
	if got := contentText(res); got != "ok: CC 21 = 10 on channel 16 (instrument 01 VOLUME)" {
		t.Errorf("mapped on 16: %s", got)
	}
	three := 3
	res, _ = s.midiCC(21, 10, nil, 0, &three)
	if got := contentText(res); !strings.Contains(got, "mapped on channel 16, not 3") {
		t.Errorf("another channel: %s", got)
	}
	if got := out.sent(); !slices.Equal(got, []string{"cc 1 20 64", "cc 2 20 64", "cc 16 21 10", "cc 3 21 10"}) {
		t.Errorf("sent %q", got)
	}

	from := 0
	s.midiCC(20, 127, &from, 5000, &one)
	s.midiCC(20, 127, &from, 5000, &two)
	s.mu.Lock()
	sweeps := len(s.ramps)
	s.mu.Unlock()
	if sweeps != 2 {
		t.Errorf("%d sweeps running, want one on each channel", sweeps)
	}

	s.mappings(map[string]map[string]string{
		"00": {"CH": "01", "CTL": "20", "V": "--", "MIN": "00", "MAX": "FF", "DEST": "I00:CUTOFF"},
	})
	if got := s.midiMapsReport(); !reflect.DeepEqual(got, map[string]string{"20": "instrument 00 CUTOFF (channel 1)"}) {
		t.Errorf("after reading again: %v", got)
	}
	time.Sleep(time.Millisecond)
	s.model.MarkStale() // a load, a reconnect
	if got := s.midiMapsReport(); got != nil {
		t.Errorf("after the model went stale: %v", got)
	}
}

// A CC m8_midi_map mapped on a channel is sent there by default; mapping
// the parameter to another CC moves it (the M8 keeps one per parameter).
func TestMapLearnsTheChannel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	t.Cleanup(s.Close)
	out := &logMIDI{}
	s.midi = out
	cutoff := model.InstrumentKey(0, "CUTOFF")
	s.learnMap(ccOn{16, 20}, cutoff)
	res, _ := s.midiCC(20, 64, nil, 0, nil)
	if got := contentText(res); got != "ok: CC 20 = 64 on channel 16 (instrument 00 CUTOFF)" {
		t.Errorf("%s", got)
	}
	s.learnMap(ccOn{1, 30}, cutoff)
	if got := s.midiMapsReport(); !reflect.DeepEqual(got, map[string]string{"30": "instrument 00 CUTOFF (channel 1)"}) {
		t.Errorf("after mapping CUTOFF again: %v", got)
	}
	if got := out.sent(); !slices.Equal(got, []string{"cc 16 20 64"}) {
		t.Errorf("sent %q", got)
	}
}
