package device

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"omm8/internal/wire"
)

// SetButtons sends a button state: omm8's own press. The M8 gets it with
// the buttons the player holds, so a state that puts a button down while
// the player holds one is not sent: it is a *PlayerHeldError. Letting go
// always passes.
func (c *Conn) SetButtons(b wire.Buttons) error {
	c.buttonsMu.Lock()
	defer c.buttonsMu.Unlock()
	if b&^c.ownButtons != 0 && c.playerButtons != 0 {
		return &PlayerHeldError{Held: c.playerButtons, Press: b}
	}
	c.mu.Lock()
	c.state.LastPress = time.Now()
	c.mu.Unlock()
	c.ownButtons = b
	return c.send(wire.Controller(b | c.playerButtons))
}

// PlayerHeldError is a press omm8 did not send because the player holds
// buttons on the M8: the M8 would have read both hands as one chord (the
// player's EDIT and omm8's DOWN as EDIT+DOWN, which changes a value).
type PlayerHeldError struct {
	Held  wire.Buttons // the player's
	Press wire.Buttons // omm8's, not sent
}

// Error says what was not pressed, and what to do.
func (e *PlayerHeldError) Error() string {
	return fmt.Sprintf("the user is holding %s on the M8, and omm8's %s would have combined with it: "+
		"omm8 stopped pressing. Retry once they let go", e.Held, e.Press)
}

// SetPlayerButtons sends the player's button state, from the bridge or the
// web UI, with the buttons omm8 holds: the screen changes it causes are
// the player's, not omm8's. It wakes the waiters, so the layers above see
// the player's press at once.
func (c *Conn) SetPlayerButtons(b wire.Buttons) error {
	c.mu.Lock()
	c.state.LastPlayerPress = time.Now()
	c.state.PlayerPresses++
	c.notify()
	c.mu.Unlock()
	c.buttonsMu.Lock()
	defer c.buttonsMu.Unlock()
	c.playerButtons = b
	return c.send(wire.Controller(c.ownButtons | b))
}

// PlayerHeld is the buttons the player holds down now.
func (c *Conn) PlayerHeld() wire.Buttons {
	c.buttonsMu.Lock()
	defer c.buttonsMu.Unlock()
	return c.playerButtons
}

// timing is the press timing of the connected hardware.
func (c *Conn) timing() (hold, gap time.Duration) {
	t := c.Profile().Hardware.Press
	return t.Hold, t.Gap
}

// Press presses and releases a chord. Modifiers (shift, edit, option) go
// down first and come up last, as a hand does.
func (c *Conn) Press(ctx context.Context, b wire.Buttons) error {
	hold, gap := c.timing()
	return c.press(ctx, b, hold, gap)
}

// press is one chord, once, with the given timing.
func (c *Conn) press(ctx context.Context, b wire.Buttons, hold, gap time.Duration) error {
	mods, main := b&wire.Modifiers, b&^wire.Modifiers
	steps := []pressStep{{b, hold}, {0, gap}}
	if mods != 0 && main != 0 {
		// Modifiers first, then the whole chord, then back to the
		// modifiers alone, so the M8 never sees the main key without them.
		steps = []pressStep{{mods, gap}, {b, hold}, {mods, gap}, {0, gap}}
	}
	return c.run(ctx, steps, 0)
}

// pressStep is a button state held for a while.
type pressStep struct {
	buttons wire.Buttons
	hold    time.Duration
}

// run sends each step's state and waits for its time. If ctx ends, or a
// step is refused because the player holds a button, it sends rest (the
// buttons that may stay down) before returning the error, so no key is
// left pressed halfway through a chord. A context already ended sends
// nothing: a press cut short to no time is one the M8 may still read.
func (c *Conn) run(ctx context.Context, steps []pressStep, rest wire.Buttons) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, s := range steps {
		if err := c.SetButtons(s.buttons); err != nil {
			if _, ok := err.(*PlayerHeldError); ok {
				// rest is refused too only if it puts a button down: what
				// is down then stays, as after a cancel.
				_ = c.SetButtons(rest)
			}
			return err
		}
		if err := sleep(ctx, s.hold); err != nil {
			_ = c.SetButtons(rest)
			return err
		}
	}
	return nil
}

// Tap presses a chord count times. With modifiers and a direction, the
// modifiers stay down in between: edit+right*5 holds EDIT and taps RIGHT
// five times. A lone EDIT twice is a quick double tap.
func (c *Conn) Tap(ctx context.Context, b wire.Buttons, count int, hold, gap time.Duration) error {
	if c.Held() != 0 {
		return c.tapHeld(ctx, b, count, hold, gap)
	}
	mods, main := b&wire.Modifiers, b&^wire.Modifiers
	if count <= 1 || mods == 0 || main == 0 {
		for range count {
			if err := c.press(ctx, b, hold, gap); err != nil {
				return err
			}
		}
		return nil
	}
	// The modifiers go down once, the main key taps count times, and the
	// modifiers come up at the end.
	steps := []pressStep{{mods, gap}}
	for range count {
		steps = append(steps, pressStep{b, hold}, pressStep{mods, gap})
	}
	steps = append(steps, pressStep{0, gap})
	return c.run(ctx, steps, 0)
}

// tapHeld taps b count times while modifiers are held by an earlier
// 'chord~', adding b's own modifiers to them. The modifiers stay down at
// the end, and also when ctx ends: Release lets go of them.
func (c *Conn) tapHeld(ctx context.Context, b wire.Buttons, count int, hold, gap time.Duration) error {
	base := c.Held() | b&wire.Modifiers
	steps := []pressStep{{base, gap}}
	for range count {
		steps = append(steps, pressStep{base | b, hold}, pressStep{base, gap})
	}
	return c.run(ctx, steps, base)
}

// Hold presses a chord count times and keeps its modifiers down
// ('edit+down~', 'down*3~'): pickers (effect commands, characters) only
// show while EDIT is held. A chord of modifiers alone just puts them down.
func (c *Conn) Hold(ctx context.Context, b wire.Buttons, count int) error {
	hold, gap := c.timing()
	c.mu.Lock()
	c.held |= b & wire.Modifiers
	c.mu.Unlock()
	n := 0
	if b&^wire.Modifiers != 0 {
		n = max(count, 1)
	}
	return c.tapHeld(ctx, b&^wire.Modifiers, n, hold, gap)
}

// Release lets go of every button, those held by a 'chord~' included.
func (c *Conn) Release(ctx context.Context) error {
	c.mu.Lock()
	c.held = 0
	c.mu.Unlock()
	if err := c.SetButtons(0); err != nil {
		return err
	}
	_, gap := c.timing()
	return sleep(ctx, gap)
}

// Token is one step of a press sequence: a chord, how many times, and
// whether to keep its modifiers down afterwards.
type Token struct {
	Chord wire.Buttons
	Count int
	Hold  bool
	Text  string // the word as written, for messages
}

// MaxCount is the most taps one chord of a sequence may ask for: enough to
// cross the song's 256 rows, and a bound on what a typo costs (a count of
// millions would press for hours under the turns lock).
const MaxCount = 256

// ParseSequence reads space-separated chords: 'shift+right down*4 edit*2'.
// 'x*N' taps the chord N times (modifiers stay down in between); a chord
// ending in '~' keeps its modifiers down until the next chord without '~'.
func ParseSequence(s string) ([]Token, error) {
	var out []Token
	for _, word := range strings.Fields(s) {
		t := Token{Count: 1, Text: word}
		name := word
		if strings.HasSuffix(name, "~") {
			t.Hold, name = true, strings.TrimSuffix(name, "~")
		}
		if base, count, ok := strings.Cut(name, "*"); ok {
			n, err := strconv.Atoi(count)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("bad count in %q", word)
			}
			if n > MaxCount {
				return nil, fmt.Errorf("count too large in %q: at most %d, then read the screen", word, MaxCount)
			}
			name, t.Count = base, n
		}
		b, err := wire.ParseChord(name)
		if err != nil {
			return nil, err
		}
		t.Chord = b
		out = append(out, t)
	}
	return out, nil
}

// PressToken presses one token of a sequence. A token without '~' after
// held ones ends the hold: everything is let go after it.
func (c *Conn) PressToken(ctx context.Context, t Token) error {
	if t.Hold {
		return c.Hold(ctx, t.Chord, t.Count)
	}
	hold, gap := c.timing()
	if err := c.Tap(ctx, t.Chord, t.Count, hold, gap); err != nil {
		return err
	}
	if c.Held() != 0 {
		return c.Release(ctx)
	}
	return nil
}

// Keyjazz plays a note with the instrument under the cursor.
func (c *Conn) Keyjazz(note, velocity uint8) error {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	// Counted as on even if the write failed: part of it may have gone.
	c.keyjazzOn = note != 0xFF
	if c.keyjazzOn {
		c.keyjazzNote = note
	}
	return c.sendLocked(wire.Keyjazz(note, velocity))
}

// KeyjazzOff stops the keyjazz note.
func (c *Conn) KeyjazzOff() error { return c.Keyjazz(0xFF, 0) }

// Held is the modifiers kept down by an earlier 'chord~'.
func (c *Conn) Held() wire.Buttons {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.held
}

// Clone is the M8's clone: SHIFT held, OPTION tapped and let go, then EDIT
// tapped edits times, SHIFT let go last. On a chain in the song view, a
// phrase in a chain or an instrument in a phrase it copies the item into a
// new number and puts that in the cell; two EDIT taps on a chain also clone
// its phrases ("deep clone"). The manual's "[SHIFT]+[OPTION, then EDIT]":
// holding OPTION too while EDIT is tapped only opens a selection.
//
// armed, when not nil, is asked once OPTION is let go, SHIFT still down:
// EDIT is tapped only when it says the M8 took OPTION. Without it SHIFT+EDIT
// pastes the copy buffer, so when armed says no, SHIFT is let go and
// Clone tells that it tapped no EDIT (false).
func (c *Conn) Clone(ctx context.Context, edits int, armed func() bool) (bool, error) {
	hold, gap := c.timing()
	if err := c.run(ctx, []pressStep{{wire.Shift, gap}, {wire.Shift | wire.Option, hold}, {wire.Shift, gap}}, 0); err != nil {
		return false, err
	}
	if armed != nil && !armed() {
		return false, c.run(ctx, []pressStep{{0, gap}}, 0)
	}
	var steps []pressStep
	for range edits {
		steps = append(steps, pressStep{wire.Shift | wire.Edit, hold}, pressStep{wire.Shift, gap})
	}
	steps = append(steps, pressStep{0, gap})
	return true, c.run(ctx, steps, 0)
}
