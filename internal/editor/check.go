package editor

import (
	"fmt"
	"strings"

	"omm8/internal/view"
)

// The checks below run before the first press of a write, so a typo in
// its last row changes nothing instead of leaving the rows before it
// written. They go through the rows in order, so the error is always that
// of the first bad row.

// gridLen is the number of rows of a chain, a phrase or a table, on every
// model.
const gridLen = 16

// fxSlots is the number of effect slots of a phrase step or a table row.
const fxSlots = 3

// CheckSteps checks phrase steps: rows 0-F, notes, hex values 00-FF and
// effects.
func CheckSteps(steps map[int]Step) error {
	for _, r := range sortedKeys(steps) {
		s := steps[r]
		if err := checkRow(r); err != nil {
			return err
		}
		if s.Note != nil {
			if n := strings.ToUpper(strings.TrimSpace(*s.Note)); n != "" && n != "OFF" {
				if _, ok := view.ParseNote(n); !ok {
					return errorf("row %X: bad note %q (expected like C-4, C#4, Eb4, OFF)", r, *s.Note)
				}
			}
		}
		for _, f := range []struct {
			what  string
			value *string
		}{{"volume", s.Volume}, {"instrument", s.Instrument}} {
			if err := checkHex(r, f.what, f.value); err != nil {
				return err
			}
		}
		if err := checkFX(r, s.FX); err != nil {
			return err
		}
	}
	return nil
}

// CheckChainRows checks chain rows: rows 0-F, phrases and transposes 00-FF.
func CheckChainRows(rows map[int]ChainRow) error {
	for _, r := range sortedKeys(rows) {
		c := rows[r]
		if err := checkRow(r); err != nil {
			return err
		}
		if err := checkHex(r, "phrase", c.Phrase); err != nil {
			return err
		}
		if err := checkHex(r, "transpose", c.Transpose); err != nil {
			return err
		}
	}
	return nil
}

// CheckTableRows checks table rows: rows 0-F, hex values and effects.
func CheckTableRows(rows map[int]TableRow) error {
	for _, r := range sortedKeys(rows) {
		t := rows[r]
		if err := checkRow(r); err != nil {
			return err
		}
		if err := checkHex(r, "transpose", t.Transpose); err != nil {
			return err
		}
		if err := checkHex(r, "volume", t.Volume); err != nil {
			return err
		}
		if err := checkFX(r, t.FX); err != nil {
			return err
		}
	}
	return nil
}

// checkRow refuses a row outside a chain, phrase or table.
func checkRow(r int) error {
	if r < 0 || r >= gridLen {
		return errorf("row %X is out of range (rows are 0-F)", r)
	}
	return nil
}

// checkHex refuses a value of row that is not hex 00-FF; what names the
// column. nil (left alone) and "" (cleared) pass.
func checkHex(row int, what string, value *string) error {
	if value == nil {
		return nil
	}
	if _, err := hexArg(*value); err != nil {
		return fmt.Errorf("row %X %s: %w", row, what, err)
	}
	return nil
}

// checkFX checks up to fxSlots effects: a command of 3 letters or digits (the
// picker refuses one the M8 doesn't offer) and a value 00-FF.
func checkFX(row int, fx []*FX) error {
	if len(fx) > fxSlots {
		return errorf("row %X: %d effects (at most %d)", row, len(fx), fxSlots)
	}
	for i, f := range fx {
		if f == nil {
			continue
		}
		cmd := strings.ToUpper(strings.TrimSpace(f.Command))
		if cmd == "" {
			continue
		}
		if len(cmd) != 3 || strings.Trim(cmd, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
			return errorf("row %X fx%d: bad command %q (three letters, like ARP)", row, i+1, f.Command)
		}
		if _, err := hexArg(f.Value); err != nil || strings.TrimSpace(f.Value) == "" {
			return errorf("row %X fx%d: value %q is not hex 00-FF", row, i+1, f.Value)
		}
	}
	return nil
}

// checkVolumes refuses a volume above the firmware's highest before
// anything is pressed: the M8 stops there, and the cell would be left at
// its highest. vols are the volumes by row; nil ones are not set.
func (e *Editor) checkVolumes(vols map[int]*string) error {
	top := e.prof.Firmware.Edit.MaxVolume
	if top == 0 {
		return nil
	}
	for _, r := range sortedKeys(vols) {
		if v := vols[r]; v != nil && strings.TrimSpace(*v) != "" {
			if n, err := hexArg(*v); err == nil && n != nil && *n > top {
				return errorf("row %X: volume %s is above %02X, the highest the M8 takes", r, strings.ToUpper(*v), top)
			}
		}
	}
	return nil
}

// stepVolumes are the volumes of phrase steps, by row.
func stepVolumes(steps map[int]Step) map[int]*string {
	out := map[int]*string{}
	for r, s := range steps {
		out[r] = s.Volume
	}
	return out
}

// tableVolumes are the volumes of table rows, by row.
func tableVolumes(rows map[int]TableRow) map[int]*string {
	out := map[int]*string{}
	for r, t := range rows {
		out[r] = t.Volume
	}
	return out
}
