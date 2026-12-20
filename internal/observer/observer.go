// Package observer feeds the screens of a live M8 into the model: each
// time the view's text has been quiet for a moment, it parses the screen
// and records what it shows.
package observer

import (
	"context"
	"sync"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/raster"
	"omm8/internal/view"
)

// OwnMovesGrace: after omm8's last button message, screen moves are still
// its own for this long.
const OwnMovesGrace = 500 * time.Millisecond

// Quiet is how long the view's text must be still before it is read.
const Quiet = 80 * time.Millisecond

// Polling of the loop and of ObserveNow.
const (
	// wake: the loop looks at the connection at least this often, so it
	// notices one that failed without drawing anything.
	wake = 100 * time.Millisecond
	// cursorTries and cursorGap: ObserveNow reads the screen up to
	// cursorTries times, cursorGap apart, to catch a frame of the
	// cursor's animation where it shows.
	cursorTries = 10
	cursorGap   = 8 * time.Millisecond
)

// Observer watches one connection.
type Observer struct {
	mu      sync.Mutex // ObserveNow runs from the loop and from the editor; guards seen and profile
	conn    *device.Conn
	model   *model.Model
	seen    int    // the content count last recorded
	profile string // the profile last given to the model
	done    chan struct{}
}

// Start watches conn until ctx ends or the connection fails.
func Start(ctx context.Context, conn *device.Conn, m *model.Model) *Observer {
	o := &Observer{conn: conn, model: m, seen: -1, done: make(chan struct{})}
	go o.loop(ctx)
	return o
}

// Done is closed when the observer stops.
func (o *Observer) Done() <-chan struct{} { return o.done }

// loop waits for the screen to change and be quiet, then records it. It
// also wakes every so often (wake), so it notices a failed connection.
func (o *Observer) loop(ctx context.Context) {
	defer close(o.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-o.conn.Changed():
		case <-time.After(wake):
		}
		if o.conn.Err() != nil {
			return
		}
		st := o.conn.State()
		o.mu.Lock()
		seen := o.seen
		o.mu.Unlock()
		if st.Content == seen {
			continue // nothing new since the last recording
		}
		// Text was drawn a moment ago: wait for it to settle, then look again
		// at the next change or wake.
		if wait := Quiet - time.Since(st.LastContent); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			continue
		}
		o.ObserveNow()
	}
}

// ObserveNow reads the screen and records it. It skips (false) a screen
// caught between two frames of the cursor's animation, where the cursor
// can't be found, and one drawn on while it was read.
func (o *Observer) ObserveNow() (view.View, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var v view.View
	var count int
	found := false
	// The cursor blinks: try a few times to catch a frame where it shows.
	for range cursorTries {
		o.conn.Read(func(s *raster.Screen, st device.State) {
			count = st.Content
			v = view.Parse(s)
		})
		if v.CursorText != nil || v.Kind == "unknown" || v.Prompt != nil {
			found = true
			break
		}
		time.Sleep(cursorGap)
	}
	if !found {
		return v, false
	}
	st := o.conn.State()
	if st.Content != count {
		return v, false // drawn while parsing: the loop comes back
	}
	o.seen = count
	// The M8 may report a new profile (the player switched fonts): follow it.
	if p := o.conn.Profile(); p.String() != o.profile {
		o.profile = p.String()
		o.model.SetLayout(&p.Firmware.Layout)
	}
	now := time.Now()
	// Moves soon after omm8's own presses are omm8's.
	moving := o.conn.Acting() || now.Sub(st.LastPress) < OwnMovesGrace
	o.model.Observe(v, now, moving)
	return v, true
}
