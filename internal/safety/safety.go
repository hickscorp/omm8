// Package safety refuses button presses that could lose work or take the
// M8 offline, unless the user asked for them.
//
// Learned the hard way: a relative cursor move in the project view landed
// on SYSTEM > USB-DRIVE, and EDIT opened its prompt. Only EDIT confirms,
// loads, deletes and changes values, so only chords with EDIT are checked,
// counting EDIT held by an earlier 'edit~'. The guard fails closed: a view
// it can't read is refused, not allowed.
package safety

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"omm8/internal/device"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// Error is a refused press. Its text says why, for the agent to read.
type Error struct {
	Reason string
	// unread: refused because the screen was not (yet) readable, so
	// worth checking again once it settles.
	unread bool
}

func (e *Error) Error() string { return e.Reason }

// gridKinds are the views where edit+option deletes a value and a double
// tap creates a chain or phrase.
var gridKinds = []string{"song", "live", "chain", "phrase", "table"}

// known tells whether omm8 knows what EDIT does on a view of this kind.
// File browsers, system and MIDI settings are not: EDIT there loads,
// deletes or changes settings. In the pickers EDIT is already held, the
// arrows move, and letting go writes the choice.
func known(kind string, lay *profile.Layout) bool {
	return kind == "live" || Picker(kind) || slices.Contains(slices.Collect(maps.Values(lay.Titles)), kind)
}

// Picker tells whether a view is one of the pickers that only show while
// EDIT is held (effect commands, the characters of a name): letting go of
// EDIT there writes the choice under the cursor.
func Picker(kind string) bool { return kind == "picker" || kind == "charpicker" }

// Check returns an *Error if pressing b count times on the view v looks
// dangerous. b includes the buttons still held from an earlier chord.
func Check(v view.View, b wire.Buttons, count int, fw *profile.Firmware) error {
	if b&wire.Edit == 0 {
		return nil
	}
	lay, sf := &fw.Layout, &fw.Safety
	// The text and column under the cursor, empty when unknown.
	text := ""
	if v.CursorText != nil {
		text = strings.TrimSpace(*v.CursorText)
	}
	// On a prompt only a lone EDIT on the cancel button may be pressed.
	if v.Prompt != nil {
		if b == wire.Edit && count == 1 && text == lay.Prompt.Cancel {
			return nil
		}
		return &Error{Reason: fmt.Sprintf("refusing %s on the prompt %s: press OPTION to cancel",
			b, raster.Quote(*v.Prompt))}
	}
	if !known(v.Kind, lay) {
		return &Error{Reason: fmt.Sprintf("refusing %s on a view omm8 doesn't know (%s): in file browsers and "+
			"settings EDIT loads, deletes or changes things", b, v.Summary()), unread: true}
	}
	// The effect picker opens from a grid cell, and refuses nothing more.
	grid := slices.Contains(gridKinds, v.Kind) || v.Kind == "picker"
	// On a name, edit+option deletes the character under the cursor.
	onName := v.CursorColumn != nil && slices.Contains(lay.TextParams, *v.CursorColumn)
	if b&wire.Option != 0 && !grid && !(onName && b == wire.Edit|wire.Option) {
		return &Error{Reason: fmt.Sprintf("refusing %s on the %s view: it deletes a value on song, chain, phrase "+
			"and table views only", b, v.Kind)}
	}
	if b == wire.Edit && count > 1 && !grid {
		return &Error{Reason: fmt.Sprintf("refusing %s*%d on the %s view: press it once, then read the screen",
			b, count, v.Kind)}
	}
	// A name's characters are not project items, blank ones included.
	if v.Kind != "project" || onName {
		return nil
	}
	if text == "" {
		return &Error{Reason: "refusing EDIT on the project view: the item under the cursor can't be read", unread: true}
	}
	column := ""
	if v.CursorColumn != nil {
		column = *v.CursorColumn
	}
	// Dangerous project items (NEW, LOAD, SAVE, USB-DRIVE...) unless the row
	// is one the profile lists as safe.
	if slices.Contains(sf.DangerousProjectItems, text) && !slices.Contains(sf.SafeProjectRows, column) {
		return &Error{Reason: fmt.Sprintf("refusing EDIT on PROJECT > %s %s: it can lose or overwrite the song, "+
			"or disconnect the M8", column, raster.Quote(text))}
	}
	return nil
}

// CheckScreen checks a press against the screen as it is.
func CheckScreen(s *raster.Screen, b wire.Buttons, count int) error {
	p := profile.Fallback()
	if s.Profile != nil {
		p = *s.Profile
	}
	return Check(view.ParseWith(s, &p.Firmware.Layout), b, count, &p.Firmware)
}

// CheckConn checks a press against the connection's screen, counting the
// buttons it holds. A refusal because the screen was half drawn is checked
// again once the screen has settled.
func CheckConn(ctx context.Context, c *device.Conn, b wire.Buttons, count int, fw *profile.Firmware) error {
	b |= c.Held()
	if b&wire.Edit == 0 {
		return nil
	}
	if err := unmeasured(c); err != nil {
		return err
	}
	check := func() (err error) {
		c.WithScreen(func(s *raster.Screen) { err = Check(view.ParseWith(s, &fw.Layout), b, count, fw) })
		return err
	}
	err := check()
	if e, ok := err.(*Error); ok && e.unread {
		if _, werr := c.WaitSettled(ctx, 80*time.Millisecond, 600*time.Millisecond); werr != nil {
			return werr
		}
		err = check()
	}
	return err
}

// inPicker tells whether the connection's screen shows a picker.
func inPicker(c *device.Conn, fw *profile.Firmware) (in bool) {
	c.WithScreen(func(s *raster.Screen) { in = Picker(view.ParseWith(s, &fw.Layout).Kind) })
	return in
}

// Press presses a sequence of chords ('shift+right down*4 edit*2'),
// checking each against the screen first unless allowDangerous. A refused
// chord, or any error, lets go of every button, except EDIT held in a
// picker: letting go there would write the choice under its cursor, so it
// stays down and the refusal says so.
func Press(ctx context.Context, c *device.Conn, chords string, allowDangerous bool) error {
	tokens, err := device.ParseSequence(chords)
	if err != nil {
		return err
	}
	fw := c.Profile().Firmware
	for _, t := range tokens {
		if !allowDangerous && (t.Chord|c.Held())&wire.Edit != 0 {
			// The screen the press lands on, not one still being drawn.
			if _, err := c.WaitSettled(ctx, 60*time.Millisecond, 500*time.Millisecond); err != nil {
				c.Release(context.WithoutCancel(ctx))
				return err
			}
			if refused := CheckConn(ctx, c, t.Chord, t.Count, &fw); refused != nil {
				if e, ok := refused.(*Error); ok && c.Held()&wire.Edit != 0 && inPicker(c, &fw) {
					e.Reason += ". EDIT is still held, so the picker stays open: 'edit' lets go and writes " +
						"the choice under its cursor"
					return e
				}
				c.Release(context.WithoutCancel(ctx))
				return refused
			}
		}
		if err := c.PressToken(ctx, t); err != nil {
			c.Release(context.WithoutCancel(ctx))
			return err
		}
		if _, err := c.WaitSettled(ctx, 30*time.Millisecond, 300*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// Keyjazz refuses a keyjazz note where the M8 would write it into the cell
// under the cursor (a phrase's note column) instead of only playing it.
func Keyjazz(c *device.Conn, fw *profile.Firmware) (err error) {
	c.WithScreen(func(s *raster.Screen) { err = CheckKeyjazz(view.ParseWith(s, &fw.Layout), fw) })
	return err
}

// CheckKeyjazz is Keyjazz on a view already read. A cursor not found
// there counts as on the column.
func CheckKeyjazz(v view.View, fw *profile.Firmware) error {
	col, ok := fw.Safety.KeyjazzRecords[v.Kind]
	if !ok || v.CursorColumn != nil && *v.CursorColumn != col {
		return nil
	}
	if v.CursorColumn == nil {
		return &Error{Reason: fmt.Sprintf("the cursor can't be read on the %s view, where the M8 writes a keyjazz note "+
			"into the %s under the cursor: read the screen (m8_state) and try again", v.Kind, col), unread: true}
	}
	return &Error{Reason: fmt.Sprintf("on the %s view the M8 writes a keyjazz note into the %s under the cursor: "+
		"move the cursor off the %s column, or to another view, to only hear it", v.Kind, col, col)}
}

// unmeasured refuses EDIT on an M8 whose profile was never measured, unless
// omm8 was started with --unverified: its screen may be misread, and EDIT
// would then write where nobody meant.
func unmeasured(c *device.Conn) error {
	p := c.Profile()
	if p.Verified() || c.Unverified() {
		return nil
	}
	return &Error{Reason: fmt.Sprintf("refusing EDIT: omm8 has not measured this M8 (%s), so it may misread "+
		"the screen and write in the wrong place. Reading and moving work. To write anyway, start omm8 with "+
		"--unverified", strings.Join(p.Notes, "; "))}
}
