package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"omm8/internal/midi"
)

// fakeMIDI counts the messages sent.
type fakeMIDI struct{ sent atomic.Int64 }

func (f *fakeMIDI) CC(channel, cc, value int) error          { f.sent.Add(1); return nil }
func (f *fakeMIDI) NoteOn(channel, note, velocity int) error { f.sent.Add(1); return nil }
func (f *fakeMIDI) NoteOff(channel, note int) error          { f.sent.Add(1); return nil }
func (f *fakeMIDI) Close() error                             { return nil }

// Sweeps started at once on one CC replace each other: a CC sent after
// them leaves none running, so nothing moves the parameter behind it.
func TestSweepsOnOneCCReplaceEachOther(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	t.Cleanup(s.Close)
	out := &fakeMIDI{}
	s.midi = out
	from := 0
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if got := contentText(s.midiCC(1, 127, &from, 5000, nil)); !strings.HasPrefix(got, "ok") {
				t.Error(got)
			}
		})
	}
	wg.Wait()
	if got := contentText(s.midiCC(1, 64, nil, 0, nil)); !strings.HasPrefix(got, "ok") {
		t.Fatal(got)
	}
	time.Sleep(50 * time.Millisecond) // a cancelled sweep stops at its next step
	before := out.sent.Load()
	time.Sleep(300 * time.Millisecond)
	if after := out.sent.Load(); after != before {
		t.Fatalf("%d CCs sent after the last one: a sweep was left running", after-before)
	}
}

// failingMIDI fails every send, like a port whose M8 was unplugged.
type failingMIDI struct{ closed atomic.Bool }

func (f *failingMIDI) CC(channel, cc, value int) error          { return errors.New("gone") }
func (f *failingMIDI) NoteOn(channel, note, velocity int) error { return errors.New("gone") }
func (f *failingMIDI) NoteOff(channel, note int) error          { return errors.New("gone") }
func (f *failingMIDI) Close() error                             { f.closed.Store(true); return nil }

// A send that fails closes the port and goes out on a reopened one: MIDI
// works again once the M8 is plugged back in.
func TestMIDIReopensAfterAFailedSend(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	t.Cleanup(s.Close)
	gone, fresh := &failingMIDI{}, &fakeMIDI{}
	s.midi = gone
	s.openMIDI = func(string) (midi.Out, error) { return fresh, nil }
	if got := contentText(s.midiCC(1, 64, nil, 0, nil)); !strings.HasPrefix(got, "ok") {
		t.Fatal(got)
	}
	if !gone.closed.Load() || fresh.sent.Load() != 1 {
		t.Fatalf("closed %v, sent on the new port %d", gone.closed.Load(), fresh.sent.Load())
	}
}

// logMIDI records the messages sent, as "on 1 60", "off 1 60", "cc 1 20 64".
type logMIDI struct {
	mu   sync.Mutex
	log  []string
	shut bool
}

func (f *logMIDI) add(format string, a ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut {
		return errors.New("closed")
	}
	f.log = append(f.log, fmt.Sprintf(format, a...))
	return nil
}

func (f *logMIDI) CC(channel, cc, value int) error { return f.add("cc %d %d %d", channel, cc, value) }
func (f *logMIDI) NoteOn(channel, note, velocity int) error {
	return f.add("on %d %d", channel, note)
}
func (f *logMIDI) NoteOff(channel, note int) error { return f.add("off %d %d", channel, note) }
func (f *logMIDI) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shut = true
	return nil
}

func (f *logMIDI) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.log)
}

// A note m8_midi_note plays gets its note off after its duration, and when
// omm8 closes before then: Close sends it on the port, then lets go.
func TestMIDINoteEnds(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	out := &logMIDI{}
	s.midi = out
	if got := call(t, cs, "m8_midi_note", map[string]any{"note": 60, "duration_ms": 50}); got != "ok" {
		t.Fatal(got)
	}
	time.Sleep(300 * time.Millisecond)
	if got := out.sent(); !slices.Equal(got, []string{"on 1 60", "off 1 60"}) {
		t.Fatalf("after its duration: %q", got)
	}
	if got := call(t, cs, "m8_midi_note", map[string]any{"note": 62, "channel": 3, "duration_ms": 30000}); got != "ok" {
		t.Fatal(got)
	}
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatalf("Close did not return with a note pending; sent %q", out.sent())
	}
	if got := out.sent(); !slices.Equal(got, []string{"on 1 60", "off 1 60", "on 3 62", "off 3 62"}) {
		t.Fatalf("at Close: %q", got)
	}
	if !out.shut {
		t.Error("the port was left open")
	}
}

// Opening the MIDI port holds no lock m8_state or Close needs: an open
// that takes long (another program holding the port) never freezes them.
func TestMIDIOpensOutsideTheLock(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{})
	opening, release := make(chan struct{}), make(chan struct{})
	s.openMIDI = func(string) (midi.Out, error) {
		close(opening)
		<-release
		return &fakeMIDI{}, nil
	}
	go s.midiOut()
	<-opening
	answered := make(chan struct{})
	go func() { s.state("test"); close(answered) }()
	select {
	case <-answered:
	case <-time.After(3 * time.Second):
		t.Error("m8_state waited for the MIDI port to open")
	}
	close(release)
	s.Close()
}

// An m8_midi_cue that could not enter live mode starts with the status
// that says why, so a batch counts it failed, and sends nothing.
func TestCueNotCuedHasAStatus(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	out := &logMIDI{}
	s.midi = out
	s.turns.Wait = 0
	s.model.PlayerPressed("down")
	if got := call(t, cs, "m8_midi_cue", map[string]any{"song_row": "04"}); !strings.HasPrefix(got, "BUSY: not cued") {
		t.Errorf("answer: %s", got)
	}
	got := call(t, cs, "m8_batch", map[string]any{"steps": []map[string]any{
		{"tool": "m8_midi_cue", "args": map[string]any{"song_row": "04"}}, {"tool": "m8_docs", "args": map[string]any{}}}})
	if strings.HasPrefix(got, "ok") {
		t.Errorf("batch: %s", got)
	}
	if sent := out.sent(); len(sent) > 0 {
		t.Errorf("sent %q", sent)
	}
}

// m8_state lists the CC sweeps running, and m8_batch stop=true stops them
// with the batches: a sweep a step started would otherwise move its
// parameter for minutes after.
func TestBatchStopEndsSweeps(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	out := &fakeMIDI{}
	s.midi = out
	got := call(t, cs, "m8_batch", map[string]any{"background": true, "steps": []map[string]any{
		{"tool": "m8_midi_cc", "args": map[string]any{"cc": 10, "value": 127, "from_value": 0, "duration_ms": 60000, "channel": 3}},
		{"tool": "m8_docs", "args": map[string]any{}, "at_ms": 60000}}})
	if !strings.HasPrefix(got, "ok") {
		t.Fatal(got)
	}
	eventually(t, "the sweep in m8_state", func() bool {
		return strings.Contains(call(t, cs, "m8_state", nil), `"sweeps": [`+"\n"+`  {"cc":10,"channel":3,"ends_in_s":`)
	})
	got = call(t, cs, "m8_batch", map[string]any{"stop": true})
	if !strings.Contains(got, "stopped the sweep of CC 10 on channel 3") {
		t.Errorf("stop: %s", got)
	}
	time.Sleep(50 * time.Millisecond) // a cancelled sweep stops at its next step
	before := out.sent.Load()
	time.Sleep(300 * time.Millisecond)
	if after := out.sent.Load(); after != before {
		t.Errorf("%d CCs sent after stop=true", after-before)
	}
	if st := call(t, cs, "m8_state", nil); !strings.Contains(st, `"sweeps": null`) {
		t.Errorf("state after stop: %s", st)
	}
}

// The MIDI tools answer FAILED text, as the others do, when the port
// can't be opened, and m8_midi_cc refuses half a sweep.
func TestMIDIFailuresAnswerFailed(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	s.openMIDI = func(string) (midi.Out, error) {
		return nil, errors.New("another program has the M8's MIDI open")
	}
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"m8_midi_note", map[string]any{"note": 60}, "FAILED: no note: another program"},
		{"m8_midi_cc", map[string]any{"cc": 1, "value": 64}, "FAILED: nothing sent: another program"},
		{"m8_midi_cue", map[string]any{"song_row": "01", "enter_live": false}, "FAILED: not cued: another program"},
		{"m8_midi_cc", map[string]any{"cc": 1, "value": 64, "duration_ms": 1000}, "FAILED: a sweep needs both from_value and duration_ms"},
		{"m8_midi_cc", map[string]any{"cc": 1, "value": 64, "from_value": 0}, "FAILED: a sweep needs both from_value and duration_ms"},
	} {
		if got := call(t, cs, c.tool, c.args); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s %v: %s", c.tool, c.args, got)
		}
	}
}
