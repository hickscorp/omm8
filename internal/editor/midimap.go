package editor

import (
	"fmt"
	"math"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// CCSender sends MIDI control changes to the M8.
type CCSender interface {
	CC(channel, cc, value int) error
}

// MIDIMap maps MIDI CC cc to parameter label of instrument number: it holds
// OPTION on the parameter while the CC arrives (the M8's own gesture). It
// returns the M8's message (ASSIGNED MIDIMAP).
func (e *Editor) MIDIMap(midi CCSender, instrument int, label string, cc, channel int) (string, error) {
	if !e.prof.Hardware.MIDI {
		return "", errorf("%s has no MIDI over USB", e.prof.Hardware.Name)
	}
	if _, err := e.GotoNumbered("instrument", instrument); err != nil {
		return "", err
	}
	v, err := e.MoveToParam(label)
	if err != nil {
		return "", err
	}
	// A message from a mapping just before stays some seconds, presses or
	// not: wait it out, or it would confirm this one. One that outstays the
	// wait confirms nothing.
	shown := e.waitFor(func(w view.View) bool { return !strings.Contains(w.Message, "MIDIMAP") }, e.waits().MapMessageGone)
	stale := strings.Contains(shown.Message, "MIDIMAP")
	// Send the CC at about the parameter's current level, so the mapping
	// does not move the sound. The M8's 00-FF is twice MIDI's 00-7F.
	level := 64
	if n, ok := leadingHex(v); ok {
		level = min(int(math.RoundToEven(float64(n)/2)), 127)
	}
	if err := e.conn.SetButtons(wire.Option); err != nil {
		return "", err
	}
	sendErr := e.sendMapCC(midi, channel, cc, level)
	// Always let go of OPTION, even if sending failed.
	releaseErr := e.conn.SetButtons(0)
	if sendErr != nil {
		return "", sendErr
	}
	if releaseErr != nil {
		return "", releaseErr
	}
	w := e.waitFor(func(w view.View) bool { return strings.Contains(w.Message, "MIDIMAP") }, e.waits().MapMessage)
	if strings.Contains(w.Message, "MIDIMAP") && !stale {
		return w.Message, nil
	}
	// A parameter has one mapping: mapping it again to the same CC changes
	// nothing, and the M8 says nothing. The CC then moves the parameter.
	follows, err := e.followsCC(midi, channel, cc, level, model.InstrumentKey(instrument, label))
	if err != nil {
		return "", err
	}
	if follows {
		return fmt.Sprintf("already mapped: %s follows CC %d", label, cc), nil
	}
	return "", errorf("the M8 did not confirm the mapping (message: %s), and %s does not follow CC %d; "+
		"is CC MAP CHAN (PROJECT > MIDI SETTINGS) ALL or channel %d? Give its channel otherwise", quote(w.Message), label, cc, channel)
}

// followsCC tells whether the parameter under the cursor follows CC cc:
// it nudges the CC by a step from level and watches the value on screen,
// then sends level again. The nudge is 2 of 00-FF, too small to hear.
func (e *Editor) followsCC(midi CCSender, channel, cc, level int, key model.Key) (bool, error) {
	shown := func() string { return cursorValue(e.View()) }
	// Start from a settled screen: a redraw still on its way would look like
	// the parameter following.
	if _, err := e.conn.WaitContentQuiet(e.ctx, e.waits().MapSettle.Quiet, e.waits().MapSettle.Limit); err != nil {
		return false, err
	}
	before := shown()
	nudged := level + 1
	if level >= 127 {
		nudged = level - 1
	}
	if e.model != nil {
		e.model.Expect(key) // the nudge is omm8's, not the user's
	}
	if err := midi.CC(channel, cc, nudged); err != nil {
		return false, err
	}
	deadline := time.Now().Add(e.waits().MapFollow)
	for shown() == before && time.Now().Before(deadline) {
		if err := sleep(e.ctx, e.waits().Poll); err != nil {
			return false, err
		}
	}
	follows := shown() != before
	// Put the level back, whether or not it moved anything.
	if err := midi.CC(channel, cc, level); err != nil {
		return follows, err
	}
	return follows, nil
}

// sendMapCC sends the CC twice with pauses around it, while OPTION is held:
// the M8 assigns the first CC it hears and wants a second one to settle.
// The pauses are the profile's (Waits.MapCC).
func (e *Editor) sendMapCC(midi CCSender, channel, cc, level int) error {
	pace := e.waits().MapCC
	steps := []time.Duration{pace.Before, pace.Between}
	for _, pause := range steps {
		if err := sleep(e.ctx, pause); err != nil {
			return err
		}
		if err := midi.CC(channel, cc, level); err != nil {
			return err
		}
	}
	return sleep(e.ctx, pace.After)
}
