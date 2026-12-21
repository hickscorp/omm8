package conductor

import (
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

// The brief's own example, at 120 BPM (a bar of 96 ticks is 2 s): table 81
// at 0:08, a fade from 1:36 over 32 s, and the end at 2:08.
func TestTimeline(t *testing.T) {
	p, err := Make(In{
		Events: []Event{
			{Time: "0:08", TBX: "81"},
			{Time: "1:36", Fade: &Fade{From: "E0", To: "00", Over: "0:32"}},
			{Time: "2:08", Stop: true, FX: "RMX00"},
		},
		Groove: 0x1F, BarTicks: 96, TicksPerBeat: 24, Tempo: 120,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Timeline, "\n")
	for _, want := range []string{
		"bar 1 (0:00): GRV1F",
		"bar 5 (0:08): TBX81",
		"bar 49 (1:36): VMVE0",
		"bar 50 (1:38): VMVD2",
		"bar 65 (2:08): VMV00 RMX00 HOPFF",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if p.Bars != 80 || p.Phrases != 5 || p.End != -1 {
		t.Errorf("bars %d, phrases %d, end %d", p.Bars, p.Phrases, p.End)
	}
}

// A timeline of 20 bars ends its second phrase with a HOP00 on the step
// after bar 20: a HOP step takes no time (seen on the M8, 6.6.5), so on bar
// 20 it would cut that bar.
func TestLength(t *testing.T) {
	p, err := Make(In{Events: []Event{{Bar: 9, Transpose: ptr(-12)}}, Bars: 20, Groove: 1, BarTicks: 96, TicksPerBeat: 24})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Timeline, "\n")
	if got != "bar 1: GRV01\nbar 9: TSPF4\nbar 21: HOP00 (takes no time: the timeline ends after bar 20)" || p.Phrases != 2 || p.End != 20 {
		t.Errorf("%s\nphrases %d end %d", got, p.Phrases, p.End)
	}
	if last := p.Events[len(p.Events)-1]; last.Bar != 9 {
		t.Errorf("events end at %+v, want bar 9", last)
	}
	// The last bar may hold 3 commands: the HOP has a step of its own.
	if _, err := Make(In{Events: []Event{{Bar: 20, TBX: "81", Volume: "80", Transpose: ptr(1)}}, Bars: 20, Groove: 1, BarTicks: 96, TicksPerBeat: 24}); err != nil {
		t.Errorf("3 commands on the last bar: %v", err)
	}
	// A stop on the last bar needs no HOP.
	p, _ = Make(In{Events: []Event{{Bar: 20, Stop: true}}, Bars: 20, Groove: 1, BarTicks: 96, TicksPerBeat: 24})
	if p.End != -1 || strings.Contains(strings.Join(p.Timeline, " "), "HOP00") {
		t.Errorf("a stop on bar 20: end %d, %v", p.End, p.Timeline)
	}
}

func TestRefused(t *testing.T) {
	base := In{Groove: 1, BarTicks: 96, TicksPerBeat: 24}
	for _, c := range []struct {
		in   In
		want string
	}{
		{In{Events: []Event{{Time: "0:08", TBX: "81"}}}, "a bar of 0 ticks"},
		{In{Events: []Event{{Time: "0:08", TBX: "81"}}, Groove: 1, BarTicks: 96, TicksPerBeat: 24}, "event 1: times need the tempo"},
		{In{Events: []Event{{Bar: 2}}}, "event 1: nothing happens"},
		{In{Events: []Event{{TBX: "81"}}}, "give bar (from 1) or time"},
		{In{Events: []Event{{Bar: 2, Time: "0:02", TBX: "81"}}}, "not both"},
		{In{Events: []Event{{Bar: 2, TBX: "8"}}}, `tbx "8" is not hex`},
		{In{Events: []Event{{Bar: 2, FX: "SNG"}}}, `fx "SNG" is not a command`},
		{In{Events: []Event{{Bar: 2, Fade: &Fade{From: "E0", To: "00"}}}}, "fade: it lasts at least a bar"},
		{In{Events: []Event{{Bar: 1, TBX: "81", Volume: "80", Transpose: ptr(2)}}}, "bar 1 has 4 commands (GRV01 TBX81 VMV80 TSP02)"},
		{In{Events: []Event{{Bar: 30, TBX: "81"}}, Bars: 20}, "bar 30 is past the timeline's 20 bars"},
		{In{Events: []Event{{Bar: 300, TBX: "81"}}}, "a chain holds 16 phrases of 16 bars, 256 at most"},
		// Refused before a VMV is built for each bar.
		{In{Events: []Event{{Bar: 1, Fade: &Fade{From: "E0", To: "00", Bars: 2_000_000_000}}}}, "fade: it ends at bar 2000000001: a chain holds"},
		{In{Events: []Event{{Bar: 2_000_000_000, TBX: "81"}}}, "bar 2000000000: a chain holds"},
		{In{Events: []Event{{Time: "99999999999999999999:00", TBX: "81"}}, Tempo: 120}, "is past 1024 minutes"},
	} {
		in := c.in
		if in.BarTicks == 0 && !strings.Contains(c.want, "ticks") {
			in.Groove, in.BarTicks, in.TicksPerBeat = base.Groove, base.BarTicks, base.TicksPerBeat
		}
		if _, err := Make(in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.in, err, c.want)
		}
	}
}
