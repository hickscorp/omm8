package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"omm8/internal/audio"
	"omm8/internal/midi"
	"omm8/internal/ui"
)

// Clocking: with serve --clock, omm8 reads the M8's MIDI out, its clock,
// start, stop and song position, for the tempo and the position as the
// song plays: in m8_state and the web UI's live strip. The M8 sends them
// only with PROJECT > MIDI SETTINGS > SYNC OUT on, a setting of the song.

// clockRetry is how long between attempts to open the MIDI device.
const clockRetry = 5 * time.Second

// clockOff says how the M8 sends its clock, when none came.
const clockOff = "no clock from the M8: it sends one with PROJECT > MIDI SETTINGS > SYNC OUT on CLOCK or CLK+TRANSP+SPP (a setting of the song)"

// clockQuiet is how long without a tick before the clock is taken as off,
// with clockOff, rather than stopped for a moment: SYNC OUT on, the M8
// sends its clock stopped or playing (md/protocol-notes.md), so silence
// that long is SYNC OUT off, whatever came before.
const clockQuiet = 3 * time.Second

// clocking is the background reading of the M8's MIDI clock.
type clocking struct {
	mu     sync.Mutex
	on     bool
	status string // why it isn't listening; "" while it listens
	clock  midi.Clock
	stop   context.CancelFunc
	done   sync.WaitGroup
}

// listenMIDIDevice reads the MIDI out of the sound card named card into c
// until ctx ends or reading fails.
func listenMIDIDevice(ctx context.Context, card string, c *midi.Clock) error {
	path, err := midi.Find(card)
	if err != nil {
		return err
	}
	return midi.Listen(ctx, path, c)
}

// StartBackground starts what the options ask to run all along: the audio
// recording (Audio) and the MIDI clock (Clock). Both end with ctx or Close.
func (s *Server) StartBackground(ctx context.Context) {
	if s.opts.Audio {
		s.startHearing(ctx)
	}
	if s.opts.Clock {
		s.startClock(ctx)
	}
}

// startClock reads the M8's MIDI clock until ctx ends or Close, opening
// the device again when it fails.
func (s *Server) startClock(ctx context.Context) {
	k := &s.clk
	ctx, cancel := context.WithCancel(ctx)
	k.mu.Lock()
	k.on, k.stop, k.status = true, cancel, "starting: not listening yet"
	k.mu.Unlock()
	k.done.Go(func() {
		for {
			var err error
			if h := s.profile().Hardware; !h.MIDI {
				err = fmt.Errorf("%s has no MIDI over USB", h.Name)
			} else {
				k.mu.Lock()
				k.status = ""
				k.mu.Unlock()
				err = s.listenMIDI(ctx, h.MIDIName, &k.clock)
				// The device opened next may play another song, or none:
				// what this one said no longer holds.
				k.clock.Reset()
			}
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				err = errors.New("the MIDI device closed")
			}
			k.mu.Lock()
			k.status = "not listening (" + err.Error() + "): trying again every 5 s"
			k.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(clockRetry):
			}
		}
	})
}

// stopClock ends the clock's reading and waits for it.
func (k *clocking) stopClock() {
	k.mu.Lock()
	stop := k.stop
	k.mu.Unlock()
	if stop != nil {
		stop()
		k.done.Wait()
	}
}

// liveClock is the clock now for the web UI, or why there is none; both
// empty without --clock.
func (s *Server) liveClock(now time.Time) (*ui.LiveClock, string) {
	k := &s.clk
	k.mu.Lock()
	on, status := k.on, k.status
	k.mu.Unlock()
	switch {
	case !on:
		return nil, ""
	case status != "":
		return nil, status
	}
	st := k.clock.State(now)
	if st.Seen.IsZero() || !st.Ticking && now.Sub(st.Seen) > clockQuiet {
		return nil, clockOff
	}
	bar, beat, step := st.Position()
	return &ui.LiveClock{BPM: st.BPM, Ticking: st.Ticking, Running: st.Running && st.Ticking, Bar: bar, Beat: beat, Step: step}, ""
}

// clockState is m8_state's clock: the tempo and position from the M8's
// MIDI clock, or why there are none; nil without --clock.
func (s *Server) clockState() any {
	c, why := s.liveClock(time.Now())
	switch {
	case c == nil && why == "":
		return nil
	case c == nil:
		return why
	}
	st := map[string]any{"running": c.Running}
	// Without a start, continue or stop (SYNC OUT on CLOCK, or omm8 began
	// listening while the song played), whether it runs is unknown.
	transport := s.clk.clock.State(time.Now()).Transport
	if !transport {
		delete(st, "running")
	}
	if !c.Ticking {
		st["bpm"] = nil
		st["note"] = "no ticks in the last 0.5 s: the M8 stopped sending its clock"
		return st
	}
	st["bpm"] = c.BPM
	if c.BPM > 0 {
		beat := 60000 / c.BPM
		st["beat_ms"] = math.Round(beat)
		st["bar_ms"] = math.Round(4 * beat)
	}
	switch {
	case !transport:
		st["note"] = "no start or stop from the M8 since omm8 began listening: whether the song plays is m8_state's playing. " +
			"SYNC OUT on CLK+TRANSP+SPP sends them, and the position (from the next start)"
	case c.Running:
		st["position"] = fmt.Sprintf("%d.%d.%d", c.Bar, c.Beat, c.Step)
		st["position_is"] = "bar.beat.step from where playback started (16 steps a bar)"
	}
	return st
}

// levelsStale is how old the last measured window may be to show.
const levelsStale = time.Second

// liveLevels is the last levels the background recording measured, or why
// there are none; both empty without --audio.
func (s *Server) liveLevels(now time.Time) (*ui.Levels, string) {
	h := &s.hear
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case !h.on:
		return nil, ""
	case h.status != "":
		return nil, h.status
	case len(h.windows) == 0:
		return nil, "nothing recorded yet"
	}
	last := h.windows[len(h.windows)-1]
	if now.Sub(last.at) > levelsStale {
		return nil, "no audio in the last second"
	}
	db := func(v float64) float64 { return math.Round(v*10) / 10 }
	w := last.w
	return &ui.Levels{
		Peak: [2]float64{db(audio.PeakDB(w.Peak[0])), db(audio.PeakDB(w.Peak[1]))},
		RMS:  [2]float64{db(audio.DB(w.MeanSquare(0))), db(audio.DB(w.MeanSquare(1)))},
		Clip: w.ClipRuns[0]+w.ClipRuns[1] > 0,
	}, ""
}

// Live is the web UI's live strip: the clock and the levels now.
func (s *Server) Live() ui.Live {
	now := time.Now()
	var l ui.Live
	l.Clock, l.ClockStatus = s.liveClock(now)
	l.Levels, l.LevelsStatus = s.liveLevels(now)
	return l
}
