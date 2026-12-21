// Package conductor turns a timeline of events, in bars or minutes and
// seconds, into the effect commands of a conductor track: a track that
// plays no note, one bar a step (m8_docs generative 2.5). It is pure: the
// caller writes the steps.
package conductor

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Steps is how many steps a phrase has: 16 bars a phrase.
const Steps = 16

// Event is one thing that happens at a bar.
type Event struct {
	// Bar is when, counted from 1; or Time, "m:ss" from the start.
	Bar  int    `json:"bar,omitempty"`
	Time string `json:"time,omitempty"`

	TBX       string `json:"tbx,omitempty"`       // start aux table XX on the track; "00" stops it
	Volume    string `json:"volume,omitempty"`    // the main volume (VMV), hex
	Fade      *Fade  `json:"fade,omitempty"`      // the main volume, bar by bar
	Transpose *int   `json:"transpose,omitempty"` // the whole song, in semitones (TSP)
	FX        string `json:"fx,omitempty"`        // any other command, such as "SNG04"
	Stop      bool   `json:"stop,omitempty"`      // stop the conductor track (HOPFF)
}

// Fade takes the main volume from one value to another, one VMV a bar.
type Fade struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Bars is how long, or Over, "m:ss".
	Bars int    `json:"bars,omitempty"`
	Over string `json:"over,omitempty"`
}

// In is a timeline.
type In struct {
	Events []Event
	// Bars is how many bars the timeline lasts before it plays again; 0 is
	// up to its last event's phrase.
	Bars int
	// Groove is the groove that makes a step a bar, set with GRV on the
	// first step; BarTicks its ticks a step.
	Groove   int
	BarTicks int
	// TicksPerBeat and Tempo turn times into bars; Tempo 0 refuses times.
	TicksPerBeat int
	Tempo        float64
}

// Bar is what happens at one bar.
type Bar struct {
	Bar  int      `json:"bar"`            // from 1
	Time string   `json:"time,omitempty"` // "m:ss", without a tempo none
	FX   []string `json:"fx"`
}

// Plan is the conductor's steps.
type Plan struct {
	// FX are the commands of each bar, from bar 0.
	FX map[int][]string
	// Phrases is how many phrases the chain needs.
	Phrases int
	// Bars is the length of the timeline; End is the step of its HOP00,
	// after its last bar, when the last phrase ends early (-1 when none).
	Bars, End int
	// Timeline says what happens when, bar by bar.
	Timeline []string
	// Events are the same, as data, up to the last bar (without the HOP00
	// after it).
	Events []Bar
}

var (
	timeText = regexp.MustCompile(`^(\d+):([0-5]\d)$`)
	hexText  = regexp.MustCompile(`^[0-9A-F]{2}$`)
	fxText   = regexp.MustCompile(`^[A-Z0-9]{3}[0-9A-F]{2}$`)
)

// maxMinutes bounds a time, far past any timeline (256 bars).
const maxMinutes = 1024

// seconds is "m:ss" in seconds.
func seconds(t string) (int, error) {
	m := timeText.FindStringSubmatch(strings.TrimSpace(t))
	if m == nil {
		return 0, fmt.Errorf("time %q is not m:ss, such as 1:36", t)
	}
	// The bound keeps a long number from overflowing.
	min, err := strconv.Atoi(m[1])
	if err != nil || min > maxMinutes {
		return 0, fmt.Errorf("time %q is past %d minutes", t, maxMinutes)
	}
	sec, _ := strconv.Atoi(m[2])
	return min*60 + sec, nil
}

// barSeconds is how long a bar lasts.
func (in In) barSeconds() float64 {
	return float64(in.BarTicks) / float64(in.TicksPerBeat) * 60 / in.Tempo
}

// bars is t ("m:ss") in whole bars, rounded.
func (in In) bars(t string) (int, error) {
	s, err := seconds(t)
	if err != nil {
		return 0, err
	}
	if in.Tempo <= 0 {
		return 0, errors.New("times need the tempo, which omm8 hasn't seen: m8_project reads it, or give bars")
	}
	return int(float64(s)/in.barSeconds() + 0.5), nil
}

// clock is bar b's start as "m:ss", or "" without a tempo.
func (in In) clock(b int) string {
	if in.Tempo <= 0 {
		return ""
	}
	s := int(float64(b)*in.barSeconds() + 0.5)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// hexArg is a two-digit hex value, upper case.
func hexArg(v, what string, max int) (int, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if !hexText.MatchString(v) {
		return 0, fmt.Errorf("%s %q is not hex 00-%02X", what, v, max)
	}
	n, _ := strconv.ParseUint(v, 16, 8)
	if int(n) > max {
		return 0, fmt.Errorf("%s %s is above %02X", what, v, max)
	}
	return int(n), nil
}

// Make plans the timeline.
func Make(in In) (Plan, error) {
	p := Plan{FX: map[int][]string{}, End: -1}
	add := func(bar int, fx string) {
		p.FX[bar] = append(p.FX[bar], fx)
	}
	if in.BarTicks < 1 || in.BarTicks > 0xFF {
		return p, fmt.Errorf("a bar of %d ticks: a groove step is 01-FF ticks", in.BarTicks)
	}
	add(0, fmt.Sprintf("GRV%02X", in.Groove))
	last := 0
	for i, e := range in.Events {
		fail := func(err error) (Plan, error) { return p, fmt.Errorf("event %d: %w", i+1, err) }
		var bar int
		switch {
		case e.Bar != 0 && e.Time != "":
			return fail(errors.New("give bar or time, not both"))
		case e.Bar < 0:
			return fail(errors.New("bars count from 1"))
		case e.Bar > 0:
			bar = e.Bar - 1
		case e.Time != "":
			b, err := in.bars(e.Time)
			if err != nil {
				return fail(err)
			}
			bar = b
		default:
			return fail(errors.New("give bar (from 1) or time (m:ss)"))
		}
		// A chain holds Steps*Steps bars: refuse more before building them.
		if bar >= Steps*Steps {
			return fail(fmt.Errorf("bar %d: a chain holds %d phrases of %d bars, %d at most", bar+1, Steps, Steps, Steps*Steps))
		}
		n := 0
		if e.TBX != "" {
			t, err := hexArg(e.TBX, "tbx", 0xFF)
			if err != nil {
				return fail(err)
			}
			add(bar, fmt.Sprintf("TBX%02X", t))
			n++
		}
		if e.Volume != "" {
			v, err := hexArg(e.Volume, "volume", 0xFF)
			if err != nil {
				return fail(err)
			}
			add(bar, fmt.Sprintf("VMV%02X", v))
			n++
		}
		if e.Transpose != nil {
			if *e.Transpose < -128 || *e.Transpose > 127 {
				return fail(fmt.Errorf("transpose %d is not -128 to 127", *e.Transpose))
			}
			add(bar, fmt.Sprintf("TSP%02X", uint8(int8(*e.Transpose))))
			n++
		}
		if e.FX != "" {
			fx := strings.ToUpper(strings.TrimSpace(e.FX))
			if !fxText.MatchString(fx) {
				return fail(fmt.Errorf("fx %q is not a command and a hex value, such as SNG04", e.FX))
			}
			add(bar, fx)
			n++
		}
		if e.Stop {
			add(bar, "HOPFF")
			n++
		}
		end := bar
		if f := e.Fade; f != nil {
			from, err := hexArg(f.From, "fade from", 0xFF)
			if err != nil {
				return fail(err)
			}
			to, err := hexArg(f.To, "fade to", 0xFF)
			if err != nil {
				return fail(err)
			}
			length := f.Bars
			if f.Over != "" {
				if f.Bars != 0 {
					return fail(errors.New("fade: give bars or over, not both"))
				}
				if length, err = in.bars(f.Over); err != nil {
					return fail(fmt.Errorf("fade: %w", err))
				}
			}
			if length < 1 {
				return fail(errors.New("fade: it lasts at least a bar (bars, or over m:ss)"))
			}
			if bar+length >= Steps*Steps {
				return fail(fmt.Errorf("fade: it ends at bar %d: a chain holds %d phrases of %d bars, %d at most", bar+length+1, Steps, Steps, Steps*Steps))
			}
			for k := 0; k <= length; k++ {
				add(bar+k, fmt.Sprintf("VMV%02X", from+(to-from)*k/length))
			}
			end = bar + length
			n++
		}
		if n == 0 {
			return fail(errors.New("nothing happens: give tbx, volume, fade, transpose, fx or stop"))
		}
		last = max(last, end)
	}
	for bar, fx := range p.FX {
		if len(fx) > 3 {
			return p, fmt.Errorf("bar %d has %d commands (%s): a step has 3", bar+1, len(fx), strings.Join(fx, " "))
		}
	}
	p.Bars = in.Bars
	if p.Bars == 0 {
		p.Bars = (last/Steps + 1) * Steps
	} else if last >= p.Bars {
		return p, fmt.Errorf("bar %d is past the timeline's %d bars", last+1, p.Bars)
	}
	if p.Bars > Steps*Steps {
		return p, fmt.Errorf("%d bars: a chain holds %d phrases of %d bars, %d at most", p.Bars, Steps, Steps, Steps*Steps)
	}
	p.Phrases = (p.Bars + Steps - 1) / Steps
	if p.Bars%Steps != 0 && !slices.Contains(p.FX[p.Bars-1], "HOPFF") {
		// The last phrase ends early: HOP00 on the step after its last
		// bar, as a HOP step takes no time (seen on the M8, 6.6.5).
		p.End = p.Bars
		add(p.End, "HOP00")
	}
	for _, bar := range slices.Sorted(maps.Keys(p.FX)) {
		if bar < p.Bars {
			p.Events = append(p.Events, Bar{Bar: bar + 1, Time: in.clock(bar), FX: p.FX[bar]})
		}
		line := fmt.Sprintf("bar %d", bar+1)
		if c := in.clock(bar); c != "" {
			line += " (" + c + ")"
		}
		line += ": " + strings.Join(p.FX[bar], " ")
		if bar == p.End {
			line += fmt.Sprintf(" (takes no time: the timeline ends after bar %d)", p.Bars)
		}
		p.Timeline = append(p.Timeline, line)
	}
	return p, nil
}
