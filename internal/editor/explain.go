package editor

import (
	"omm8/internal/explain"
	"omm8/internal/model"
	"omm8/internal/view"
)

// ExplainTable says what table number does, from v, the table as the
// screen shows it, and what omm8 has seen of its instrument's TBL.TIC and
// the project's TEMPO: no presses. False when v is not the whole table.
func (e *Editor) ExplainTable(number int, v view.View) (explain.Table, bool) {
	if v.Kind != "table" || v.Number == nil || *v.Number != number || len(v.Rows) != gridLen {
		return explain.Table{}, false
	}
	in := explain.TableIn{Instrument: e.HasInstrument(number)}
	for _, r := range v.Rows {
		in.Rows = append(in.Rows, r.Cells)
	}
	if e.model != nil {
		if in.Instrument {
			if tic, ok := e.model.Instrument(number)["TBL.TIC"]; ok {
				in.TIC = tic.Value
			}
		}
	}
	in.Tempo = e.Tempo()
	return in.Explain(e.ExplainRules()), true
}

// Tempo is the project's TEMPO as omm8 last saw it, in beats per minute;
// 0 when it hasn't seen it.
func (e *Editor) Tempo() float64 {
	if e.model == nil {
		return 0
	}
	t, ok := e.model.Get(model.ProjectKey("TEMPO"))
	if !ok {
		return 0
	}
	whole, hundredths, ok := parseTempo(t.Value)
	if !ok {
		return 0
	}
	return float64(whole) + float64(hundredths)/100
}

// TicksPerBeat is how many ticks a beat has on this M8.
func (e *Editor) TicksPerBeat() int { return e.prof.Firmware.TicksPerBeat }

// ExplainRules are this M8's facts that explanations need.
func (e *Editor) ExplainRules() explain.Rules {
	fw := e.prof.Firmware
	rules := explain.Rules{SongFX: fw.SongFX, TicksPerBeat: fw.TicksPerBeat, Help: map[string]string{}}
	for _, c := range fw.FX {
		rules.Help[c.Name] = c.Help
	}
	return rules
}
