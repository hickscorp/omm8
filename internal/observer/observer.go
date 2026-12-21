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

// wake: the loop looks at the connection at least this often, so it
// notices one that failed without drawing anything. It polls omm8's own
// connection, not the M8's screen: no M8 timing. How long the screen
// must be quiet before it is read, how long moves stay omm8's and how a
// reading catches the cursor are the profile's (Hardware.Waits).
const wake = 100 * time.Millisecond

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
		if wait := o.conn.Profile().Hardware.Waits.Observe - time.Since(st.LastContent); wait > 0 {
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
	blink := o.conn.Profile().Hardware.Waits.Cursor
	for range blink.Tries {
		o.conn.Read(func(s *raster.Screen, st device.State) {
			count = st.Content
			v = view.Parse(s)
		})
		if v.CursorText != nil || v.Kind == "unknown" || v.Prompt != nil {
			found = true
			break
		}
		time.Sleep(blink.Gap)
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
	p := o.conn.Profile()
	if p.String() != o.profile {
		o.profile = p.String()
		o.model.SetLayout(&p.Firmware.Layout)
	}
	now := time.Now()
	// Moves soon after omm8's own presses are omm8's.
	moving := o.conn.Acting() || now.Sub(st.LastPress) < p.Hardware.Waits.OwnMoves
	// A screen read while the M8 was drawing it may show a value cut
	// short: the editor's reads don't always wait for it to settle (the
	// wait has a limit), nor do those of a tool that looks at once.
	if now.Sub(st.LastContent) < p.Hardware.Waits.Record.Quiet {
		o.model.ObserveDrawing(v, now, moving)
	} else {
		o.model.Observe(v, now, moving)
	}
	return v, true
}
