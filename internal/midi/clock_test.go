package midi

import (
	"testing"
	"time"
)

// ticksAt feeds n ticks at bpm from t0, and returns when the last came.
func ticksAt(c *Clock, t0 time.Time, n int, bpm float64) time.Time {
	per := time.Duration(float64(time.Minute) / bpm / TicksPerBeat)
	t := t0
	for i := range n {
		t = t0.Add(time.Duration(i) * per)
		c.Feed([]byte{tick}, t)
	}
	return t
}

func TestClockTempoAndPosition(t *testing.T) {
	var c Clock
	t0 := time.Unix(1000, 0)
	if st := c.State(t0); !st.Seen.IsZero() || st.Ticking || st.BPM != 0 {
		t.Fatalf("before anything: %+v", st)
	}
	c.Feed([]byte{start}, t0)
	end := ticksAt(&c, t0, 4*TicksPerBeat+TicksPerBeat+7, 120) // a bar, a beat and a step
	st := c.State(end)
	if !st.Running || !st.Ticking || st.BPM != 120 {
		t.Fatalf("playing: %+v", st)
	}
	if bar, beat, step := st.Position(); bar != 2 || beat != 2 || step != 2 {
		t.Errorf("position %d.%d.%d, want 2.2.2 (ticks %d)", bar, beat, step, st.Ticks)
	}
	c.Feed([]byte{stop}, end)
	if st := c.State(end); st.Running {
		t.Errorf("after stop: %+v", st)
	}
	if st := c.State(end.Add(time.Second)); st.Ticking || st.BPM != 0 {
		t.Errorf("a second without ticks: %+v", st)
	}
}

func TestClockSongPositionAndContinue(t *testing.T) {
	var c Clock
	t0 := time.Unix(1000, 0)
	// Song position 16 steps (a bar), split by a tick, then continue.
	c.Feed([]byte{songPos, 16, tick, 0, cont}, t0)
	if st := c.State(t0); !st.Running || st.Ticks != 96 {
		t.Fatalf("a tick before the continue doesn't move: %+v", st)
	}
	c.Feed([]byte{tick}, t0.Add(20*time.Millisecond))
	if bar, beat, step := c.State(t0).Position(); bar != 2 || beat != 1 || step != 1 {
		t.Errorf("after the continue: %d.%d.%d, want 2.1.1", bar, beat, step)
	}
}

func TestClockSkipsOtherMessages(t *testing.T) {
	var c Clock
	t0 := time.Unix(1000, 0)
	// A note on with running status, a sysex holding F2-like data, a
	// program change, then start.
	c.Feed([]byte{0x90, 60, 100, 62, 100, sysex, songPos, 5, 5, sysexEnd, 0xC0, 3, start, tick}, t0)
	st := c.State(t0)
	if !st.Running || st.Ticks != 0 {
		t.Errorf("%+v", st)
	}
}

func TestClockTempoAfterAGap(t *testing.T) {
	var c Clock
	t0 := time.Unix(1000, 0)
	ticksAt(&c, t0, 30, 90)
	end := ticksAt(&c, t0.Add(10*time.Second), 30, 140)
	if st := c.State(end); st.BPM != 140 {
		t.Errorf("BPM %v after a gap, want 140", st.BPM)
	}
}

// Ticks alone (SYNC OUT on CLOCK) say nothing of the transport: Running
// is then unknown, not false. Reset forgets it all.
func TestClockWithoutTransport(t *testing.T) {
	var c Clock
	t0 := time.Unix(1000, 0)
	end := ticksAt(&c, t0, 2*TicksPerBeat, 120)
	if st := c.State(end); st.Transport || st.Running || !st.Ticking || st.BPM != 120 {
		t.Fatalf("ticks alone: %+v", st)
	}
	c.Feed([]byte{stop}, end)
	if st := c.State(end); !st.Transport || st.Running {
		t.Fatalf("after a stop: %+v", st)
	}
	c.Feed([]byte{start}, end)
	c.Reset()
	if st := c.State(end); st.Transport || st.Running || st.Ticking || !st.Seen.IsZero() || st.Ticks != 0 {
		t.Fatalf("after Reset: %+v", st)
	}
}
