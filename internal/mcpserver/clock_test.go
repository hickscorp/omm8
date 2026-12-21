package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"omm8/internal/midi"
)

// fakeClock is an M8 sending start, then its clock at bpm, until ctx ends.
func fakeClock(bpm float64) func(context.Context, string, *midi.Clock) error {
	return func(ctx context.Context, _ string, c *midi.Clock) error {
		c.Feed([]byte{0xFA}, time.Now())
		t := time.NewTicker(time.Duration(float64(time.Minute) / bpm / midi.TicksPerBeat))
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case now := <-t.C:
				c.Feed([]byte{0xF8}, now)
			}
		}
	}
}

// With serve --clock, m8_state and the live strip have the tempo and the
// position from the M8's MIDI clock.
func TestClock(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	if strings.Contains(call(t, cs, "m8_state", nil), `"clock"`) {
		t.Error("m8_state has a clock without --clock")
	}
	if l := s.Live(); l.Clock != nil || l.ClockStatus != "" || l.Levels != nil || l.LevelsStatus != "" {
		t.Errorf("live strip with nothing on: %+v", l)
	}
	s.listenMIDI = fakeClock(120)
	s.startClock(s.ctx)
	var clock map[string]any
	eventually(t, "a tempo", func() bool {
		var state map[string]json.RawMessage
		if err := json.Unmarshal([]byte(call(t, cs, "m8_state", nil)), &state); err != nil {
			t.Fatal(err)
		}
		clock = nil
		json.Unmarshal(state["clock"], &clock)
		bpm, _ := clock["bpm"].(float64)
		return bpm > 0
	})
	if bpm := clock["bpm"].(float64); bpm < 100 || bpm > 140 || clock["running"] != true || clock["position"] == nil || clock["bar_ms"] == nil {
		t.Errorf("clock: %v", clock)
	}
	if l := s.Live(); l.Clock == nil || !l.Clock.Running || l.Clock.Bar < 1 {
		t.Errorf("live strip: %+v", l)
	}
}

// Before the M8 sends anything, the clock says how to turn it on.
func TestClockSilent(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	s.listenMIDI = func(ctx context.Context, _ string, _ *midi.Clock) error {
		<-ctx.Done()
		return nil
	}
	s.startClock(s.ctx)
	eventually(t, "the status", func() bool {
		return strings.Contains(call(t, cs, "m8_state", nil), `"clock": "no clock from the M8: it sends one with PROJECT > MIDI SETTINGS > SYNC OUT`)
	})
	if _, why := s.liveClock(time.Now()); !strings.HasPrefix(why, "no clock from the M8") {
		t.Errorf("live strip: %q", why)
	}
}

// With SYNC OUT on CLOCK the M8 sends ticks and no start or stop: m8_state
// then leaves running out and says why, rather than say false while the
// song plays. A device that closes takes what it said with it.
func TestClockWithoutTransport(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	first := true
	s.listenMIDI = func(ctx context.Context, card string, c *midi.Clock) error {
		if first {
			first = false
			c.Feed([]byte{0xFA, 0xF8, 0xF8}, time.Now()) // playing, then unplugged
			return errors.New("gone")
		}
		<-ctx.Done()
		return nil
	}
	s.startClock(s.ctx)
	eventually(t, "the device to close", func() bool {
		return strings.Contains(call(t, cs, "m8_state", nil), "not listening (gone)")
	})
	if st := s.clk.clock.State(time.Now()); st.Running || !st.Seen.IsZero() {
		t.Errorf("after the device closed: %+v", st)
	}

	s2 := New(s.ctx, Options{})
	t.Cleanup(s2.Close)
	s2.listenMIDI = func(ctx context.Context, _ string, c *midi.Clock) error {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case now := <-tick.C:
				c.Feed([]byte{0xF8}, now)
			}
		}
	}
	s2.startClock(s2.ctx)
	var clock map[string]any
	eventually(t, "a tempo", func() bool {
		var state map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s2.state("test")), &state); err != nil {
			t.Fatal(err)
		}
		clock = nil
		json.Unmarshal(state["clock"], &clock)
		bpm, _ := clock["bpm"].(float64)
		return bpm > 0
	})
	if _, ok := clock["running"]; ok || !strings.Contains(fmt.Sprint(clock["note"]), "no start or stop") || clock["position"] != nil {
		t.Errorf("ticks alone: %v", clock)
	}
}

// A clock that went quiet for seconds is off, whatever came before (a
// stray byte at open, a song with SYNC OUT off loaded): m8_state says how
// to turn it on, not that the M8 stopped sending it.
func TestClockQuietIsOff(t *testing.T) {
	t.Parallel()
	_, _, s := client(t)
	s.listenMIDI = func(ctx context.Context, _ string, c *midi.Clock) error {
		c.Feed([]byte{0xFC, 0xF8}, time.Now().Add(-5*time.Second))
		<-ctx.Done()
		return nil
	}
	s.startClock(s.ctx)
	eventually(t, "the hint", func() bool {
		return strings.Contains(s.state("test"), `"clock": "no clock from the M8: it sends one with PROJECT > MIDI SETTINGS > SYNC OUT`)
	})
	s.clk.clock.Feed([]byte{0xF8}, time.Now().Add(-time.Second))
	if st := s.state("test"); !strings.Contains(st, "the M8 stopped sending its clock") {
		t.Errorf("a second without ticks: %s", st)
	}
}
