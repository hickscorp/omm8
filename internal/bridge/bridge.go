// Package bridge lets m8c share the M8 with omm8. A headless M8 has no
// buttons and no screen, and m8c wants the serial port to itself: omm8
// holds the port and gives m8c a pseudo-terminal that behaves like it.
//
// The display stream is copied to m8c. m8c's buttons and keyjazz come back
// through omm8, which records them as the player's. omm8 answers m8c's
// own handshake (E, R, D) itself, so m8c can't end omm8's session.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/wire"
)

// Bridge serves one connection to a program on the other end of port.
type Bridge struct {
	Conn  *device.Conn
	Model *model.Model // may be nil
	// Logf reports what happens; may be nil.
	Logf func(format string, a ...any)
	// Redraw redraws the screen for the other side in omm8's turn (the
	// server's), so nothing reads the screen while the redraw blanks it.
	// nil: Conn.RedrawWhenIdle, which waits for omm8's action under way
	// but takes no turn.
	Redraw func(ctx context.Context) error

	// pressed is set while the other side holds buttons. Atomic: when the
	// port has no read deadlines, Run lets go while serve may still run.
	pressed atomic.Bool
	// playing is set while the other side's keyjazz note is on.
	playing atomic.Bool
}

// logf reports through Logf, if set.
func (b *Bridge) logf(format string, a ...any) {
	if b.Logf != nil {
		b.Logf(format, a...)
	}
}

// Run copies the display stream to port and handles what comes back,
// until ctx ends or either side fails.
//
// When port supports read deadlines (the PTY does), Run also waits for its
// reading goroutine to end, so a later Run on the same port (after a
// reconnect) is the only reader and no bytes are lost to an old one.
func (b *Bridge) Run(ctx context.Context, port io.ReadWriter) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, stop := b.Conn.Subscribe()
	defer stop()

	errs := make(chan error, 2)
	replies := make(chan []byte) // serve's, written by copyDisplay
	go func() { errs <- b.copyDisplay(ctx, stream, replies, port) }()
	served := make(chan struct{})
	go func() {
		defer close(served)
		errs <- b.serve(ctx, port, replies)
	}()

	err := <-errs
	cancel()
	b.waitForServe(port, served)
	b.letGo() // m8c gone or failed: nothing stays held
	return err
}

// writeWait is how long a write of the display may wait for m8c to read
// it. Past it the bytes are dropped: with no m8c (the PTY's buffer full) or
// one not reading, a blocked write would keep the bridge from noticing a
// lost M8, or its end.
const writeWait = 500 * time.Millisecond

// replyWait is how long the answer to m8c's handshake may wait for m8c to
// read it: m8c reads what the PTY holds from before it came first.
const replyWait = 2 * time.Second

// slipEnd ends a SLIP frame (wire). It never shows inside one.
const slipEnd = 0xC0

// copyDisplay writes the M8's display stream to port, and the replies serve
// gives it: one writer, so a reply never lands inside a display frame. It
// also notices a lost M8 connection, so the caller can reconnect. On a port
// with write deadlines (the PTY), what m8c doesn't read within writeWait is
// dropped: SLIP resyncs at the next frame, and m8c asks for a redraw when
// it starts.
func (b *Bridge) copyDisplay(ctx context.Context, stream <-chan []byte, replies <-chan []byte, port io.Writer) error {
	check := time.NewTicker(time.Second)
	defer check.Stop()
	dl, _ := port.(interface{ SetWriteDeadline(time.Time) error })
	if dl != nil {
		// Stopping ends a write waiting for m8c at once. The deadline is
		// the port's: cleared on return, or the next Run's writes on the
		// same PTY would fail. The lock keeps a late stop from setting it
		// again after that.
		var mu sync.Mutex
		done := false
		stop := context.AfterFunc(ctx, func() {
			mu.Lock()
			defer mu.Unlock()
			if !done {
				dl.SetWriteDeadline(time.Now())
			}
		})
		defer func() {
			stop()
			mu.Lock()
			defer mu.Unlock()
			done = true
			dl.SetWriteDeadline(time.Time{})
		}()
	}
	// ended: the last byte written ends a frame. Unknown at first: the PTY
	// may hold the cut frame of an earlier Run.
	ended := false
	// write writes data, waiting at most wait for m8c to read it; it
	// tells whether the wait passed.
	write := func(data []byte, wait time.Duration) (late bool, err error) {
		if dl != nil {
			dl.SetWriteDeadline(time.Now().Add(wait))
		}
		n, err := port.Write(data)
		if dl != nil {
			dl.SetWriteDeadline(time.Time{})
		}
		if n > 0 {
			ended = data[n-1] == slipEnd
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return true, nil
		}
		return false, err
	}
	dropping := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-check.C:
			if err := b.Conn.Err(); err != nil {
				return err
			}
		case reply := <-replies:
			if ctx.Err() != nil {
				return nil
			}
			if !ended {
				// A dropped write, or a read from the M8 that ended inside
				// a frame, left one open: end it, or m8c would take the
				// reply for the rest of it.
				reply = append([]byte{slipEnd}, reply...)
			}
			late, err := write(reply, replyWait)
			if err != nil {
				return err
			}
			if late {
				b.logf("bridge: m8c did not read the answer to its handshake")
			}
		case data, ok := <-stream:
			// select picks at random among ready cases: with frames
			// queued, it could write several more, each waiting
			// writeWait, before it sees ctx is done.
			if !ok || ctx.Err() != nil {
				return nil
			}
			late, err := write(data, writeWait)
			switch {
			case err != nil:
				return err
			case late:
				if !dropping {
					b.logf("bridge: m8c is not reading the display: dropping it until it does")
					dropping = true
				}
			default:
				dropping = false
			}
		}
	}
}

// waitForServe unblocks serve's pending read and waits until it returns.
// A port without read deadlines can't be unblocked: then it is left alone.
func (b *Bridge) waitForServe(port io.ReadWriter, served <-chan struct{}) {
	d, ok := port.(interface{ SetReadDeadline(time.Time) error })
	if !ok {
		return
	}
	d.SetReadDeadline(time.Now()) // a read in progress fails at once
	select {
	case <-served:
	case <-time.After(time.Second):
		b.logf("bridge: the reading goroutine did not stop")
	}
	d.SetReadDeadline(time.Time{}) // the next Run reads again
}

// serve reads the other program's messages.
func (b *Bridge) serve(ctx context.Context, port io.Reader, replies chan<- []byte) error {
	buf := make([]byte, 4096)
	var pending []byte
	afterOff := false // the last message was a two-byte keyjazz off
	open := false     // a program has written to the PTY since it was last closed
	for ctx.Err() == nil {
		n, err := port.Read(buf)
		pending = append(pending, buf[:n]...)
		for len(pending) > 0 {
			if afterOff && pending[0] == 0 {
				// The velocity of a three-byte keyjazz off (omm8's own):
				// part of the off, not a message.
				afterOff = false
				pending = pending[1:]
				continue
			}
			size := messageSize(pending)
			if size == 0 { // unknown: skip a byte
				b.logf("bridge: unknown message byte %#x", pending[0])
				afterOff = false
				pending = pending[1:]
				continue
			}
			if len(pending) < size {
				break
			}
			if herr := b.handle(ctx, replies, pending[:size]); herr != nil {
				return herr
			}
			afterOff = size == 2 && pending[0] == 'K'
			pending = pending[size:]
		}
		if n > 0 {
			open = true
		}
		if err != nil {
			if errors.Is(err, os.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			if !errors.Is(err, syscall.EIO) {
				return err
			}
			// No program has the PTY open: m8c quit, or died without its D,
			// maybe with a key down. Let go, and wait for the next one.
			if open {
				b.logf("bridge: the other side closed the device")
				open = false
			}
			b.letGo()
			pending, afterOff = nil, false
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(closedPoll):
			}
		}
	}
	return nil
}

// closedPoll is how often serve looks again for a program on the PTY
// while none has it open.
const closedPoll = 100 * time.Millisecond

// messageSize is the length of the message pending starts with, 0 if it is
// not one omm8 knows, or more than len(pending) when its end has not come.
// A keyjazz off is two bytes, K FF, as m8c 2.x sends it: waiting for a
// velocity would take the next message's first byte for it.
func messageSize(pending []byte) int {
	switch pending[0] {
	case 'E', 'R', 'D':
		return 1
	case 'C':
		return 2
	case 'K':
		if len(pending) < 2 {
			return 2 // the note tells the size
		}
		if pending[1] == 0xFF {
			return 2
		}
		return 3
	}
	return 0
}

// handle acts on one complete message from the other side.
func (b *Bridge) handle(ctx context.Context, replies chan<- []byte, msg []byte) error {
	switch msg[0] {
	case 'E': // m8c's handshake: answer with the M8's SystemInfo, then the screen
		b.letGo() // a new session: what an earlier one held is not held now
		info, err := b.Conn.Info(ctx, 0)
		if err != nil {
			return err
		}
		if info != nil {
			p := []byte{0xFF, info.Hardware, info.Firmware.Major, info.Firmware.Minor, info.Firmware.Patch, info.Font}
			select { // copyDisplay writes it, between two display writes
			case replies <- wire.SLIPEncode(p):
			case <-ctx.Done():
				return nil
			}
		}
		b.logf("bridge: the other side connected")
		b.redraw(ctx)
	case 'R':
		b.redraw(ctx)
	case 'D': // m8c leaving: omm8 keeps the M8
		b.logf("bridge: the other side disconnected")
		b.letGo()
	case 'C':
		bs := wire.Buttons(msg[1])
		if err := b.Conn.SetPlayerButtons(bs); err != nil {
			return err
		}
		b.pressed.Store(bs != 0)
		if bs != 0 && b.Model != nil {
			b.Model.PlayerPressed("pressed " + bs.String())
		}
	case 'K':
		if msg[1] == 0xFF {
			b.playing.Store(false)
			return b.Conn.KeyjazzOff()
		}
		// The player is playing: writes wait, as for their button presses.
		if b.Model != nil {
			b.Model.PlayerPressed(fmt.Sprintf("played note %d (keyjazz)", msg[1]))
		}
		if err := b.Conn.Keyjazz(msg[1], msg[2]); err != nil {
			return err
		}
		b.playing.Store(true)
	}
	return nil
}

// letGo releases the buttons, and stops the keyjazz note, the other side
// left held.
func (b *Bridge) letGo() {
	if b.pressed.Swap(false) {
		b.Conn.SetPlayerButtons(0)
		b.logf("bridge: let go of the buttons the other side held")
	}
	if b.playing.Swap(false) {
		b.Conn.StopKeyjazz() // and its cure: the note may ring on
		b.logf("bridge: stopped the keyjazz note the other side held")
	}
}

// redrawWait bounds how long a redraw m8c asks for waits for omm8's
// action under way: omm8's longest writes take seconds, not minutes.
const redrawWait = 30 * time.Second

// redraw asks the M8 for a full redraw for the other side, once omm8's
// action under way has ended, without holding up the other side's
// buttons meanwhile.
func (b *Bridge) redraw(ctx context.Context) {
	go func() {
		var err error
		if b.Redraw != nil {
			ctx, cancel := context.WithTimeout(ctx, redrawWait)
			defer cancel()
			err = b.Redraw(ctx)
		} else {
			err = b.Conn.RedrawWhenIdle(ctx, redrawWait)
		}
		if err != nil && ctx.Err() == nil {
			b.logf("bridge: redraw for the other side: %v", err)
		}
	}()
}
