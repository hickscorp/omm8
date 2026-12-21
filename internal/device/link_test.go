package device

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"omm8/internal/wire"
)

// spyM8 is a fake M8 that also keeps every message omm8 sent it.
type spyM8 struct {
	*fakeM8
	smu  sync.Mutex
	msgs [][]byte
}

// Write keeps the message, then answers as the fake does.
func (s *spyM8) Write(b []byte) (int, error) {
	s.smu.Lock()
	s.msgs = append(s.msgs, append([]byte(nil), b...))
	s.smu.Unlock()
	return s.fakeM8.Write(b)
}

// count is how many times msg was sent.
func (s *spyM8) count(msg []byte) int {
	s.smu.Lock()
	defer s.smu.Unlock()
	n := 0
	for _, m := range s.msgs {
		if bytes.Equal(m, msg) {
			n++
		}
	}
	return n
}

// A keyjazz note still on when omm8 lets go of everything (a handshake,
// Close) is stopped; none is sent when no note is on.
func TestReleaseAllStopsKeyjazz(t *testing.T) {
	s := &spyM8{fakeM8: newFake()}
	c, err := New(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	off := wire.KeyjazzOff()
	if n := s.count(off); n != 0 {
		t.Fatalf("%d note offs with no note on", n)
	}
	if err := c.Keyjazz(60, 100); err != nil {
		t.Fatal(err)
	}
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	if n := s.count(off); n != 1 {
		t.Fatalf("%d note offs after a handshake with a note on, want 1", n)
	}
	c.Keyjazz(62, 100)
	c.KeyjazzOff()
	c.Keyjazz(64, 100)
	c.Close()
	if n := s.count(off); n != 3 {
		t.Fatalf("%d note offs, want 3: Close left the note on", n)
	}
}

// A keyjazz note left on gets the keyjazz cure after its note off (a
// handshake, Close, a player gone with a key down): on the M8 such a note
// rang on after K FF.
func TestStopKeyjazzCures(t *testing.T) {
	s := &spyM8{fakeM8: newFake()}
	c, err := New(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var cured []uint8
	c.SetKeyjazzCure(func(note uint8) {
		mu.Lock()
		defer mu.Unlock()
		cured = append(cured, note)
	})
	c.StopKeyjazz() // no note on: nothing
	c.Keyjazz(60, 100)
	c.StopKeyjazz()
	c.Keyjazz(62, 100)
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	c.Keyjazz(64, 100)
	c.KeyjazzOff() // ended by omm8 itself: m8_keyjazz cures it knowing its track
	c.Keyjazz(65, 100)
	c.Close()
	mu.Lock()
	defer mu.Unlock()
	if want := []uint8{60, 62, 65}; !bytes.Equal(cured, want) {
		t.Fatalf("cured %v, want %v", cured, want)
	}
	if n := s.count(wire.KeyjazzOff()); n != 4 {
		t.Fatalf("%d note offs, want 4", n)
	}
}

// slowM8 is a fake M8 that draws, after R's clear, as the M8 does: the
// first character about 0.1 s later.
type slowM8 struct{ *fakeM8 }

func (s slowM8) Write(b []byte) (int, error) {
	if !bytes.Equal(b, wire.Reset) {
		return s.fakeM8.Write(b)
	}
	ps := screenPackets()
	s.out <- slip(ps[0])
	go func() {
		time.Sleep(95 * time.Millisecond)
		s.out <- slip(ps[1:]...)
	}()
	return len(b), nil
}

// Redraw returns once the screen is drawn again, not at its clear: a blank
// screen read meanwhile is no view.
func TestRedrawWaitsForTheScreen(t *testing.T) {
	c, err := New(slowM8{newFake()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Redraw(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Render(), "SONG") {
		t.Fatalf("Redraw returned before the screen was drawn:\n%s", c.Render())
	}
}

// stuckM8 is a fake M8 that stops taking messages, as an M8 that stopped
// reading while still plugged in: a write waits until its deadline.
type stuckM8 struct {
	*fakeM8
	stuck    atomic.Bool
	dmu      sync.Mutex
	deadline time.Time
}

func (s *stuckM8) SetWriteDeadline(t time.Time) error {
	s.dmu.Lock()
	defer s.dmu.Unlock()
	s.deadline = t
	return nil
}

func (s *stuckM8) Write(b []byte) (int, error) {
	if !s.stuck.Load() {
		return s.fakeM8.Write(b)
	}
	for {
		s.dmu.Lock()
		d := s.deadline
		s.dmu.Unlock()
		if !d.IsZero() && time.Now().After(d) {
			return 0, os.ErrDeadlineExceeded
		}
		select {
		case <-s.closed:
			return 0, os.ErrClosed
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// A write the M8 doesn't take fails the connection after the profile's
// Send wait, rather than holding the buttons, and Close, for good.
func TestSendDeadline(t *testing.T) {
	s := &stuckM8{fakeM8: newFake()}
	defer s.Close() // ends a blocked write if the deadline did not
	c, err := New(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	s.stuck.Store(true)
	done := make(chan error, 1)
	go func() { done <- c.SetButtons(wire.Down) }()
	select {
	case err := <-done:
		if err == nil || c.Err() == nil {
			t.Fatalf("a write the M8 never took: %v, connection error %v", err, c.Err())
		}
		if !strings.Contains(err.Error(), "took no message") {
			t.Fatalf("error %q", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a write the M8 never took is still waiting")
	}
	closed := make(chan struct{})
	go func() { c.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close waits on a write the M8 never took")
	}
}
