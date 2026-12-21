package mcpserver

import (
	"context"
	"errors"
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
			if _, err := s.midiCC(1, 127, &from, 5000, 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if _, err := s.midiCC(1, 64, nil, 0, 1); err != nil {
		t.Fatal(err)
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
	if _, err := s.midiCC(1, 64, nil, 0, 1); err != nil {
		t.Fatal(err)
	}
	if !gone.closed.Load() || fresh.sent.Load() != 1 {
		t.Fatalf("closed %v, sent on the new port %d", gone.closed.Load(), fresh.sent.Load())
	}
}
