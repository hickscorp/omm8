package bridge

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// TestM8cThroughPTY plays m8c on the pty: its handshake gets the M8's
// SystemInfo and screen, its buttons reach the M8 as the player's, and its
// disconnect leaves omm8 connected.
func TestM8cThroughPTY(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m8 := vm8.New(profile.Fallback())
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	p := conn.Profile()
	m := model.New(&p.Firmware.Layout)

	pty, err := OpenPTY()
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	defer pty.Close()
	done := make(chan error, 1)
	go func() { done <- (&Bridge{Conn: conn, Model: m}).Run(ctx, pty) }()

	// m8c opens the device.
	fd, err := unix.Open(pty.Path, unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := Raw(fd); err != nil {
		t.Fatal(err)
	}
	m8c := os.NewFile(uintptr(fd), pty.Path)
	defer m8c.Close()

	var dec wire.SLIPDecoder
	var parser wire.Parser
	got := map[string]int{}
	var info *wire.SystemInfo
	read := func(until func() bool) {
		t.Helper()
		buf := make([]byte, 4096)
		m8c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for !until() {
			n, err := m8c.Read(buf)
			if err != nil {
				t.Fatalf("m8c read: %v (got %v)", err, got)
			}
			for _, raw := range dec.Feed(buf[:n]) {
				switch pk := parser.Parse(raw).(type) {
				case wire.SystemInfo:
					info = &pk
					got["info"]++
				case wire.DrawChar:
					got["chars"]++
				case wire.DrawRect:
					got["rects"]++
				}
			}
		}
	}

	m8c.Write([]byte{'E'})
	read(func() bool { return info != nil && got["chars"] > 100 })
	if info.Hardware != 3 || info.Firmware != (wire.Version{Major: 6, Minor: 6, Patch: 5}) {
		t.Fatalf("info %+v", info)
	}

	chars := got["chars"]
	m8c.Write([]byte{'C', byte(wire.Down)})
	m8c.Write([]byte{'C', 0})
	read(func() bool { return got["chars"] > chars })
	time.Sleep(50 * time.Millisecond)
	if !strings.Contains(m8.Text(), "SONG") || conn.State().PlayerPresses != 2 {
		t.Fatalf("player presses %d", conn.State().PlayerPresses)
	}
	if _, what := m.UserActive(); what != "pressed down" {
		t.Fatalf("user activity %q", what)
	}
	m8c.Write([]byte{'C', byte(wire.Down)}) // held when m8c leaves
	m8c.Write([]byte{'K', 60, 100})         // keyjazz is the player playing too
	m8c.Write([]byte{'K', 0xFF})            // m8c 2.x's note off: two bytes
	time.Sleep(100 * time.Millisecond)
	if _, what := m.UserActive(); what != "played note 60 (keyjazz)" {
		t.Fatalf("user activity after keyjazz %q", what)
	}

	m8c.Write([]byte{'D'})
	time.Sleep(100 * time.Millisecond)
	if err := conn.Err(); err != nil {
		t.Fatalf("m8c's D ended omm8's connection: %v", err)
	}
	if held := conn.PlayerHeld(); held != 0 {
		t.Fatalf("after m8c's D the player still holds %s", held)
	}

	// A three-byte note off (omm8's own) loses nothing either.
	m8c.Write([]byte{'K', 60, 100})
	m8c.Write([]byte{'K', 0xFF, 0})
	m8c.Write([]byte{'C', byte(wire.Down)})
	time.Sleep(100 * time.Millisecond)
	if held := conn.PlayerHeld(); held != wire.Down {
		t.Fatalf("after a three-byte note off the player holds %s, want down", held)
	}
	m8c.Write([]byte{'C', 0})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("bridge: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the bridge did not stop")
	}
}

// spyM8 is the virtual M8, keeping every message omm8 sent it.
type spyM8 struct {
	*vm8.M8
	mu   sync.Mutex
	msgs [][]byte
}

// Write keeps the message, then gives it to the virtual M8.
func (s *spyM8) Write(b []byte) (int, error) {
	s.mu.Lock()
	s.msgs = append(s.msgs, append([]byte(nil), b...))
	s.mu.Unlock()
	return s.M8.Write(b)
}

// last is the last message sent that starts with first, or nil.
func (s *spyM8) last(first byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.msgs) - 1; i >= 0; i-- {
		if s.msgs[i][0] == first {
			return s.msgs[i]
		}
	}
	return nil
}

// syncLog is a Logf for tests, safe from several goroutines.
type syncLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *syncLog) logf(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, a...))
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// TestM8cDies: m8c killed with a button and a keyjazz note down, without
// its D, leaves neither held; the next m8c is served.
func TestM8cDies(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m8 := &spyM8{M8: vm8.New(profile.Fallback())}
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	pty, err := OpenPTY()
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	defer pty.Close()
	var log syncLog
	cured := make(chan uint8, 4)
	conn.SetKeyjazzCure(func(note uint8) { cured <- note }) // the server's MIDI note off
	go (&Bridge{Conn: conn, Logf: log.logf}).Run(ctx, pty)

	open := func() *os.File {
		t.Helper()
		fd, err := unix.Open(pty.Path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		return os.NewFile(uintptr(fd), pty.Path)
	}
	m8c := open()
	m8c.Write([]byte{'C', byte(wire.Down)})
	m8c.Write([]byte{'K', 60, 100})
	time.Sleep(200 * time.Millisecond)
	if conn.PlayerHeld() != wire.Down || !bytes.Equal(m8.last('K'), []byte{'K', 60, 100}) {
		t.Fatalf("m8c's down and note did not reach the M8: held %s, last K % x", conn.PlayerHeld(), m8.last('K'))
	}
	m8c.Close() // killed: no D
	time.Sleep(500 * time.Millisecond)
	if held := conn.PlayerHeld(); held != 0 {
		t.Fatalf("m8c died holding %s: still held\n%s", held, &log)
	}
	if k := m8.last('K'); !bytes.Equal(k, wire.KeyjazzOff()) {
		t.Fatalf("m8c died with a note on: last keyjazz % x\n%s", k, &log)
	}
	select {
	case n := <-cured:
		if n != 60 {
			t.Fatalf("cured note %d, want 60", n)
		}
	default:
		t.Fatalf("m8c died with a note on: no keyjazz cure (it may ring on)\n%s", &log)
	}

	// The next m8c gets the handshake's answer.
	m8c = open()
	defer m8c.Close()
	m8c.Write([]byte{'E'})
	m8c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := m8c.Read(make([]byte, 4096)); err != nil {
		t.Fatalf("the next m8c got no answer: %v\n%s", err, &log)
	}
}

// TestRunTwice checks that a second Run on the same pty (after a
// reconnect) is the only reader: the first one's goroutine has ended, so it
// can't swallow m8c's bytes.
func TestRunTwice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m8 := vm8.New(profile.Fallback())
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	pty, err := OpenPTY()
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	defer pty.Close()

	first, stopFirst := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- (&Bridge{Conn: conn}).Run(first, pty) }()
	time.Sleep(100 * time.Millisecond)
	stopFirst()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the first Run did not stop")
	}

	go (&Bridge{Conn: conn}).Run(ctx, pty)
	fd, err := unix.Open(pty.Path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0) // non-blocking: the read deadline below works
	if err != nil {
		t.Fatal(err)
	}
	if err := Raw(fd); err != nil {
		t.Fatal(err)
	}
	m8c := os.NewFile(uintptr(fd), pty.Path)
	defer m8c.Close()
	m8c.Write([]byte{'E'})
	m8c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 4096)
	if _, err := m8c.Read(buf); err != nil {
		t.Fatalf("the second Run did not answer: %v", err)
	}
}

// TestNoM8c checks that Run, with no m8c reading the PTY, still stops when
// asked: once the PTY's buffer is full, a write of the display would block
// for good, and the bridge would miss a lost M8 or its end.
func TestNoM8c(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m8 := vm8.New(profile.Fallback())
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	pty, err := OpenPTY()
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	defer pty.Close()

	run, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	var log syncLog
	go func() { done <- (&Bridge{Conn: conn, Logf: log.logf}).Run(run, pty) }()
	for !strings.Contains(log.String(), "dropping") { // until the PTY is full
		if err := conn.Redraw(ctx); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop: a write to the PTY is blocked")
	}
}

// mixM8 is the virtual M8 with bytes of the test's own mixed into what it
// sends, such as a frame cut by a read; it holds the R it is sent until
// the test lets it through.
type mixM8 struct {
	*vm8.M8
	in   chan []byte
	gate chan struct{} // closed: R goes through
}

func newMix(m *vm8.M8) *mixM8 {
	x := &mixM8{M8: m, in: make(chan []byte, 64), gate: make(chan struct{})}
	close(x.gate)
	go func() {
		defer close(x.in)
		for {
			buf := make([]byte, 1<<16)
			n, err := m.Read(buf)
			if err != nil {
				return
			}
			x.in <- buf[:n]
		}
	}()
	return x
}

func (x *mixM8) Read(b []byte) (int, error) {
	d, ok := <-x.in
	if !ok {
		return 0, io.EOF
	}
	return copy(b, d), nil
}

func (x *mixM8) Write(b []byte) (int, error) {
	if bytes.Equal(b, wire.Reset) {
		<-x.gate
	}
	return x.M8.Write(b)
}

// fakeM8c is m8c on a port without deadlines: it sends what the test gives
// it and keeps what the bridge writes.
type fakeM8c struct {
	out  chan []byte
	mu   sync.Mutex
	took []byte
}

func (f *fakeM8c) Read(b []byte) (int, error) { return copy(b, <-f.out), nil }

func (f *fakeM8c) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.took = append(f.took, b...)
	return len(b), nil
}

func (f *fakeM8c) written() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.took...)
}

// TestReplyAfterCutFrame: the answer to m8c's handshake, given while the
// display stream is inside a frame (a read from the M8 ended there, the
// rest comes with the next), still reads as SystemInfo.
func TestReplyAfterCutFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m8 := newMix(vm8.New(profile.Fallback()))
	conn, err := device.New(m8, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	m8.gate = make(chan struct{}) // the redraw for m8c waits: the M8 sends nothing more
	defer close(m8.gate)
	m8c := &fakeM8c{out: make(chan []byte, 4)}
	go (&Bridge{Conn: conn}).Run(ctx, m8c)
	time.Sleep(50 * time.Millisecond) // subscribed
	// A character frame, as two reads.
	cut, rest := []byte{0xFD, 'A', 0, 0}, []byte{0, 0, 0xFF, 0xFF, 0xFF, 0, 0, 0, 0xC0}
	wait := func(what string, done func([]byte) bool) {
		t.Helper()
		for !done(m8c.written()) {
			if ctx.Err() != nil {
				t.Fatalf("%s never reached m8c", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	m8.in <- cut
	wait("the frame's start", func(w []byte) bool { return bytes.HasSuffix(w, cut) })
	m8c.out <- []byte{'E'}
	wait("the reply", func(w []byte) bool { return !bytes.HasSuffix(w, cut) })
	m8.in <- rest
	wait("the frame's end", func(w []byte) bool { return bytes.HasSuffix(w, rest) })

	var dec wire.SLIPDecoder
	var parser wire.Parser
	for _, raw := range dec.Feed(m8c.written()) {
		if _, ok := parser.Parse(raw).(wire.SystemInfo); ok {
			return
		}
	}
	t.Fatalf("no SystemInfo: m8c read % x", m8c.written())
}
