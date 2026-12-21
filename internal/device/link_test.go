package device

import (
	"bytes"
	"context"
	"strings"
	"sync"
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
