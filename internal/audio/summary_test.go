package audio

import (
	"math"
	"slices"
	"testing"
	"time"
)

const rate = 44100

// signal is one channel's samples at t seconds.
type signal func(t float64) float64

func sine(freq, amp float64) signal {
	return func(t float64) float64 { return amp * math.Sin(2*math.Pi*freq*t) }
}

func silent(float64) float64 { return 0 }

// square is a square wave at full scale: every sample clips.
func square(freq float64) signal {
	return func(t float64) float64 {
		if math.Mod(t*freq, 1) < 0.5 {
			return 1
		}
		return -1
	}
}

// part is a stretch of a test clip: left and right for seconds.
type part struct {
	seconds float64
	l, r    signal
}

// clip measures parts, written in uneven chunks so frames span writes.
func clip(t *testing.T, channels int, parts ...part) Summary {
	t.Helper()
	var p []float32
	var at float64
	for _, pt := range parts {
		for i := range int(pt.seconds * rate) {
			x := at + float64(i)/rate
			p = append(p, float32(pt.l(x)))
			if channels == 2 {
				p = append(p, float32(pt.r(x)))
			}
		}
		at += pt.seconds
	}
	a := NewAnalyzer(rate, channels, 100*time.Millisecond)
	for len(p) > 0 {
		n := min(len(p), 1023)
		a.Write(p[:n])
		p = p[n:]
	}
	return Summarize(a.Windows(true), rate, Options{})
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.2f, want %.2f ± %.2f", what, got, want, tol)
	}
}

func band(name string) int {
	for i, b := range Bands {
		if b.Name == name {
			return i
		}
	}
	panic(name)
}

func TestSine(t *testing.T) {
	s := clip(t, 2, part{3, sine(440, 0.5), sine(440, 0.5)})
	near(t, "duration", s.Duration.Seconds(), 3, 0.01)
	for c := range 2 {
		near(t, "peak", s.Peak[c], -6.02, 0.05)
		near(t, "rms", s.RMS[c], -9.03, 0.05)
	}
	near(t, "low_mid", s.Bands[band("low_mid")], -9.03, 0.3)
	if b := s.Bands[band("bass")]; b > -40 { // only leakage
		t.Errorf("bass = %.1f", b)
	}
	near(t, "correlation", s.Correlation, 1, 0.001)
	near(t, "balance", s.Balance, 0, 0.01)
	near(t, "centroid", s.Centroid, 440, 60)
	if len(s.Segments) != 3 {
		t.Fatalf("segments = %d, want 3", len(s.Segments))
	}
	for _, sg := range s.Segments {
		near(t, "segment rms", sg.RMS, -9.03, 0.05)
		near(t, "loudest", sg.Loudest, 440, 6)
	}
	if len(s.Clips) != 0 || len(s.Silences) != 0 || s.ClipRuns != [2]int{} {
		t.Errorf("clips %v, silences %v on a sine", s.Clips, s.Silences)
	}
}

func TestBands(t *testing.T) {
	for _, tc := range []struct {
		freq float64
		band string
	}{{40, "sub"}, {100, "bass"}, {1000, "mid"}, {3000, "high_mid"}, {5000, "presence"}, {8000, "brilliance"}, {15000, "air"}} {
		s := clip(t, 1, part{1, sine(tc.freq, 0.5), nil})
		near(t, tc.band, s.Bands[band(tc.band)], -9.03, 0.5)
	}
}

func TestSilence(t *testing.T) {
	s := clip(t, 2,
		part{1, sine(220, 0.5), sine(220, 0.5)},
		part{2, silent, silent},
		part{1, sine(220, 0.5), sine(220, 0.5)},
		part{0.5, silent, silent}, // too short to count
		part{0.5, sine(220, 0.5), sine(220, 0.5)})
	if len(s.Silences) != 1 {
		t.Fatalf("silences = %+v, want one", s.Silences)
	}
	sp := s.Silences[0]
	if sp.Channels != "LR" {
		t.Errorf("channels = %q", sp.Channels)
	}
	// The windows where the sine stops and starts are not silent.
	near(t, "start", sp.Start.Seconds(), 1, 0.1)
	near(t, "end", sp.End.Seconds(), 3, 0.1)
	if got := s.Segments[2].RMS; got != Floor {
		t.Errorf("silent segment rms = %v", got)
	}
}

func TestDeadChannel(t *testing.T) {
	s := clip(t, 2, part{3, sine(440, 0.5), silent})
	if len(s.Silences) != 1 || s.Silences[0].Channels != "R" {
		t.Fatalf("silences = %+v, want R", s.Silences)
	}
	near(t, "start", s.Silences[0].Start.Seconds(), 0, 0)
	near(t, "end", s.Silences[0].End.Seconds(), 3, 0.01)
	if !math.IsNaN(s.Correlation) {
		t.Errorf("correlation = %v, want NaN", s.Correlation)
	}
	if s.Balance > -100 {
		t.Errorf("balance = %v", s.Balance)
	}
}

func TestPhase(t *testing.T) {
	inv := func(t float64) float64 { return -sine(440, 0.5)(t) }
	s := clip(t, 2, part{1, sine(440, 0.5), inv})
	near(t, "correlation", s.Correlation, -1, 0.001)
}

func TestClipping(t *testing.T) {
	s := clip(t, 2,
		part{1, sine(440, 0.5), sine(440, 0.5)},
		part{0.5, square(100), sine(440, 0.5)},
		part{1, sine(440, 0.5), sine(440, 0.5)})
	if len(s.Clips) != 1 {
		t.Fatalf("clips = %+v, want one", s.Clips)
	}
	c := s.Clips[0]
	if c.Channels != "L" {
		t.Errorf("channels = %q", c.Channels)
	}
	near(t, "start", c.Start.Seconds(), 1, 0.1)
	near(t, "end", c.End.Seconds(), 1.5, 0.1)
	// A 100 Hz square wave is 2 flat runs per period: 100 runs in 0.5 s.
	near(t, "runs", float64(c.Runs), 100, 2)
	near(t, "samples", float64(c.Samples), rate/2, rate/100)
	if s.ClipRuns[1] != 0 {
		t.Errorf("right clipped %d times", s.ClipRuns[1])
	}
	near(t, "peak", s.Peak[0], 0, 0.001)
}

func TestLonePeakIsNoClip(t *testing.T) {
	peak := func(t float64) float64 {
		if int(t*rate) == rate/2 {
			return 1
		}
		return 0.5 * math.Sin(2*math.Pi*440*t)
	}
	s := clip(t, 1, part{1, peak, nil})
	if len(s.Clips) != 0 {
		t.Errorf("clips = %+v", s.Clips)
	}
	near(t, "peak", s.Peak[0], 0, 0.001)
}

func TestMono(t *testing.T) {
	s := clip(t, 1, part{1, sine(440, 0.5), nil})
	near(t, "right rms", s.RMS[1], -9.03, 0.05)
	near(t, "correlation", s.Correlation, 1, 0.001)
}

func TestEmpty(t *testing.T) {
	s := Summarize(nil, rate, Options{})
	if s.Duration != 0 || len(s.Segments) != 0 || s.RMS[0] != Floor {
		t.Errorf("empty = %+v", s)
	}
}

// A signal off centre (a pulse wave's DC) is no frequency: the loudest is
// the tone's.
func TestOffset(t *testing.T) {
	off := func(t float64) float64 { return 0.4 + sine(220, 0.3)(t) }
	s := clip(t, 1, part{1, off, nil})
	for _, sg := range s.Segments {
		near(t, "loudest", sg.Loudest, 220, 6)
	}
	near(t, "centroid", s.Centroid, 220, 60)
}

// A last window of a few frames has no spectrum: one frame used to make
// every band NaN, and the answer invalid JSON.
func TestShortLastWindow(t *testing.T) {
	for _, extra := range []int{1, 2, 100} {
		a := NewAnalyzer(rate, 2, 100*time.Millisecond)
		for i := range 4410 + extra {
			v := float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/rate))
			a.Write([]float32{v, v})
		}
		ws := a.Windows(true)
		if len(ws) != 2 || ws[1].Frames != extra || ws[1].Bands != nil {
			t.Fatalf("%d frames over: %d windows, the last %+v", extra, len(ws), ws[len(ws)-1])
		}
		s := Summarize(ws, rate, Options{})
		bands := append(slices.Clone(s.Bands), s.Segments[len(s.Segments)-1].Bands...)
		for _, b := range bands {
			if math.IsNaN(b) || math.IsInf(b, 0) {
				t.Fatalf("%d frames over: bands %v", extra, bands)
			}
		}
		// The bands are the full window's: the short one counts for none.
		lm := band("low_mid")
		near(t, "low_mid", s.Bands[lm], DB(ws[0].Bands[lm]), 0.01)
	}
}
