package mcpserver

import (
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"omm8/internal/audio"
)

// Hearing: with serve --audio, omm8 records the M8's audio all along and
// keeps the last minute measured, so that m8_state can say what the mix did
// lately, and m8_listen recent=true answers at once (md/listening.md).

const (
	hearKeep  = 60 * time.Second // the buffer
	hearState = 10 * time.Second // what m8_state sums up
	hearRetry = 5 * time.Second  // between attempts to record
	hearStall = 3 * time.Second  // no audio this long: record again
)

// stamped is a window and when its first frame was recorded.
type stamped struct {
	at time.Time
	w  audio.Window
}

// hearing is the background recording.
type hearing struct {
	mu      sync.Mutex
	on      bool
	source  string
	host    string // hostInputNote of the recording, if any
	rate    int
	status  string // why it isn't recording; "" while it records
	windows []stamped
	seen    []position
	stop    context.CancelFunc
	done    sync.WaitGroup
}

// startHearing records the M8's audio until ctx ends or Close.
func (s *Server) startHearing(ctx context.Context) {
	h := &s.hear
	ctx, cancel := context.WithCancel(ctx)
	h.mu.Lock()
	h.on, h.stop, h.status = true, cancel, "starting: nothing recorded yet"
	h.mu.Unlock()
	h.done.Go(func() { watchPositions(ctx, s.model, h.addPosition) })
	h.done.Go(func() {
		for {
			err := s.hearOnce(ctx, h)
			if ctx.Err() != nil {
				return
			}
			h.mu.Lock()
			h.status = "not recording (" + err.Error() + "): trying again every 5 s"
			h.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(hearRetry):
			}
		}
	})
}

// stopHearing ends the background recording and waits for it.
func (h *hearing) stopHearing() {
	h.mu.Lock()
	stop := h.stop
	h.mu.Unlock()
	if stop != nil {
		stop()
		h.done.Wait()
	}
}

// hearOnce records until the audio stops or ctx ends.
func (s *Server) hearOnce(ctx context.Context, h *hearing) error {
	dev := s.profile().Hardware.Audio
	an := audio.NewAnalyzer(dev.Rate, dev.Channels, listenWindow)
	var total int // frames recorded
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	rec, err := s.openAudio(dev, func(p []float32) {
		now := time.Now()
		an.Write(p)
		total += len(p) / max(dev.Channels, 1)
		// Stamp each window from when its frames arrived, so the audio's
		// clock never drifts from the screen's.
		for _, w := range an.Take() {
			start := int(math.Round(w.Start.Seconds() * float64(dev.Rate)))
			ago := time.Duration(float64(total-start) / float64(dev.Rate) * float64(time.Second))
			h.add(stamped{at: now.Add(-ago), w: w}, now)
		}
		last.Store(now.UnixNano())
	})
	if err != nil {
		return err
	}
	defer rec.Close()
	h.mu.Lock()
	// Windows from before a gap would pass for the last seconds.
	h.source, h.host, h.rate, h.status, h.windows = rec.Name(), hostInputNote(rec), dev.Rate, "", nil
	h.mu.Unlock()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if time.Since(time.Unix(0, last.Load())) > hearStall {
			return errors.New("the audio stopped")
		}
	}
}

// add keeps a window, and forgets those older than hearKeep.
func (h *hearing) add(w stamped, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.windows = append(h.windows, w)
	i := 0
	for i < len(h.windows) && now.Sub(h.windows[i].at) > hearKeep {
		i++
	}
	h.windows = h.windows[i:]
}

// addPosition keeps a screen's position. Those older than hearKeep go,
// but the last of them: a window may need the position seen before it.
func (h *hearing) addPosition(p position) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen = append(h.seen, p)
	i := 0
	for i+1 < len(h.seen) && time.Since(h.seen[i+1].at) > hearKeep {
		i++
	}
	h.seen = h.seen[i:]
}

// recent is the last d of the recording: its windows, with their starts
// from the first one's, and where they were.
func (h *hearing) recent(d time.Duration) (ws []audio.Window, where positions, rate int, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.on {
		return nil, positions{}, 0, errors.New("omm8 records the M8 in the background only with serve --audio")
	}
	if h.status != "" {
		return nil, positions{}, 0, errors.New(h.status)
	}
	cut := time.Now().Add(-d)
	for _, w := range h.windows {
		// A window that overlaps the cut counts.
		if w.at.Add(time.Duration(float64(w.w.Frames) / float64(h.rate) * float64(time.Second))).Before(cut) {
			continue
		}
		if len(ws) == 0 {
			where.start = w.at
		}
		w.w.Start = w.at.Sub(where.start)
		ws = append(ws, w.w)
	}
	if len(ws) == 0 {
		return nil, positions{}, 0, errors.New("nothing recorded yet")
	}
	where.seen = append([]position(nil), h.seen...)
	return ws, where, h.rate, nil
}

// hearingState is m8_state's audio: the last hearState summed up, or why
// there is none; nil without serve --audio.
func (s *Server) hearingState() any {
	h := &s.hear
	h.mu.Lock()
	on, status, host := h.on, h.status, h.host
	h.mu.Unlock()
	if !on {
		return nil
	}
	if status != "" {
		return status
	}
	ws, where, rate, err := h.recent(hearState)
	if err != nil {
		return err.Error()
	}
	sum := audio.Summarize(ws, rate, audio.Options{})
	db := func(v float64) float64 { return math.Round(v*10) / 10 }
	ago := func(d time.Duration) float64 {
		return math.Round(time.Since(where.start.Add(d)).Seconds()*10) / 10
	}
	var clips, silences []map[string]any
	for _, c := range sum.Clips {
		clips = append(clips, map[string]any{"s_ago": ago(c.Start), "channels": c.Channels, "runs": c.Runs, "at": where.at(c.Start)})
	}
	for _, sp := range sum.Silences {
		silences = append(silences, map[string]any{"from_s_ago": ago(sp.Start), "to_s_ago": ago(sp.End), "channels": sp.Channels})
	}
	st := map[string]any{
		"last_s":    math.Round(sum.Duration.Seconds()*10) / 10,
		"peak_dbfs": []float64{db(sum.Peak[0]), db(sum.Peak[1])},
		"rms_dbfs":  []float64{db(sum.RMS[0]), db(sum.RMS[1])},
		"clipping":  clips,
		"silences":  silences,
	}
	if host != "" {
		st["note"] = host
	}
	return st
}
