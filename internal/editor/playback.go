package editor

import (
	"omm8/internal/model"
	"omm8/internal/view"
)

// playing tells whether the song view shows a play marker. The markers are
// on the playing rows, which can be scrolled off screen: then only the
// track display shows that the song plays (plays).
func playing(v view.View) bool { return len(v.PlayingTracks) > 0 }

// plays tells whether the song plays, read in the song view: from its
// play markers, or from the track display on its right, which shows the
// notes of the playing tracks wherever the cursor is. Notes the model knows
// were left shown by a keyjazz omm8 played don't count. Another note shown
// there can still be a preview (keyjazz, a MIDI note): Play and Stop check
// what PLAY did.
func (e *Editor) plays(v view.View) bool { return playing(v) || len(e.sounding(v)) > 0 }

// sounding is the track display's notes without those the model knows
// were left shown by a keyjazz omm8 played (model.HoldNotes).
func (e *Editor) sounding(v view.View) map[int]string {
	if e.model == nil {
		return v.NowPlaying
	}
	ui := model.UI{NowPlaying: v.NowPlaying, Held: e.model.UI().Held}
	return ui.Sounding()
}

// toSong goes to the song view. When its track display shows notes it
// records the screen in the model first: a note omm8 sent by MIDI is held
// there once seen (model.ExpectNote), and the observer doesn't read the
// screen for the track display alone.
func (e *Editor) toSong() (view.View, error) {
	v, err := e.GotoView("song")
	if err != nil || e.model == nil || len(e.sounding(v)) == 0 {
		return v, err
	}
	return e.Observe()
}

// songPlaying tells whether the song plays, from v (any view) and, when
// v doesn't show it, from what the model last saw.
func (e *Editor) songPlaying(v view.View) bool {
	if e.plays(v) || v.PlayRow != nil {
		return true
	}
	if e.model != nil {
		ui := e.model.UI()
		return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0
	}
	return false
}

// Play plays the song from songRow (restarting if it is playing).
func (e *Editor) Play(songRow int) (view.View, error) {
	if _, err := e.toSong(); err != nil {
		return view.View{}, err
	}
	v, err := e.MoveCursor(&songRow, "")
	at := v // the start row, as shown before PLAY
	if err != nil {
		return v, err
	}
	if e.plays(v) {
		// PLAY toggles: pressed again before the stop shows, it would start
		// the song again, so each press waits well past the 0.1 s a stop
		// takes to show (as Stop does); one that still shows playback then
		// was dropped, as presses are during playback.
		marked := playing(v)
		for range 3 {
			if v, err = e.pressUntil("play", func(w view.View) bool { return !e.plays(w) || !marked && playing(w) },
				e.waits().Play); err != nil {
				return v, err
			}
			if !marked && playing(v) {
				// Only notes showed, and PLAY started the song from the cursor:
				// they were a preview.
				return v, nil
			}
			if !e.plays(v) {
				break
			}
		}
		if e.plays(v) {
			return v, errorf("pressed PLAY three times to restart from row %02X but the song still plays", songRow)
		}
	}
	// The display was empty: the song plays once markers or notes show.
	// Tracks empty on the cursor row play the chains above it, with their
	// markers off screen: only the track display may show them.
	if v, err = e.pressUntil("play", e.plays, e.waits().PlayStart); err != nil {
		return v, err
	}
	if !e.plays(v) {
		return v, nothingPlays(at, songRow)
	}
	return v, nil
}

// Stop stops the song. PLAY toggles playback, and only an empty track
// display shows the song stopped wherever the song view is scrolled: the
// play markers can be off screen, and a note shown there can be a preview
// (keyjazz, a MIDI note) on a stopped song, which PLAY then starts. So
// Stop presses PLAY until the track display is empty: twice for a
// preview, and once more for a press dropped on the way. A keyjazz or MIDI
// note omm8 played is known not to be playback: it presses nothing for that.
func (e *Editor) Stop() (view.View, error) {
	v, err := e.toSong()
	if err != nil || !e.plays(v) {
		return v, err
	}
	e.stopped = true
	for range 3 {
		// A stop clears the display at once on the M8 (0.1 s), but PLAY
		// toggles: a press made before a slow screen showed the stop would
		// start the song again. Wait well past it.
		if v, err = e.pressUntil("play", func(w view.View) bool { return !e.plays(w) }, e.waits().Play); err != nil {
			return v, err
		}
		if !e.plays(v) {
			return v, nil
		}
	}
	return v, errorf("pressed PLAY three times but the song is still playing")
}

// Start plays the song from songRow unless it plays already: it never
// restarts the user's song. before runs just before PLAY is pressed (a
// recording starts counting there). It answers true once it pressed PLAY,
// after an error too: the song may play where the screen doesn't show it,
// and Stop presses nothing on a stopped song.
//
// A song already playing shows in the track display of most views: then
// Start doesn't move. Elsewhere (the EQs, or a display empty between
// notes) it looks in the song view, and when the song plays already it
// puts the player's view back, as it was: it changed nothing.
func (e *Editor) Start(songRow int, before func()) (bool, view.View, error) {
	if v := e.View(); e.plays(v) {
		return false, v, nil
	}
	back := e.Where()
	v, err := e.toSong()
	if err != nil {
		return false, v, err
	}
	if !e.plays(v) {
		v, err = e.MoveCursor(&songRow, "")
		if err != nil {
			return false, v, err
		}
	}
	if e.plays(v) {
		// Best effort: the song plays as the player left it, and a failed
		// way back (the player took the cursor) is no reason not to listen.
		_ = e.Restore(back)
		return false, e.View(), nil
	}
	at := v
	before()
	// As in Play: markers or notes, since the display was empty.
	v, err = e.pressUntil("play", e.plays, e.waits().PlayStart)
	if err != nil {
		return true, v, err
	}
	if !e.plays(v) {
		return true, v, nothingPlays(at, songRow)
	}
	return true, v, nil
}

// nothingPlays is the error when PLAY started nothing on song row row, as
// v showed it before: a row with chains should play, and so should a
// track empty there with chains above it, which plays those (6.6.5).
func nothingPlays(v view.View, row int) error {
	for _, r := range v.Rows {
		if r.Row != row || r.Tracks == nil {
			continue
		}
		var chains, empty int
		for _, c := range r.Tracks {
			if model.Normalize(c) == "" {
				empty++
			} else {
				chains++
			}
		}
		switch {
		case chains == 0:
			return errorf("pressed PLAY but nothing plays: song row %02X is empty", row)
		case empty > 0:
			return errorf("pressed PLAY but nothing plays, though song row %02X has chains (a track empty there plays the chains above it)", row)
		}
		return errorf("pressed PLAY but nothing plays, though song row %02X has a chain on every track", row)
	}
	return errorf("pressed PLAY but nothing plays (song row %02X not seen: empty?)", row)
}
