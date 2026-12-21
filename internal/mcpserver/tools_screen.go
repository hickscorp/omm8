package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/observer"
	"omm8/internal/safety"
)

// The screen and the buttons: what an agent uses when no declarative tool
// does what it needs.

// addScreenTools adds m8_screen, m8_press, m8_keyjazz and m8_redraw.
func (s *Server) addScreenTools(ts toolset) {
	tool(ts, "m8_screen", "The M8's screen as text: numbered rows under a column ruler, then the cursor (the cells EDIT acts on) and accent (highlighted text). For views no other tool reads: m8_state already gives the view and cursor as JSON.",
		func(ctx context.Context, _ none) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, _ *observer.Observer) error {
				c.WaitSettled(ctx, 50*time.Millisecond, 500*time.Millisecond)
				out = screen(c)
				return nil
			})
			return text(out), err
		})

	type pressIn struct {
		Chords         string `json:"chords" jsonschema:"Space-separated chords, such as 'down*4', 'shift+right', 'edit+up*2'"`
		AllowDangerous bool   `json:"allow_dangerous,omitempty" jsonschema:"Only when the user explicitly asked for that action"`
	}
	tool(ts, "m8_press", `Press buttons, then return the screen.

`+"`chords`"+` is a space-separated sequence; each item is a button or a
'+'-combination, optionally repeated with '*N' (modifiers stay held, so
'edit+up*3' raises a value 3 steps and 'edit*2' is a double tap).
Buttons: up, down, left, right, edit, option, shift, play.
Examples: 'down*4', 'shift+right', 'edit+up*2', 'edit+option' (deletes
the value under the cursor).
A trailing '~' keeps that item's modifiers held, and the screen is
returned mid-gesture: 'edit+up~' on an effect command shows the picker,
which only exists while EDIT is held. Following items are pressed with
EDIT still down ('right~', ...), even in a later call: the first item
without '~' is pressed with it down too, then everything is released
(a plain 'edit' only lets go). Letting go in a picker writes its choice.
Names are typed this way: 'edit~' on a character shows the character
picker, the arrows with '~' move in it, 'edit' writes the character.

Jumps save presses: option+up/down moves 16 rows in the song view, 16
numbers in the instrument and table views; in the chain view it opens
the chain above or below in the song, in the phrase view the phrase
above or below in the chain, and option+left/right changes the track.
Selections (song, chain, phrase, table): shift+option starts one, the
arrows extend it, option copies it and leaves, edit+option cuts it (the
cells empty, nothing moves up), shift+edit pastes at the cursor. In the
song view the paste inserts: the rows below move down. To copy or insert
song rows, m8_song_rows does it in one call, checked. More keys:
m8_docs topic 'shortcuts'.

Unlike the writes, m8_press doesn't wait for the user to leave the
buttons alone: read the screen (m8_state) right before.

Any chord with EDIT (counting EDIT held from an earlier call) is refused
on PROJECT > NEW/LOAD/SAVE/USB-DRIVE/SETTINGS/CLEAR UNUSED/RENDER/BUNDLE,
on a confirmation prompt (except a lone EDIT on its cancel button), and
on views omm8 doesn't know, such as file browsers and system settings.
edit+option, and a lone EDIT repeated ('edit*2'), are allowed on the song
(and live), chain, phrase, table and groove views only (and edit+option on a name, where it
deletes a character: shorten a name from its end). A chord refused in a picker keeps
EDIT held, so the picker stays open. Set allow_dangerous only when the
user explicitly asked for that action.`,
		func(ctx context.Context, in pressIn) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				end := c.BeginAction()
				defer end()
				// Changes are omm8's while it presses, and a moment after,
				// whatever way the call ends.
				s.model.RawPresses(60 * time.Second)
				defer s.model.RawPresses(300 * time.Millisecond)
				status := ""
				err := safety.Press(ctx, c, in.Chords, in.AllowDangerous)
				var refused *safety.Error
				switch {
				case errors.As(err, &refused):
					status = "REFUSED: " + err.Error() + "\n"
				case err != nil:
					return err
				}
				c.WaitSettled(ctx, 80*time.Millisecond, time.Second)
				// Record where the presses led while they are still omm8's:
				// the observer may only get to it after its grace, and
				// would take the move for the user's.
				obs.ObserveNow()
				out = status + screen(c)
				return nil
			})
			return text(out), err
		})

	type keyjazzIn struct {
		Note       int  `json:"note" jsonschema:"MIDI note 0-127"`
		Velocity   *int `json:"velocity,omitempty" jsonschema:"0-127, default 100"`
		DurationMS *int `json:"duration_ms,omitempty" jsonschema:"default 300"`
	}
	tool(ts, "m8_keyjazz", `Audition a note (0-127) on the current instrument for `+"`duration_ms`"+`.
Nothing is written to the song. Refused while the M8 shows a phrase with
the cursor on its note column: the M8 writes keyjazz notes there.`,
		func(ctx context.Context, in keyjazzIn) (*mcp.CallToolResult, error) {
			velocity, duration := or(in.Velocity, 100), or(in.DurationMS, 300)
			bad := firstFailed(
				outOfRange("note", in.Note, 0, 127),
				outOfRange("velocity", velocity, 0, 127),
				outOfRange("duration_ms", duration, 0, maxNoteMS),
			)
			if bad != nil {
				return bad, nil
			}
			var refused string
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				fw := c.Profile().Firmware
				if err := safety.Keyjazz(c, &fw); err != nil {
					refused = "REFUSED: " + err.Error()
					return nil
				}
				obs.ObserveNow()
				before := s.model.UI()
				if err := c.Keyjazz(uint8(in.Note), uint8(velocity)); err != nil {
					return err
				}
				select {
				case <-time.After(time.Duration(duration) * time.Millisecond):
				case <-ctx.Done():
				}
				if err := c.KeyjazzOff(); err != nil {
					return err
				}
				// The note stays in the track display: held, not playing.
				c.WaitSettled(context.WithoutCancel(ctx), 50*time.Millisecond, 300*time.Millisecond)
				obs.ObserveNow()
				s.model.HoldNotes(before)
				return nil
			})
			if refused != "" {
				return text(refused), err
			}
			return text("ok"), err
		})

	tool(ts, "m8_redraw", "Ask the M8 to redraw its whole screen: when m8_screen looks stale or garbled.",
		func(ctx context.Context, _ none) (*mcp.CallToolResult, error) {
			var out string
			err := s.turns.Raw(ctx, func(c *device.Conn, _ *observer.Observer) error {
				if err := c.Redraw(ctx); err != nil {
					return err
				}
				c.WaitSettled(ctx, 150*time.Millisecond, 2*time.Second)
				out = screen(c)
				return nil
			})
			return text(out), err
		})
}
