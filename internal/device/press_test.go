package device

import (
	"context"
	"errors"
	"slices"
	"testing"

	"omm8/internal/wire"
)

// omm8 puts no button down while the player holds one: the M8 would read
// both hands as one chord (the player's EDIT and omm8's DOWN as a value
// change). Letting go still passes.
func TestNoPressWhileThePlayerHolds(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	ctx := context.Background()
	if err := c.Hold(ctx, wire.Shift, 0); err != nil {
		t.Fatal(err)
	}
	c.SetPlayerButtons(wire.Edit)
	before := len(f.sent())
	var held *PlayerHeldError
	if err := c.Press(ctx, wire.Down); !errors.As(err, &held) || held.Held != wire.Edit {
		t.Fatalf("down with the player's EDIT held: %v", err)
	}
	if err := c.Tap(ctx, wire.Edit|wire.Right, 2, 0, 0); !errors.As(err, &held) {
		t.Fatalf("edit+right*2 with the player's EDIT held: %v", err)
	}
	if _, err := c.Clone(ctx, 1, func() bool { return true }); !errors.As(err, &held) {
		t.Fatalf("clone with the player's EDIT held: %v", err)
	}
	// Nothing new went down: only the SHIFT omm8 already held, with EDIT.
	for _, b := range f.sent()[before:] {
		if b&^(wire.Shift|wire.Edit) != 0 {
			t.Fatalf("sent %s while the player held EDIT: %v", b, f.sent()[before:])
		}
	}
	if err := c.Release(ctx); err != nil {
		t.Fatalf("letting go: %v", err)
	}
	if got := f.sent(); got[len(got)-1] != wire.Edit || c.Held() != 0 {
		t.Fatalf("after letting go: sent %v, held %s", got, c.Held())
	}
	c.SetPlayerButtons(0)
	if err := c.Press(ctx, wire.Down); err != nil {
		t.Fatalf("down once the player let go: %v", err)
	}
	if got := f.sent(); !slices.Contains(got, wire.Down) {
		t.Fatalf("down not sent: %v", got)
	}
}

// A chord refused halfway (the player pressed during it) lets go of the
// modifiers it had put down.
func TestRefusedChordLetsGo(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	f.mu.Lock()
	f.onButtons = func(b wire.Buttons) {
		if b == wire.Edit {
			go c.SetPlayerButtons(wire.Shift) // the player, between omm8's EDIT and RIGHT
		}
	}
	f.mu.Unlock()
	err := c.Press(context.Background(), wire.Edit|wire.Right)
	var held *PlayerHeldError
	if !errors.As(err, &held) {
		// The player's press came too late for this chord: nothing to see.
		t.Skipf("the player's press landed after the chord: %v", err)
	}
	f.mu.Lock()
	f.onButtons = nil
	f.mu.Unlock()
	got := f.sent()
	if last := got[len(got)-1]; last&wire.Edit != 0 {
		t.Fatalf("left EDIT down after the refusal: %v", got)
	}
}

// A press whose context has already ended sends nothing: a press of no
// time is one the M8 may still read.
func TestCancelledPressSendsNothing(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	before := len(f.sent())
	for _, press := range []func() error{
		func() error { return c.Press(ctx, wire.Edit) },
		func() error { return c.Tap(ctx, wire.Edit|wire.Right, 3, 0, 0) },
		func() error { _, err := c.Clone(ctx, 1, func() bool { return true }); return err },
		func() error { return c.Hold(ctx, wire.Edit, 0) },
	} {
		if err := press(); !errors.Is(err, context.Canceled) {
			t.Fatalf("want context.Canceled, got %v", err)
		}
	}
	if got := f.sent()[before:]; len(got) != 0 {
		t.Fatalf("sent %v", got)
	}
}

// A count is at most MaxCount: 'edit+right*200000000' would build gigabytes
// of steps, 'down*100000' press for over an hour.
func TestParseSequenceBoundsCounts(t *testing.T) {
	if _, err := ParseSequence("down*256"); err != nil {
		t.Errorf("down*256: %v", err)
	}
	for _, s := range []string{"down*257", "edit+right*200000000", "down*100000~"} {
		if _, err := ParseSequence(s); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}
