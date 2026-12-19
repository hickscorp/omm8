package device

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"omm8/internal/wire"
)

// fakeM8 answers like an M8: SystemInfo for E, a clear and a screen for R.
// It keeps the button states it receives.
type fakeM8 struct {
	mu      sync.Mutex
	out     chan []byte
	buttons []wire.Buttons
	closed  chan struct{}
	once    sync.Once
	ignoreR int // R messages to ignore, as a busy M8 might
}

func newFake() *fakeM8 {
	return &fakeM8{out: make(chan []byte, 64), closed: make(chan struct{})}
}

func (f *fakeM8) Name() string { return "fake M8" }

func (f *fakeM8) Read(b []byte) (int, error) {
	select {
	case d := <-f.out:
		return copy(b, d), nil
	case <-f.closed:
		return 0, io.EOF
	}
}

func slip(packets ...[]byte) []byte {
	var out []byte
	for _, p := range packets {
		out = append(out, wire.SLIPEncode(p)...)
	}
	return out
}

func char(ch byte, col, row int) []byte {
	b := []byte{0xFD, ch}
	b = binary.LittleEndian.AppendUint16(b, uint16(col*12))
	b = binary.LittleEndian.AppendUint16(b, uint16(row*14))
	return append(b, 255, 255, 255, 0, 0, 0)
}

func screenPackets() [][]byte {
	clear := []byte{0xFE, 0, 0, 0, 0}
	clear = binary.LittleEndian.AppendUint16(clear, 480)
	clear = binary.LittleEndian.AppendUint16(clear, 320)
	clear = append(clear, 0, 0, 0)
	ps := [][]byte{clear}
	for row := 6; row < 22; row++ {
		for i, ch := range []byte(" --  --  --") {
			ps = append(ps, char(ch, 3+i, row))
		}
	}
	for i, ch := range []byte("SONG") {
		ps = append(ps, char(ch, 1+i, 3))
	}
	return ps
}

func (f *fakeM8) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case bytes.Equal(b, wire.Enable):
		f.out <- slip([]byte{0xFF, 3, 6, 6, 5, 1})
	case bytes.Equal(b, wire.Reset):
		if f.ignoreR > 0 {
			f.ignoreR--
			break
		}
		f.out <- slip(screenPackets()...)
	case len(b) == 2 && b[0] == 'C':
		f.buttons = append(f.buttons, wire.Buttons(b[1]))
	}
	return len(b), nil
}

func (f *fakeM8) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fakeM8) sent() []wire.Buttons {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]wire.Buttons(nil), f.buttons...)
}

func connect(t *testing.T, f *fakeM8) *Conn {
	t.Helper()
	c, err := New(f, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Handshake(ctx); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHandshake(t *testing.T) {
	c := connect(t, newFake())
	if !strings.Contains(c.Render(), " 3  SONG") {
		t.Fatalf("screen:\n%s", c.Render())
	}
	p := c.Profile()
	if p.Hardware.Name != "M8 Model:02" || !p.Verified() {
		t.Fatalf("profile %s %v", p, p.Notes)
	}
}

func TestHandshakeRetries(t *testing.T) {
	f := newFake()
	f.ignoreR = 1
	connect(t, f)
}

func TestPressOrder(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	ctx := context.Background()
	toks, err := ParseSequence("down edit+right*2 edit+down~ up")
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range toks {
		if err := c.PressToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	E, R, D, U := wire.Edit, wire.Right, wire.Down, wire.Up
	want := []wire.Buttons{
		0,    // the handshake lets go of anything an earlier session held
		D, 0, // down
		E, E | R, E, E | R, E, 0, // edit+right*2: EDIT held between taps
		E, E | D, E, // edit+down~: EDIT stays down
		E, E | U, E, 0, // up, with EDIT still held, then all released
	}
	got := f.sent()
	if len(got) != len(want) {
		t.Fatalf("sent %v\nwant %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sent %v\nwant %v", got, want)
		}
	}
}

func TestParseSequence(t *testing.T) {
	if _, err := ParseSequence("down*x"); err == nil {
		t.Error("bad count accepted")
	}
	if _, err := ParseSequence("jump"); err == nil {
		t.Error("bad button accepted")
	}
}

func TestConnectionLost(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	f.Close()
	ctx := context.Background()
	if _, err := c.WaitSettled(ctx, time.Second, 2*time.Second); err == nil {
		t.Fatal("no error after the M8 went away")
	}
}
