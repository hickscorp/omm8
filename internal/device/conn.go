// Package device is the live connection to an M8: a goroutine reads the
// display stream into the screen, and button presses go out with the
// profile's timing.
//
// omm8 sends nothing the player could not; it cannot see the player's own
// presses on the device, only what they change on screen. The player's
// presses through omm8 (the bridge, the web UI) go out merged with omm8's,
// and omm8 puts no button down while the player holds one
// (PlayerHeldError). The clocks kept here (last drawing, last text, last
// press) are how the layers above tell omm8's changes from the player's.
package device

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/recording"
	"omm8/internal/transport"
	"omm8/internal/wire"
)

// State is the connection's clocks and counters.
type State struct {
	// LastDraw is the last drawing that counts as activity: text, and
	// rectangles larger than cursor corners (which animate forever).
	LastDraw time.Time
	// LastChar and Chars: the last character drawn, and how many so far.
	LastChar time.Time
	Chars    int
	// LastContent and Content: the same, for text in the view's own area
	// (the track display on the right changes during playback).
	LastContent time.Time
	Content     int
	// Infos counts SystemInfo packets.
	Infos int
	// LastPress is when omm8 last sent a button state.
	LastPress time.Time
	// LastPlayerPress and PlayerPresses: the player's button states sent
	// through omm8 (the bridge), which are not omm8's.
	LastPlayerPress time.Time
	PlayerPresses   int
}

// Conn is a connection to an M8. Its methods are safe for concurrent use.
type Conn struct {
	port transport.Port
	rec  *recording.Writer
	// recFile is the file behind rec when Open created it; Close closes it.
	recFile io.Closer

	mu      sync.Mutex
	screen  *raster.Screen
	state   State
	err     error
	changed chan struct{}   // closed and replaced on every change
	flips   map[[2]int]flip // each character's last change, for the clocks

	subs   map[chan []byte]struct{} // copies of the raw stream from the M8
	acting int                      // omm8 actions running
	held   wire.Buttons             // modifiers kept down by a 'chord~'

	// The M8 has one set of buttons, pressed by omm8 and by the player (the
	// bridge, the web UI): it is sent the union of both, as two hands on it
	// would press, so neither lets go of what the other holds.
	buttonsMu     sync.Mutex   // orders button states, and guards the two below
	ownButtons    wire.Buttons // omm8's, as last set
	playerButtons wire.Buttons // the player's, as last set

	// keyjazzOn: a keyjazz note (keyjazzNote) was sent and no note off
	// since; keyjazzCure ends one that rings on (sendMu).
	keyjazzOn   bool
	keyjazzNote uint8
	keyjazzCure func(note uint8)
	// stuck: why a write timed out, after which none is tried (sendMu).
	stuck error

	sendMu sync.Mutex    // one message at a time on the port
	done   chan struct{} // closed when the reader goroutine ends
	closed bool          // Close was called (c.mu)

	unverified bool // EDIT is allowed on a profile that was never measured (c.mu)
}

// Options for Open.
type Options struct {
	// Port is the serial device; empty finds the M8.
	Port string
	// Record writes the session to this file.
	Record string
	// Unverified allows EDIT on an M8 whose profile was never measured
	// (another model, firmware or font): omm8 may then misread the screen.
	Unverified bool
}

// Open finds the M8, connects and gets a complete screen.
func Open(ctx context.Context, opt Options) (*Conn, error) {
	path := opt.Port
	if path == "" {
		ids := profile.Default.USBIDs()
		var ok bool
		if path, ok = transport.Find(ids); !ok {
			return nil, fmt.Errorf("no M8 found (USB %s on /dev/ttyACM*): is it plugged in and on?", joinIDs(ids))
		}
	}
	port, err := transport.OpenSerial(path)
	if err != nil {
		return nil, err
	}
	var rec io.Writer
	var recFile *os.File
	if opt.Record != "" {
		recFile, err = os.Create(opt.Record)
		if err != nil {
			port.Close()
			return nil, err
		}
		rec = recFile
	}
	c, err := New(port, rec)
	if err != nil {
		port.Close()
		if recFile != nil {
			recFile.Close()
		}
		return nil, err
	}
	if recFile != nil {
		// Assigned only when there is a file: a nil *os.File in the
		// io.Closer would not be nil.
		c.recFile = recFile
	}
	c.SetUnverified(opt.Unverified)
	if err := c.Handshake(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// joinIDs lists USB IDs as "16c0:048a or 2341:0043".
func joinIDs(ids []profile.USBID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return strings.Join(s, " or ")
}

// New starts reading from port. rec, if not nil, records the session.
// Call Handshake for a complete screen.
func New(port transport.Port, rec io.Writer) (*Conn, error) {
	c := &Conn{
		port:    port,
		screen:  raster.NewScreen(raster.DefaultConfig()),
		changed: make(chan struct{}),
		done:    make(chan struct{}),
	}
	if rec != nil {
		w, err := recording.NewWriter(rec)
		if err != nil {
			return nil, err
		}
		c.rec = w
	}
	go c.read()
	return c, nil
}

// Name is the port's name.
func (c *Conn) Name() string { return c.port.Name() }

// notify wakes everything waiting for a change: it closes the current
// channel and installs a new one. Call with c.mu held.
func (c *Conn) notify() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// read is the reader goroutine: the only reader of the port. It records and
// forwards each chunk, decodes it into the screen and updates the clocks,
// until the port fails or is closed.
func (c *Conn) read() {
	defer close(c.done)
	var dec wire.SLIPDecoder
	var parser wire.Parser
	buf := make([]byte, 1<<16)
	for {
		n, err := c.port.Read(buf)
		// Bytes read come first: a read may return data and an error.
		if n > 0 {
			c.take(buf[:n], &dec, &parser)
		}
		if err != nil {
			c.fail(err)
			return
		}
	}
}

// take handles one chunk from the M8: it records it, copies it to the
// subscribers, and applies its complete packets to the screen. A packet
// split across reads waits in dec for its end.
func (c *Conn) take(data []byte, dec *wire.SLIPDecoder, parser *wire.Parser) {
	if c.rec != nil {
		// A failing recording must not stop the session; the Writer
		// remembers its error.
		_ = c.rec.Write(recording.FromM8, data)
	}
	packets := dec.Feed(data)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- append([]byte(nil), data...): // buf is reused by the next read
		default: // a slow reader loses bytes; SLIP resyncs at the next frame
		}
	}
	for _, raw := range packets {
		pkt := parser.Parse(raw)
		ch, isChar := pkt.(wire.DrawChar)
		counts := !isChar || c.changes(ch, now)
		c.screen.Apply(pkt)
		if counts {
			c.updateClocks(pkt, now)
		}
	}
	c.notify()
}

// fail records why the reader stopped, and wakes the waiters so they
// return it.
func (c *Conn) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		c.err = errors.New("connection closed")
	} else {
		c.err = fmt.Errorf("M8 connection lost: %w", err)
	}
	c.notify()
}

// changes reports whether drawing ch changes the screen, for the clocks
// (c.mu held). The M8 redraws some characters every frame as they were,
// and flips others between two looks (the phrase view's cursor row
// marker, during playback): counted, they would keep the screen from
// ever being quiet, and every wait for it would run to its limit.
func (c *Conn) changes(ch wire.DrawChar, now time.Time) bool {
	at := [2]int{ch.X, ch.Y}
	cell := raster.Cell{Char: ch.Char, FG: ch.FG, BG: ch.BG}
	old, ok := c.screen.CellAt(ch.X, ch.Y)
	if ok && old == cell {
		return false
	}
	if c.flips == nil {
		c.flips = map[[2]int]flip{}
	}
	f, seen := c.flips[at]
	c.flips[at] = flip{before: old, at: now}
	return !seen || f.before != cell || now.Sub(f.at) >= c.profile().Hardware.Cursor.Flicker
}

// flip is a character's last change: what it showed before, and when.
type flip struct {
	before raster.Cell
	at     time.Time
}

// updateClocks counts one packet in the state (c.mu held).
func (c *Conn) updateClocks(pkt wire.Packet, now time.Time) {
	switch pkt := pkt.(type) {
	case wire.SystemInfo:
		c.state.Infos++
	case wire.DrawChar:
		c.state.Chars++
		c.state.LastChar, c.state.LastDraw = now, now
		if pkt.X < c.contentLimit() {
			c.state.Content++
			c.state.LastContent = now
		}
	case wire.DrawRect:
		// Tiny rectangles are the cursor's animation: not activity.
		if pkt.W*pkt.H > c.tinyArea() {
			c.state.LastDraw = now
		}
	}
}

// Subscribe returns a copy of the raw bytes from the M8 as they arrive,
// for another program that speaks the protocol (m8c). cancel ends it and
// closes the channel.
func (c *Conn) Subscribe() (stream <-chan []byte, cancel func()) {
	ch := make(chan []byte, 1024)
	c.mu.Lock()
	if c.subs == nil {
		c.subs = map[chan []byte]struct{}{}
	}
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.subs, ch)
			c.mu.Unlock()
			close(ch)
		})
	}
}

// contentLimit is the x where the track display starts (c.mu held). With
// an unknown font it is a share of the screen's width.
func (c *Conn) contentLimit() int {
	p := c.profile()
	if p.Font.Cell.X > 0 {
		return p.Firmware.Layout.ContentCols * p.Font.Cell.X
	}
	return c.screen.Size().X * 85 / 100
}

// tinyArea is the largest rectangle that counts as cursor animation (c.mu held).
func (c *Conn) tinyArea() int { return c.profile().Hardware.Cursor.TinyArea }

// profile is the M8's profile, or the fallback before its SystemInfo
// (c.mu held). It is a pointer, not a copy, as the reader asks for it at
// every character drawn; callers must not change it. The screen replaces
// its profile rather than changing it, so it is safe to read under c.mu.
func (c *Conn) profile() *profile.Profile {
	if c.screen.Profile != nil {
		return c.screen.Profile
	}
	return &fallback
}

// fallback is the profile before the M8 sends its SystemInfo.
var fallback = profile.Fallback()

// Profile is what omm8 knows about the connected M8.
func (c *Conn) Profile() profile.Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return *c.profile()
}

// Err is why the connection failed, or nil.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// State returns the clocks and counters.
func (c *Conn) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// WithScreen runs f with the screen, which does not change meanwhile.
// f must not keep the screen.
func (c *Conn) WithScreen(f func(*raster.Screen)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c.screen)
}

// Read runs f with the screen and the clocks, which don't change
// meanwhile. f must not keep the screen.
func (c *Conn) Read(f func(*raster.Screen, State)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c.screen, c.state)
}

// Changed returns a channel closed at the next change (new drawing, a
// failure).
func (c *Conn) Changed() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.changed
}

// BeginAction marks the start of an omm8 action (screen moves meanwhile are
// omm8's); call the returned function at its end.
func (c *Conn) BeginAction() (end func()) {
	c.mu.Lock()
	c.acting++
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			c.acting--
			c.notify() // RedrawWhenIdle waits for it
			c.mu.Unlock()
		})
	}
}

// Acting tells whether an omm8 action is running.
func (c *Conn) Acting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.acting > 0
}

// Render is the screen as text for agents.
func (c *Conn) Render() string {
	var s string
	c.WithScreen(func(sc *raster.Screen) { s = sc.Render() })
	return s
}

// Close releases the buttons, ends the display session and closes the port.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	// Best effort: the port may already be gone. Buttons held by a 'chord~'
	// go up first, with time for the M8 to take it before the disconnect.
	c.releaseAll()
	_, gap := c.timing()
	time.Sleep(gap)
	_ = c.send(wire.Disconnect)
	err := c.port.Close()
	<-c.done // closing the port ends the reader
	if c.recFile != nil {
		if cerr := c.recFile.Close(); err == nil {
			err = cerr
		}
	}
	// A recording that stopped (a full disk) says so here: its writes
	// are best effort, so nothing said it before.
	if c.rec != nil && err == nil {
		if rerr := c.rec.Err(); rerr != nil {
			err = fmt.Errorf("the recording stopped early: %w", rerr)
		}
	}
	return err
}

// send writes one message to the M8 and records it.
func (c *Conn) send(b []byte) error {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	return c.sendLocked(b)
}

// sendLocked is send with sendMu held.
func (c *Conn) sendLocked(b []byte) error {
	if c.stuck != nil {
		return c.stuck // a write already timed out: nothing more goes through
	}
	if c.rec != nil {
		_ = c.rec.Write(recording.ToM8, b)
	}
	// A write the M8 doesn't take would hold sendMu, the buttons and the
	// turns for good, and Close behind them: give it a deadline, on ports
	// that have them (the serial port).
	c.mu.Lock()
	wait := c.profile().Hardware.Waits.Send
	c.mu.Unlock()
	dl, _ := c.port.(interface{ SetWriteDeadline(time.Time) error })
	if dl != nil && dl.SetWriteDeadline(time.Now().Add(wait)) != nil {
		dl = nil // no deadlines on this file
	}
	_, err := c.port.Write(b)
	if dl != nil {
		dl.SetWriteDeadline(time.Time{})
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.fail(fmt.Errorf("the M8 took no message within %v: if it is frozen, restart it", wait))
		c.stuck = c.Err()
		return c.stuck
	}
	return err
}

// waitFor waits until cond (called with c.mu held) is true, the timeout
// passes (false), or the connection fails or ctx ends (an error).
func (c *Conn) waitFor(ctx context.Context, timeout time.Duration, cond func() bool) (bool, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		c.mu.Lock()
		if c.err != nil {
			err := c.err
			c.mu.Unlock()
			return false, err
		}
		if cond() {
			c.mu.Unlock()
			return true, nil
		}
		ch := c.changed
		c.mu.Unlock()
		select {
		case <-ch:
		case <-timer.C:
			c.mu.Lock()
			ok := cond()
			c.mu.Unlock()
			return ok, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

// waitQuiet waits until last() is at least quiet ago (c.mu held when
// called), or the timeout passes (false).
func (c *Conn) waitQuiet(ctx context.Context, quiet, timeout time.Duration, last func() time.Time) (bool, error) {
	start := time.Now()
	deadline := start.Add(timeout)
	for {
		c.mu.Lock()
		if c.err != nil {
			err := c.err
			c.mu.Unlock()
			return false, err
		}
		since := last()
		if since.Before(start) {
			since = start
		}
		c.mu.Unlock()
		now := time.Now()
		if now.Sub(since) >= quiet {
			return true, nil
		}
		if !now.Before(deadline) {
			return false, nil
		}
		wait := min(since.Add(quiet).Sub(now), deadline.Sub(now))
		if err := sleep(ctx, wait); err != nil {
			return false, err
		}
	}
}

// sleep waits for d, or until ctx ends (its error).
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WaitSettled waits until nothing was drawn for quiet (the oscilloscope and
// cursor corners don't count). During playback the M8 redraws all the time
// and this times out (false): the screen is still current.
func (c *Conn) WaitSettled(ctx context.Context, quiet, timeout time.Duration) (bool, error) {
	return c.waitQuiet(ctx, quiet, timeout, func() time.Time { return c.state.LastDraw })
}

// WaitContentQuiet waits until no text was drawn in the view's area for quiet.
func (c *Conn) WaitContentQuiet(ctx context.Context, quiet, timeout time.Duration) (bool, error) {
	return c.waitQuiet(ctx, quiet, timeout, func() time.Time { return c.state.LastContent })
}

// WaitTextUpdate waits, after a press, for the first character drawn since
// the count since (State.Chars), up to first; then until characters stop
// for quiet, up to limit. Only text counts: animations never settle.
func (c *Conn) WaitTextUpdate(ctx context.Context, since int, first, quiet, limit time.Duration) (bool, error) {
	ok, err := c.waitFor(ctx, first, func() bool { return c.state.Chars != since })
	if !ok || err != nil {
		return false, err
	}
	end := time.Now().Add(limit)
	for {
		c.mu.Lock()
		last, failed := c.state.LastChar, c.err
		c.mu.Unlock()
		if failed != nil {
			// A dead connection draws nothing more: that is no settled screen.
			return false, failed
		}
		now := time.Now()
		if now.Sub(last) >= quiet || !now.Before(end) {
			return true, nil
		}
		if err := sleep(ctx, min(quiet, end.Sub(now))); err != nil {
			return false, err
		}
	}
}

// Handshake gets a complete screen. The M8 only sends what changes, so a
// client needs a full redraw to start from. E and R back to back are not
// reliable; what works is D (end any old session), E (the M8 answers with
// SystemInfo), then R (a clear, then the whole screen). It tries three
// times.
func (c *Conn) Handshake(ctx context.Context) error {
	// Write errors are not checked here: a dead port also ends the reader,
	// and the waits below return its error.
	// The M8 has not said what it is yet: these are the waits of the
	// profile so far (the fallback's, on a first handshake).
	hw := c.Profile().Hardware.Waits.Handshake
	for range 3 {
		_ = c.send(wire.Disconnect)
		if err := sleep(ctx, hw.Disconnect); err != nil {
			return err
		}
		infos := c.State().Infos
		_ = c.send(wire.Enable)
		// No SystemInfo is no failure yet: the redraw below tells.
		if _, err := c.waitFor(ctx, hw.Info, func() bool { return c.state.Infos != infos }); err != nil {
			return err
		}
		ok, err := c.askRedraw(ctx)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		// An earlier session that ended without letting go (killed, or a
		// crash) may have left a button down: release everything.
		c.releaseAll()
		// The clear comes first; then the title and the grid.
		if _, err := c.waitFor(ctx, hw.Drawn, func() bool { return c.screen.CharCount() >= hw.DrawnChars }); err != nil {
			return err
		}
		_, err = c.WaitSettled(ctx, hw.Settle.Quiet, hw.Settle.Limit)
		return err
	}
	return errors.New("the M8 did not send a full screen (no redraw after E and R)")
}

// askRedraw sends R and tells whether the M8 cleared the screen, which
// starts a full redraw, within the profile's Handshake.Clear.
func (c *Conn) askRedraw(ctx context.Context) (bool, error) {
	var clears int
	c.WithScreen(func(s *raster.Screen) { clears = s.Clears })
	_ = c.send(wire.Reset)
	return c.waitFor(ctx, c.Profile().Hardware.Waits.Handshake.Clear, func() bool { return c.screen.Clears != clears })
}

// Redraw asks for a full redraw, and handshakes again if none comes. It
// returns once the screen is drawn again: the M8 clears it about 0.1 s
// before the first character, and a blank screen reads as no view.
func (c *Conn) Redraw(ctx context.Context) error {
	ok, err := c.askRedraw(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return c.Handshake(ctx)
	}
	hw := c.Profile().Hardware.Waits.Handshake
	if _, err := c.waitFor(ctx, hw.Drawn, func() bool { return c.screen.CharCount() >= hw.DrawnChars }); err != nil {
		return err
	}
	_, err = c.WaitSettled(ctx, hw.Settle.Quiet, hw.Settle.Limit)
	return err
}

// Info is the M8's SystemInfo, waiting up to timeout for it.
func (c *Conn) Info(ctx context.Context, timeout time.Duration) (*wire.SystemInfo, error) {
	if _, err := c.waitFor(ctx, timeout, func() bool { return c.screen.Info != nil }); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.screen.Info, nil
}

// SetUnverified allows, or forbids, EDIT on a profile that was never
// measured.
func (c *Conn) SetUnverified(allow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.unverified = allow
}

// Unverified tells whether EDIT is allowed on a profile that was never
// measured.
func (c *Conn) Unverified() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unverified
}

// releaseAll lets go of every button, omm8's (those held by a 'chord~'
// included) and the player's, and forgets them, so what is recorded as
// down matches what the M8 was last sent. A keyjazz note still on (m8c
// gone with a key down) is stopped too, with the keyjazz cure.
func (c *Conn) releaseAll() {
	c.mu.Lock()
	c.held = 0
	c.mu.Unlock()
	c.buttonsMu.Lock()
	c.ownButtons, c.playerButtons = 0, 0
	_ = c.send(wire.Controller(0))
	c.buttonsMu.Unlock()
	c.StopKeyjazz()
}

// SetKeyjazzCure sets what ends a keyjazz note that rings on after its
// note off (md/protocol-notes.md): a MIDI note off of note, which the
// owner of the M8's MIDI sends. StopKeyjazz calls it, and so do a
// handshake and Close for a note left on. nil: nothing does.
func (c *Conn) SetKeyjazzCure(cure func(note uint8)) {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	c.keyjazzCure = cure
}

// StopKeyjazz stops a keyjazz note that may be on, one a player left held:
// the keyjazz note off, then the keyjazz cure. It sends nothing when no
// note is on.
func (c *Conn) StopKeyjazz() {
	c.sendMu.Lock()
	on, note, cure := c.keyjazzOn, c.keyjazzNote, c.keyjazzCure
	if on {
		c.keyjazzOn = false
		_ = c.sendLocked(wire.KeyjazzOff())
	}
	c.sendMu.Unlock()
	if on && cure != nil { // outside the locks: it sends on another device
		cure(note)
	}
}

// RedrawWhenIdle is Redraw for the other side of the bridge (m8c), which
// doesn't take turns: it waits up to timeout for omm8's action under way
// to end, since a full redraw in the middle of one would read as the
// screen changing under it, and a handshake would let go of its buttons.
func (c *Conn) RedrawWhenIdle(ctx context.Context, timeout time.Duration) error {
	if _, err := c.waitFor(ctx, timeout, func() bool { return c.acting == 0 }); err != nil {
		return err
	}
	return c.Redraw(ctx)
}
