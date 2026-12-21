package midi

import (
	"context"
	"math"
	"os"
	"sync"
	"syscall"
	"time"
)

// The M8's MIDI out: with PROJECT > MIDI SETTINGS > SYNC OUT on CLOCK (or
// with TRANSP. and SPP), it sends a clock of 24 ticks a beat, start, stop
// and continue, and the song position. Clock follows them, for the
// tempo and where the song is. It never sends anything.

// Realtime and system messages the clock reads.
const (
	tick     = 0xF8
	start    = 0xFA
	cont     = 0xFB
	stop     = 0xFC
	songPos  = 0xF2
	sysex    = 0xF0
	sysexEnd = 0xF7
)

// TicksPerBeat is MIDI clock's resolution: 24 ticks a quarter note. The M8
// has 4 steps a beat and 16 a bar, so a step is 6 ticks and a bar 96.
const TicksPerBeat = 24

// ClockStale is how long without a tick before the clock is taken as
// stopped sending.
const ClockStale = 500 * time.Millisecond

// tempoTicks is how many ticks the tempo is measured over: a beat.
const tempoTicks = TicksPerBeat + 1

// Clock follows MIDI clock and transport from the bytes a device sends.
// It is safe for concurrent use.
type Clock struct {
	mu        sync.Mutex
	ticks     []time.Time // the last tempoTicks ticks
	running   bool
	transport bool // a start, continue or stop came
	pos       int  // ticks since the start
	fresh     bool // the next tick is at pos, not after it
	seen      time.Time

	// The parser: the status byte whose data comes, and what came.
	status byte
	need   int
	got    []byte
}

// ClockState is what the clock says at one moment.
type ClockState struct {
	// Seen is when the last clock or transport message arrived; zero
	// before any.
	Seen time.Time
	// Ticking is whether ticks arrive (one in the last ClockStale).
	Ticking bool
	// BPM is the tempo measured from the ticks, to a tenth; 0 when not
	// ticking or too few ticks came yet.
	BPM float64
	// Running is whether a start or continue came last, and not a stop.
	Running bool
	// Transport is whether any start, continue or stop came: without
	// them (SYNC OUT on CLOCK, or omm8 started while the song played),
	// Running says nothing of whether the song plays.
	Transport bool
	// Ticks is the position, in ticks from the start of the song.
	Ticks int
}

// Position is Ticks as the bar, beat and step, each from 1, in 4/4 with 4
// steps a beat, as the M8 counts a phrase of 16 steps.
func (s ClockState) Position() (bar, beat, step int) {
	t := s.Ticks
	return t/(4*TicksPerBeat) + 1, t/TicksPerBeat%4 + 1, t/(TicksPerBeat/4)%4 + 1
}

// Feed takes bytes as they arrived at now.
func (c *Clock) Feed(p []byte, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, b := range p {
		c.feed(b, now)
	}
}

// feed takes one byte. Realtime bytes (F8-FF) can come between any two
// bytes of another message, and don't end it.
func (c *Clock) feed(b byte, now time.Time) {
	switch {
	case b >= tick:
		c.realtime(b, now)
	case b == sysex:
		c.status, c.got = sysex, nil
	case b == sysexEnd:
		c.status = 0
	case b >= 0x80:
		c.status, c.got = b, nil
		c.need = dataBytes(b)
		if c.need == 0 && b >= 0xF0 {
			c.status = 0
		}
	case c.status == 0 || c.status == sysex:
		// data with nothing to belong to, or inside a sysex
	default:
		c.got = append(c.got, b)
		if len(c.got) < c.need {
			return
		}
		if c.status == songPos {
			c.pos, c.fresh = (int(c.got[0])|int(c.got[1])<<7)*(TicksPerBeat/4), true
			c.seen = now
		}
		c.got = c.got[:0]
		if c.status >= 0xF0 {
			c.status = 0 // system common messages have no running status
		}
	}
}

// dataBytes is how many data bytes follow a status byte.
func dataBytes(status byte) int {
	switch {
	case status == songPos:
		return 2
	case status == 0xF1 || status == 0xF3:
		return 1
	case status >= 0xF0:
		return 0
	case status&0xF0 == 0xC0 || status&0xF0 == 0xD0:
		return 1
	}
	return 2
}

// realtime takes a clock tick or a transport message.
func (c *Clock) realtime(b byte, now time.Time) {
	switch b {
	case tick:
		if n := len(c.ticks); n > 0 && now.Sub(c.ticks[n-1]) > ClockStale/2 {
			c.ticks = c.ticks[:0] // a gap: the tempo starts again
		}
		c.ticks = append(c.ticks, now)
		if len(c.ticks) > tempoTicks {
			c.ticks = c.ticks[1:]
		}
		switch {
		case !c.running:
		case c.fresh:
			c.fresh = false
		default:
			c.pos++
		}
	case start:
		c.running, c.pos, c.fresh, c.transport = true, 0, true, true
	case cont:
		c.running, c.transport = true, true
	case stop:
		c.running, c.transport = false, true
	default:
		return // active sensing, reset: not the clock's
	}
	c.seen = now
}

// Reset forgets everything the clock followed, as before the first byte:
// for a device opened again, which may be another song or stopped.
func (c *Clock) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ticks, c.running, c.transport, c.pos, c.fresh, c.seen = nil, false, false, 0, false, time.Time{}
	c.status, c.need, c.got = 0, 0, nil
}

// State is the clock at now.
func (c *Clock) State(now time.Time) ClockState {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := ClockState{Seen: c.seen, Running: c.running, Transport: c.transport, Ticks: c.pos}
	n := len(c.ticks)
	st.Ticking = n > 0 && now.Sub(c.ticks[n-1]) < ClockStale
	if st.Ticking && n >= 7 {
		per := c.ticks[n-1].Sub(c.ticks[0]).Seconds() / float64(n-1)
		st.BPM = math.Round(60/(per*TicksPerBeat)*10) / 10
	}
	return st
}

// Listen reads the MIDI device at path into c until ctx ends or reading
// fails. Opening it takes the device's input: no other program can read
// the M8's MIDI while it listens.
func Listen(ctx context.Context, path string, c *Clock) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // see opened
	if err != nil {
		return opened(err)
	}
	stop := context.AfterFunc(ctx, func() { f.Close() }) // ends a blocked Read
	defer stop()
	defer f.Close()
	buf := make([]byte, 256)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			c.Feed(buf[:n], time.Now())
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}
