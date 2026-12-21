package profile

import "time"

// Waits are how long omm8 waits for the M8 to draw, by purpose. They
// follow how fast the hardware redraws its screen and answers the remote
// display protocol. Those of the Model:02 were found on the device (and
// the virtual M8): margins over what it took there, not limits it
// promised.
type Waits struct {
	Handshake Handshake
	// Send: a message the M8 has not taken within Send fails the
	// connection. An M8 that stopped reading while still plugged in would
	// otherwise hold every write, and Close, for good.
	Send time.Duration
	// Redraw is the text a press redraws, waited for by the editor after
	// each press it checks on screen.
	Redraw Redraw
	// Pressed: after a press, the screen settles before the next one, for
	// presses whose screen is not read at once (m8_press, the presses omm8
	// allows past the safety guard).
	Pressed Settle
	// BeforeEdit: the screen settles before m8_press checks an EDIT chord
	// against it, so the check sees the screen the press lands on, not
	// one still being drawn.
	BeforeEdit Settle
	// Reread: the screen settles before the safety guard looks again at a
	// screen it could not read (caught half drawn).
	Reread Settle
	// EditCell: the cell under the cursor settles before the editor edits
	// it.
	EditCell Settle
	// Prompt: the view settles after a prompt or a picker opened or
	// closed.
	Prompt Settle
	// Record: the screen settles before the editor records it in the model
	// (Editor.Observe), at the end of an action and after a read. During
	// playback the M8 never stops drawing, so Limit is all it costs: keep
	// it short.
	Record Settle
	// Observe is how long the view's text must be still before the
	// observer reads it.
	Observe time.Duration
	// OwnMoves: after omm8's last button message, screen moves are still
	// its own for this long (the M8 is still drawing what it pressed).
	OwnMoves time.Duration
	// Cursor is how a reading of the screen catches the cursor's
	// animation.
	Cursor Blink
	// Poll is how often a wait for a view reads the screen again.
	Poll time.Duration
	// MapCC paces the CCs that map a parameter to MIDI (OPTION held).
	MapCC MapCC
	// Known: a screen caught between two views reads as no view; it is
	// read again for up to Known.
	Known time.Duration
	// Moved: after a chord that moves to another view or number (SHIFT
	// or OPTION and a direction), the new one shows within Moved.
	Moved time.Duration
	// SubView: a view opened from an instrument (its modulators) shows
	// within SubView.
	SubView time.Duration
	// EQOpen: an EQ editor shows its values, and the cursor on one, within
	// EQOpen of opening; its curve, drawn in the cursor's colour, took
	// about 1.5 s on 6.6.5.
	EQOpen time.Duration
	// Live: SHIFT+LEFT in the song view shows live mode within Live.
	Live time.Duration
	// Closed: OPTION closes a prompt within Closed.
	Closed time.Duration
	// Confirmed: EDIT on the OK of a prompt closes it within Confirmed.
	Confirmed time.Duration
	// Picker: a picker (effect commands, characters) opens or closes
	// within Picker, and the name under a character picker is redrawn
	// within it once the picker closed.
	Picker time.Duration
	// Picked: the value the effect picker moved to shows within Picked.
	Picked time.Duration
	// PickerBack bounds the walk back out of a picker left open, which
	// runs even when the call was cancelled.
	PickerBack time.Duration
	// Cell: a cell an edit changed, or the volume and instrument a note
	// brings, show their new values within Cell.
	Cell time.Duration
	// LateCell: a cell that still shows its old value after an EDIT chord
	// is waited for this long before the press is taken as dropped.
	LateCell time.Duration
	// Play: a stop shows within about 0.1 s of PLAY, but PLAY toggles: a
	// second press must wait well past it, Play.
	Play time.Duration
	// PlayStart: the play markers show within PlayStart of PLAY on a
	// stopped song.
	PlayStart time.Duration
	// Note: a note played on a stopped song (keyjazz, a MIDI note) shows
	// in the track display within Note of its start; NoteShown: a MIDI
	// note's stays shown up to NoteShown after it ends (about 4.5 s for a
	// 300 ms note on 6.6.5).
	Note, NoteShown time.Duration
	// Copied: the song view's selection shows copied (OPTION) within
	// Copied.
	Copied time.Duration
	// Selected: the cursor goes, a selection showing instead, within
	// Selected of shift+option (in the song and chain views).
	Selected time.Duration
	// SaveOpen: the save view shows within SaveOpen; Saved: saving, and
	// the prompts it opens, end within Saved.
	SaveOpen, Saved time.Duration
	// Loaded: loading a song ends within Loaded.
	Loaded time.Duration
	// MapMessage: the MIDIMAP message shows within MapMessage of a CC
	// mapped; MapSettle: the screen settles before a CC is checked;
	// MapFollow: a mapped parameter follows a CC within MapFollow.
	MapMessage time.Duration
	MapSettle  Settle
	MapFollow  time.Duration

	// MapMessageGone: the MIDIMAP message is gone within MapMessageGone of
	// showing. It stays whatever is pressed, so a mapping waits out one
	// still shown: it would confirm the next.
	MapMessageGone time.Duration
}

// Settle is a wait for the screen to be still: no text drawn for Quiet,
// waiting at most Limit.
type Settle struct {
	Quiet, Limit time.Duration
}

// Redraw is a wait for the text a press redraws: up to First for its
// first character, then until no text was drawn for Quiet, up to Limit
// more.
type Redraw struct {
	First, Quiet, Limit time.Duration
}

// Blink: the cursor's animation erases its corners before drawing them in
// the next colour, so a reading in between finds no cursor. A reading
// tries up to Tries times, Gap apart, to catch a frame where it shows.
type Blink struct {
	Tries int
	Gap   time.Duration
}

// Handshake is the waits of the remote display handshake (device.Conn's
// Handshake): D, E, then R.
type Handshake struct {
	// Disconnect: the pause after D, which ends any old session.
	Disconnect time.Duration
	// Info: how long to wait for the SystemInfo E brings.
	Info time.Duration
	// Clear: how long to wait for the clear R starts a full redraw with.
	Clear time.Duration
	// Drawn: how long to wait for the redraw to reach DrawnChars
	// characters (the title and the grid), which tells the screen is
	// drawn; then it must settle (Settle).
	Drawn      time.Duration
	DrawnChars int
	Settle     Settle
}

// MapCC is the pacing of a MIDI mapping: the M8 assigns the first CC it
// hears while OPTION is held and wants a second one to settle. Before the
// first CC, Between the two, After the second.
type MapCC struct {
	Before, Between, After time.Duration
}

// frameWaits were found on the Model:02, also the guess for the others
// until they are measured.
var frameWaits = Waits{
	Handshake: Handshake{
		Disconnect: 50 * time.Millisecond,
		Info:       500 * time.Millisecond,
		Clear:      500 * time.Millisecond,
		Drawn:      1500 * time.Millisecond,
		DrawnChars: 40,
		Settle:     Settle{Quiet: 80 * time.Millisecond, Limit: 500 * time.Millisecond},
	},
	// Not measured: a message is a few bytes, which USB takes at once.
	Send:       time.Second,
	Redraw:     Redraw{First: 150 * time.Millisecond, Quiet: 15 * time.Millisecond, Limit: 120 * time.Millisecond},
	Pressed:    Settle{Quiet: 30 * time.Millisecond, Limit: 300 * time.Millisecond},
	BeforeEdit: Settle{Quiet: 60 * time.Millisecond, Limit: 500 * time.Millisecond},
	Reread:     Settle{Quiet: 80 * time.Millisecond, Limit: 600 * time.Millisecond},
	EditCell:   Settle{Quiet: 25 * time.Millisecond, Limit: 250 * time.Millisecond},
	Prompt:     Settle{Quiet: 40 * time.Millisecond, Limit: 400 * time.Millisecond},
	Record:     Settle{Quiet: 50 * time.Millisecond, Limit: 300 * time.Millisecond},
	Observe:    80 * time.Millisecond,
	OwnMoves:   500 * time.Millisecond,
	Cursor:     Blink{Tries: 10, Gap: 8 * time.Millisecond},
	Poll:       15 * time.Millisecond,
	MapCC:      MapCC{Before: 150 * time.Millisecond, Between: 100 * time.Millisecond, After: 150 * time.Millisecond},
	Known:      400 * time.Millisecond,
	Moved:      500 * time.Millisecond,
	SubView:    800 * time.Millisecond,
	EQOpen:     1500 * time.Millisecond,
	Live:       600 * time.Millisecond,
	Closed:     600 * time.Millisecond,
	Confirmed:  1500 * time.Millisecond,
	Picker:     time.Second,
	Picked:     600 * time.Millisecond,
	PickerBack: 5 * time.Second,
	Cell:       300 * time.Millisecond,
	LateCell:   400 * time.Millisecond,
	Play:       1500 * time.Millisecond,
	PlayStart:  800 * time.Millisecond,
	Note:       800 * time.Millisecond,
	NoteShown:  6 * time.Second,
	Copied:     500 * time.Millisecond,
	Selected:   500 * time.Millisecond,
	SaveOpen:   2 * time.Second,
	Saved:      10 * time.Second,
	Loaded:     20 * time.Second,
	MapMessage: time.Second,
	MapSettle:  Settle{Quiet: 50 * time.Millisecond, Limit: 500 * time.Millisecond},
	MapFollow:  500 * time.Millisecond,

	// Seen on 6.6.5: the MIDIMAP message stays about 4 s.
	MapMessageGone: 5 * time.Second,
}
