package audio

import (
	"math"
	"time"
)

// Floor is the lowest level reported, in dBFS: digital silence.
const Floor = -120.0

// Options tune a summary.
type Options struct {
	// SilenceDB is the level below which a channel is silent (default -60
	// dBFS), and SilenceMin how long it must stay so (default 1 s): shorter
	// rests between notes are no silence.
	SilenceDB  float64
	SilenceMin time.Duration
	// Segment is the length of the timeline's segments (default 1 s).
	Segment time.Duration
}

func (o Options) withDefaults() Options {
	if o.SilenceDB == 0 {
		o.SilenceDB = -60
	}
	if o.SilenceMin == 0 {
		o.SilenceMin = time.Second
	}
	if o.Segment == 0 {
		o.Segment = time.Second
	}
	return o
}

// Span is a stretch of time on some channels: "L", "R" or "LR".
type Span struct {
	Start, End time.Duration
	Channels   string
	// Runs and Samples count the clips of a clipping span.
	Runs, Samples int
}

// Segment is a stretch of the timeline. Levels are in dBFS over both
// channels.
type Segment struct {
	Start, End time.Duration
	RMS, Peak  float64
	// Bands are the levels of Bands, in dBFS.
	Bands []float64
	// Centroid and Loudest are in Hz, zero when silent.
	Centroid, Loudest float64
}

// Summary is what a recording measured.
type Summary struct {
	Duration time.Duration
	// Peak and RMS are per channel, in dBFS.
	Peak, RMS [2]float64
	// ClipRuns and Clipped count the clips and their samples per channel.
	ClipRuns, Clipped [2]int
	Clips             []Span
	Silences          []Span
	// Balance is the right channel's level over the left's, in dB.
	// Correlation is +1 for the same signal on both, 0 for unrelated ones,
	// -1 for one the opposite of the other (it cancels in mono); NaN when a
	// channel is silent.
	Balance, Correlation float64
	// Bands are the levels of Bands over the whole recording, in dBFS;
	// Centroid is in Hz.
	Bands    []float64
	Centroid float64
	Segments []Segment
}

// DB is a mean square in dBFS, no lower than Floor.
func DB(meanSquare float64) float64 {
	if meanSquare <= 0 {
		return Floor
	}
	return max(Floor, 10*math.Log10(meanSquare))
}

// PeakDB is a sample's absolute value in dBFS, no lower than Floor.
func PeakDB(v float64) float64 { return DB(v * v) }

// Summarize sums up windows measured at rate frames a second.
func Summarize(ws []Window, rate int, o Options) Summary {
	o = o.withDefaults()
	var s Summary
	end := func(w Window) time.Duration {
		return w.Start + time.Duration(float64(w.Frames)/float64(rate)*float64(time.Second))
	}
	var frames int
	var sum2 [2]float64
	var sumLR float64
	bands := make([]float64, len(Bands))
	var centroid, energy float64
	spectra := 0 // the windows with a spectrum
	for _, w := range ws {
		frames += w.Frames
		if w.Bands != nil {
			spectra++
		}
		for c := range 2 {
			s.Peak[c] = max(s.Peak[c], w.Peak[c])
			sum2[c] += w.Sum2[c]
			s.ClipRuns[c] += w.ClipRuns[c]
			s.Clipped[c] += w.Clipped[c]
		}
		sumLR += w.SumLR
		e := weigh(w, bands)
		centroid += w.Centroid * e
		energy += e
	}
	if len(ws) > 0 {
		s.Duration = end(ws[len(ws)-1])
	}
	for c := range 2 {
		s.Peak[c] = PeakDB(s.Peak[c])
		s.RMS[c] = DB(sum2[c] / float64(max(frames, 1)))
	}
	s.Balance = s.RMS[1] - s.RMS[0]
	s.Correlation = math.NaN()
	if sum2[0] > 0 && sum2[1] > 0 {
		s.Correlation = sumLR / math.Sqrt(sum2[0]*sum2[1])
	}
	s.Bands = levels(bands, spectra)
	if energy > 0 {
		s.Centroid = centroid / energy
	}
	s.Clips = clips(ws, end)
	s.Silences = silences(ws, end, o)
	s.Segments = segments(ws, end, o.Segment)
	return s
}

// weigh adds w's band levels to bands, and returns its energy.
func weigh(w Window, bands []float64) float64 {
	var e float64
	for b, v := range w.Bands {
		bands[b] += v
		e += v
	}
	return e
}

// levels are the mean of n windows' band levels, in dBFS.
func levels(bands []float64, n int) []float64 {
	out := make([]float64, len(bands))
	for b, v := range bands {
		out[b] = DB(v / float64(max(n, 1)))
	}
	return out
}

// clips are the stretches of consecutive windows that clipped.
func clips(ws []Window, end func(Window) time.Duration) []Span {
	var out []Span
	open := false
	for _, w := range ws {
		l, r := w.Clipped[0] > 0, w.Clipped[1] > 0
		if !l && !r {
			open = false
			continue
		}
		if !open {
			out = append(out, Span{Start: w.Start})
			open = true
		}
		sp := &out[len(out)-1]
		sp.End = end(w)
		sp.Channels = channels(sp.Channels, l, r)
		sp.Runs += w.ClipRuns[0] + w.ClipRuns[1]
		sp.Samples += w.Clipped[0] + w.Clipped[1]
	}
	return out
}

// channels adds left and right to a span's channels.
func channels(had string, l, r bool) string {
	l = l || had == "L" || had == "LR"
	r = r || had == "R" || had == "LR"
	switch {
	case l && r:
		return "LR"
	case l:
		return "L"
	case r:
		return "R"
	}
	return ""
}

// silences are the stretches where a channel stays below o.SilenceDB for
// o.SilenceMin at least, by channel: a stretch silent on both is one span
// "LR".
func silences(ws []Window, end func(Window) time.Duration, o Options) []Span {
	var per [2][]Span
	for c := range 2 {
		open := false
		for _, w := range ws {
			if DB(w.MeanSquare(c)) >= o.SilenceDB {
				open = false
				continue
			}
			if !open {
				per[c] = append(per[c], Span{Start: w.Start})
				open = true
			}
			per[c][len(per[c])-1].End = end(w)
		}
	}
	var out []Span
	long := func(sp Span) bool { return sp.End-sp.Start >= o.SilenceMin }
	for _, l := range per[0] {
		if !long(l) {
			continue
		}
		l.Channels = "L"
		for _, r := range per[1] {
			if r.Start == l.Start && r.End == l.End {
				l.Channels = "LR"
			}
		}
		out = append(out, l)
	}
	for _, r := range per[1] {
		if !long(r) {
			continue
		}
		both := false
		for _, l := range out {
			both = both || l.Channels == "LR" && l.Start == r.Start && l.End == r.End
		}
		if !both {
			r.Channels = "R"
			out = append(out, r)
		}
	}
	sortSpans(out)
	return out
}

// sortSpans sorts spans by start (few of them: insertion).
func sortSpans(s []Span) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].Start < s[j-1].Start; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// segments are the timeline: windows grouped by the segment their start
// falls in.
func segments(ws []Window, end func(Window) time.Duration, length time.Duration) []Segment {
	var out []Segment
	var frames int
	var sum2, peak, centroid, energy, loudest float64
	bands := make([]float64, len(Bands))
	n := 0
	flush := func() {
		sg := &out[len(out)-1]
		sg.RMS = DB(sum2 / float64(max(2*frames, 1)))
		sg.Peak = PeakDB(peak)
		sg.Bands = levels(bands, n)
		if energy > 0 {
			sg.Centroid = centroid / energy
		}
		frames, sum2, peak, centroid, energy, loudest, n = 0, 0, 0, 0, 0, 0, 0
		bands = make([]float64, len(Bands))
	}
	for _, w := range ws {
		k := w.Start / length
		if len(out) == 0 || out[len(out)-1].Start != k*length {
			if len(out) > 0 {
				flush()
			}
			out = append(out, Segment{Start: k * length})
		}
		sg := &out[len(out)-1]
		sg.End = end(w)
		frames += w.Frames
		sum2 += w.Sum2[0] + w.Sum2[1]
		peak = max(peak, w.Peak[0], w.Peak[1])
		e := weigh(w, bands)
		centroid += w.Centroid * e
		energy += e
		if w.Bands != nil {
			n++
		}
		if w.LoudestPower > loudest {
			loudest, sg.Loudest = w.LoudestPower, w.Loudest
		}
	}
	if len(out) > 0 {
		flush()
	}
	return out
}
