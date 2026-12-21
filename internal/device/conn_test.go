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

	"omm8/internal/raster"
	"omm8/internal/wire"
)

// fakeM8 answers like an M8: SystemInfo for E, a clear and a screen for R.
// It keeps the button states it receives.
type fakeM8 struct {
	mu        sync.Mutex
	out       chan []byte
	buttons   []wire.Buttons
	closed    chan struct{}
	once      sync.Once
	ignoreR   int                // R messages to ignore, as a busy M8 might
	onButtons func(wire.Buttons) // called with each button state, if set (f.mu held)
}

// newFake is a fake M8 that has sent nothing yet.
func newFake() *fakeM8 {
	return &fakeM8{out: make(chan []byte, 64), closed: make(chan struct{})}
}

// Name is the port's name.
func (f *fakeM8) Name() string { return "fake M8" }

// Read returns the next chunk the fake sends, or io.EOF once closed.
func (f *fakeM8) Read(b []byte) (int, error) {
	select {
	case d := <-f.out:
		return copy(b, d), nil
	case <-f.closed:
		return 0, io.EOF
	}
}

// slip frames packets as the M8 sends them.
func slip(packets ...[]byte) []byte {
	var out []byte
	for _, p := range packets {
		out = append(out, wire.SLIPEncode(p)...)
	}
	return out
}

// char is a draw-character packet at a cell of the large font.
func char(ch byte, col, row int) []byte {
	b := []byte{0xFD, ch}
	b = binary.LittleEndian.AppendUint16(b, uint16(col*12))
	b = binary.LittleEndian.AppendUint16(b, uint16(row*14))
	return append(b, 255, 255, 255, 0, 0, 0)
}

// screenPackets are a full redraw: a clear, a song grid and its title.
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

// Write answers E and R, and keeps button states.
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
		if f.onButtons != nil {
			f.onButtons(wire.Buttons(b[1]))
		}
	}
	return len(b), nil
}

// Close ends the fake's stream, as an M8 unplugged.
func (f *fakeM8) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

// sent is the button states received so far.
func (f *fakeM8) sent() []wire.Buttons {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]wire.Buttons(nil), f.buttons...)
}

// connect opens a connection to f and handshakes; the test closes it.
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

// The handshake gets a full screen and the Model:02's profile.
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

// An M8 that misses an R gets the handshake again.
func TestHandshakeRetries(t *testing.T) {
	f := newFake()
	f.ignoreR = 1
	connect(t, f)
}

// Chords go out as a hand presses them: modifiers first and last.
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

// Bad counts and unknown buttons are refused.
func TestParseSequence(t *testing.T) {
	if _, err := ParseSequence("down*x"); err == nil {
		t.Error("bad count accepted")
	}
	if _, err := ParseSequence("jump"); err == nil {
		t.Error("bad button accepted")
	}
}

// Waits fail once the M8 goes away.
func TestConnectionLost(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	f.Close()
	ctx := context.Background()
	if _, err := c.WaitSettled(ctx, time.Second, 2*time.Second); err == nil {
		t.Fatal("no error after the M8 went away")
	}
}

// A cancelled tap with EDIT held by 'edit~' lifts the arrow it was holding
// but keeps EDIT down, for Release to let go of.
func TestHeldTapCancelled(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	if err := c.Hold(context.Background(), wire.Edit, 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.mu.Lock()
	f.onButtons = func(b wire.Buttons) {
		if b&wire.Up != 0 {
			cancel() // in the middle of the arrow's hold
		}
	}
	f.mu.Unlock()
	if err := c.Hold(ctx, wire.Up, 3); err == nil {
		t.Fatal("no error from a cancelled tap")
	}
	got := f.sent()
	if last := got[len(got)-1]; last != wire.Edit {
		t.Fatalf("left %s down, want edit: %v", last, got)
	}
	if c.Held() != wire.Edit {
		t.Fatalf("held %s", c.Held())
	}
}

// Waiting for text to settle fails, rather than reporting a settled
// screen, when the M8 goes away meanwhile.
func TestWaitTextUpdateConnectionLost(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	since := c.State().Chars
	f.out <- slip(char('X', 1, 3))
	go func() {
		time.Sleep(20 * time.Millisecond)
		f.Close()
	}()
	ok, err := c.WaitTextUpdate(context.Background(), since, time.Second, time.Second, 2*time.Second)
	if ok || err == nil {
		t.Fatalf("settled %v, error %v", ok, err)
	}
}

// colored is a draw-character packet at a cell of the large font, in fg
// on black.
func colored(ch byte, col, row int, fg wire.Color) []byte {
	b := char(ch, col, row)
	b[6], b[7], b[8] = fg.R, fg.G, fg.B
	return b
}

// A character drawn again as it was, or flipped back at once to what it
// showed before (an animation), is no change for the clocks: the
// phrase view redraws its cursor row marker every frame, and during
// playback flips its colour twice a frame.
func TestRedrawsAreNoChange(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	red := wire.Color{R: 255}
	sentinel := 0
	// counted sends packets and a new character after them, and is how
	// many of the packets the clocks counted.
	counted := func(packets ...[]byte) int {
		t.Helper()
		since := c.State().Chars
		sentinel++
		f.out <- slip(append(packets, char('0'+byte(sentinel), 30, sentinel))...)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if ok, err := c.waitFor(ctx, time.Second, func() bool { return c.state.Chars != since }); !ok || err != nil {
			t.Fatalf("the sentinel never came: %v", err)
		}
		return c.State().Chars - since - 1
	}
	if n := counted(char('S', 1, 3)); n != 0 {
		t.Errorf("the same character again counted %d", n)
	}
	if n := counted(colored('S', 1, 3, red), char('S', 1, 3)); n != 1 {
		t.Errorf("a flip and its flip back at once counted %d, want 1", n)
	}
	time.Sleep(60 * time.Millisecond)
	if n := counted(colored('S', 1, 3, red)); n != 1 {
		t.Errorf("a change long after counted %d, want 1", n)
	}
}

// The M8 gets the union of omm8's and the player's buttons: neither lets go
// of what the other holds, and a handshake lets go of both.
func TestButtonsUnion(t *testing.T) {
	f := newFake()
	c := connect(t, f)
	last := func() wire.Buttons {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.buttons[len(f.buttons)-1]
	}
	c.SetButtons(wire.Edit)
	c.SetPlayerButtons(wire.Shift)
	if b := last(); b != wire.Shift|wire.Edit {
		t.Fatalf("the player's SHIFT: sent %s", b)
	}
	c.SetPlayerButtons(0)
	if b := last(); b != wire.Edit {
		t.Fatalf("the player let go: sent %s, want omm8's EDIT still down", b)
	}
	if c.PlayerHeld() != 0 {
		t.Fatalf("player holds %s", c.PlayerHeld())
	}
	c.SetPlayerButtons(wire.Down)
	if err := c.Handshake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b := last(); b != 0 || c.PlayerHeld() != 0 {
		t.Fatalf("after a handshake: sent %s, player holds %s", b, c.PlayerHeld())
	}
}

// A redraw m8c asks for waits for omm8's action under way to end.
func TestRedrawWhenIdle(t *testing.T) {
	c := connect(t, newFake())
	clears := func() (n int) {
		c.WithScreen(func(s *raster.Screen) { n = s.Clears })
		return n
	}
	before := clears()
	end := c.BeginAction()
	done := make(chan error, 1)
	go func() { done <- c.RedrawWhenIdle(context.Background(), 5*time.Second) }()
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("redrew during an action: %v", err)
	default:
	}
	if clears() != before {
		t.Fatal("the screen was cleared during an action")
	}
	end()
	select {
	case err := <-done:
		if err != nil || clears() == before {
			t.Fatalf("after the action: %v, clears %d", err, clears())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no redraw after the action ended")
	}
}
