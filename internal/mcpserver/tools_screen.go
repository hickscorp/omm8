package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/model"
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
	tool(ts, "m8_press", `Press buttons, then answer the screen. For what no other tool does:
unlike the writes, m8_press doesn't wait for the user, so read the screen
(m8_state) right before.
- chords: space-separated items. An item is a button or a combination
  with +, repeated with *N while its modifiers stay held: 'down*4',
  'shift+right', 'edit+up*2' (2 steps up), 'edit*2' (a double tap),
  'edit+option' (deletes the value under the cursor). Buttons: up down
  left right edit option shift play.
- A trailing ~ keeps the item's modifiers held into the next items, even
  in a later call, and the screen is answered mid-gesture: 'edit+up~' on
  an effect command shows its picker, which exists only while EDIT is
  held; arrows with ~ move in it. The first item without ~ is pressed
  with them still held, then everything is let go (a plain 'edit' only
  lets go); letting go of a picker writes its choice. Names are typed
  this way: 'edit~' on a character opens the character picker, 'edit'
  writes the character.
- Jumps: option+up/down moves 16 rows in the song view and 16 numbers in
  the instrument and table views; in the chain view it opens the chain
  above or below in the song, in the phrase view the phrase above or
  below in the chain. option+left/right changes the track. More:
  m8_docs shortcuts.
- Selections (song, chain, phrase, table): shift+option starts one, the
  arrows extend it, option copies it, edit+option cuts it (the cells
  empty, nothing moves up), shift+edit pastes at the cursor; in the song
  view the paste inserts rows. m8_song_rows does song rows in one
  checked call.
- Presses can be dropped: during playback, and a view change (shift+arrow)
  right after another even when stopped. The mixer ignores the first
  press after it opens, EDIT included (a second shift+down from the song
  view stays on the mixer). Check the answer's screen before the next
  press, press again when nothing changed, and move one view at a time.
- REFUSED (why, then the screen), counting EDIT held from an earlier
  call: any chord with EDIT on PROJECT > NEW, LOAD, SAVE, USB-DRIVE,
  SETTINGS, CLEAR UNUSED, RENDER, BUNDLE; on a prompt (except a lone EDIT
  on its cancel button); on views omm8 doesn't know (file browsers,
  system settings). edit+option and a repeated lone EDIT outside the song
  (and live), chain, phrase, table and groove views (edit+option on a
  name deletes a character: shorten a name from its end). A chord refused
  in a picker keeps EDIT held, so the picker stays open.
- allow_dangerous lifts these refusals: only when the user explicitly
  asked for that action.`,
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
		DurationMS *int `json:"duration_ms,omitempty" jsonschema:"0-5000, default 300"`
	}
	tool(ts, "m8_keyjazz", `Audition note (0-127) on the M8's current instrument for duration_ms.
Nothing is written. Refused while the M8 shows a phrase with the cursor on
its note column: the M8 would write the note there.
- duration_ms is up to 5000 (5 s): the M8 is held for the whole note,
  and every other tool waits meanwhile. m8_midi_note plays longer notes
  without holding it.
- Answers the note the track display shows ("track 2 C-5"), or FAILED
  when none appeared there: the M8 sometimes plays nothing.
- On an instrument that sustains (no volume envelope, or one held at
  sustain) the keyjazz note off leaves the note ringing: after
  duration_ms omm8 also sends a MIDI note off of the note on the channel
  of the track it showed on (track N listens on channel N by default),
  when it has the M8's MIDI and the track display showed the track. If
  it still rings, an m8_midi_note of the same note on that channel ends
  it, and so does the song playing and stopping (m8_play then m8_stop;
  m8_stop alone does nothing on a stopped song). m8_midi_note auditions
  such an instrument with notes that end.`,
		func(ctx context.Context, in keyjazzIn) (*mcp.CallToolResult, error) {
			velocity, duration := or(in.Velocity, 100), or(in.DurationMS, 300)
			bad := firstFailed(
				outOfRange("note", in.Note, 0, 127),
				outOfRange("velocity", velocity, 0, 127),
				outOfRange("duration_ms", duration, 0, maxKeyjazzMS),
			)
			if bad != nil {
				return bad, nil
			}
			var answer string
			err := s.turns.Raw(ctx, func(c *device.Conn, obs *observer.Observer) error {
				p := c.Profile()
				if err := safety.Keyjazz(c, &p.Firmware); err != nil {
					answer = "REFUSED: " + err.Error()
					return nil
				}
				obs.ObserveNow()
				before := s.model.UI()
				start := time.Now()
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
				// The note stays in the track display: held, not playing. It
				// shows within the profile's Note of its start: look until then.
				c.WaitSettled(context.WithoutCancel(ctx), 50*time.Millisecond, 300*time.Millisecond)
				obs.ObserveNow()
				for len(newNotes(before, s.model.UI())) == 0 && time.Since(start) < p.Hardware.Waits.Note && ctx.Err() == nil {
					time.Sleep(50 * time.Millisecond)
					obs.ObserveNow()
				}
				s.model.HoldNotes(before)
				after := s.model.UI()
				answer = keyjazzHeard(before, after, p.Firmware.Layout.NoTrackDisplay)
				// The keyjazz cure, on the track the note showed on: a note
				// that sustains rings on after K FF.
				if t := keyjazzTrack(before, after, in.Note, s.keyjazzAt); t > 0 {
					s.keyjazzAt = lastKeyjazz{note: in.Note, track: t, shown: after.NowPlaying[t]}
					s.keyjazzNoteOff(in.Note, t)
				}
				return nil
			})
			return text(answer), err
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

// newNotes are the notes the track display shows after and did not show
// before, by track.
func newNotes(before, after model.UI) map[int]string {
	out := map[int]string{}
	for t, n := range after.NowPlaying {
		if n != "" && before.NowPlaying[t] != n {
			out[t] = n
		}
	}
	return out
}

// keyjazzHeard is m8_keyjazz's answer, from the track display before the
// note and after it: the note it shows, or that none appeared. It can't
// tell where the track display isn't shown (blind views, a prompt), nor
// while the song plays.
func keyjazzHeard(before, after model.UI, blind []string) string {
	shown := newNotes(before, after)
	var notes []string
	for _, t := range slices.Sorted(maps.Keys(shown)) {
		notes = append(notes, fmt.Sprintf("track %d %s", t, shown[t]))
	}
	playing := func(ui model.UI) bool { return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0 }
	switch {
	case after.Prompt != nil || slices.Contains(blind, after.Kind):
		return "ok: the note was sent; the track display isn't shown here, so whether the M8 played it was not checked"
	case playing(before):
		return "ok: the note was sent; the song plays, so the track display can't tell it apart"
	case len(notes) > 0:
		return "ok: the track display shows " + strings.Join(notes, ", ")
	case len(after.NowPlaying) > 0:
		return "ok: the note was sent; the track display shows what it showed before (the same note, or none)"
	}
	return "FAILED: the note was sent, but no note appeared in the track display: the M8 played nothing. Play it again"
}

// lastKeyjazz is the last m8_keyjazz whose track omm8 saw: its note, the
// track, and what the track display showed there.
type lastKeyjazz struct {
	note, track int
	shown       string
}

// keyjazzTrack is the track a keyjazz of note played on, from the track
// display before and after it: the one track showing a new note, else the
// last keyjazz's track when it was the same note and the track shows what
// it showed then (the same note again); 0 when the display can't tell,
// as while the song plays.
func keyjazzTrack(before, after model.UI, note int, last lastKeyjazz) int {
	if len(before.Playing) > 0 || before.PlayRow != nil || len(before.Sounding()) > 0 || len(after.Playing) > 0 || after.PlayRow != nil {
		return 0
	}
	shown := newNotes(before, after)
	if len(shown) == 1 {
		for t := range shown {
			return t
		}
	}
	if len(shown) == 0 && last.track > 0 && last.note == note && after.NowPlaying[last.track] == last.shown {
		return last.track
	}
	return 0
}

// keyjazzNoteOff is the keyjazz cure (md/protocol-notes.md): a keyjazz
// note can ring on after its note off, which a MIDI note off of the same
// note on its track's channel ends (track N listens on channel N, the M8's
// default). Track 0 is a track not known: the note off goes to every
// track's channel, unless the song plays, where it could end the song's
// notes. It answers whether it was sent: not without the M8's MIDI.
func (s *Server) keyjazzNoteOff(note, track int) bool {
	tracks := min(s.profile().Firmware.Layout.Song.Tracks, 16)
	var channels []int
	switch {
	case track >= 1 && track <= tracks:
		channels = []int{track}
	case track != 0:
		return false
	default:
		ui := s.model.UI()
		playing, _ := playback(ui, s.profile().Firmware.Layout.NoTrackDisplay)
		if c := s.clockPlays(time.Now()); playing == true || c.known && c.plays {
			return false
		}
		for t := 1; t <= tracks; t++ {
			channels = append(channels, t)
		}
	}
	out, err := s.midiOut()
	if err != nil {
		return false
	}
	for _, ch := range channels {
		if out.NoteOff(ch, note) != nil {
			return false
		}
	}
	return true
}

// keyjazzCure is the keyjazz cure for a note left on (device.Conn's
// SetKeyjazzCure): a player gone with a key down, a handshake, Close.
// Which track it played on is not known.
func (s *Server) keyjazzCure(note uint8) { s.keyjazzNoteOff(int(note), 0) }
