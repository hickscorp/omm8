package editor

import (
	"fmt"
	"strings"

	"omm8/internal/view"
)

// The checks below run before the first press of a write, so a typo in
// its last row changes nothing instead of leaving the rows before it
// written.

// CheckSteps checks phrase steps: rows 0-F, notes, hex values 00-FF and
// effects.
func CheckSteps(steps map[int]Step) error {
	for r, s := range steps {
		if err := checkRow(r); err != nil {
			return err
		}
		if s.Note != nil {
			if n := strings.ToUpper(strings.TrimSpace(*s.Note)); n != "" && n != "OFF" {
				if _, ok := view.NoteNumber(n); !ok {
					return errorf("row %X: bad note %q (expected like C-4, C#4, OFF)", r, *s.Note)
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
	for r, c := range rows {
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
	for r, t := range rows {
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

func checkRow(r int) error {
	if r < 0 || r > 15 {
		return errorf("row %X is out of range (rows are 0-F)", r)
	}
	return nil
}

func checkHex(row int, what string, value *string) error {
	if value == nil {
		return nil
	}
	if _, err := hexArg(*value); err != nil {
		return fmt.Errorf("row %X %s: %w", row, what, err)
	}
	return nil
}

// checkFX checks up to 3 effects: a command of 3 letters or digits (the
// picker refuses one the M8 doesn't offer) and a value 00-FF.
func checkFX(row int, fx []*FX) error {
	if len(fx) > 3 {
		return errorf("row %X: %d effects (at most 3)", row, len(fx))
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
