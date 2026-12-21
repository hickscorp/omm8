// Package audio hears the M8: it records its USB audio input through
// PipeWire or PulseAudio, and measures it window by window (levels,
// clipping, silences, the spectrum in named bands, the stereo image) into a
// summary short enough for an agent to read.
package audio

import (
	"math"
	"math/cmplx"
	"time"
)

// Band is a named frequency range, in Hz.
type Band struct {
	Name     string
	Low, Top float64
}

// Bands are the ranges the spectrum is summed in, from low to high.
var Bands = []Band{
	{"sub", 20, 60},
	{"bass", 60, 250},
	{"low_mid", 250, 500},
	{"mid", 500, 2000},
	{"high_mid", 2000, 4000},
	{"presence", 4000, 6000},
	{"brilliance", 6000, 12000},
	{"air", 12000, 20000},
}

const (
	// ClipLevel is the level of a clipped sample: -0.01 dBFS. The M8 sends
	// 24-bit samples, whose largest positive value is 1 - 2^-23.
	ClipLevel = 0.999
	// MinClipRun is how many consecutive samples at ClipLevel make a clip:
	// a lone sample at full scale is a peak, a run of them is flattened.
	MinClipRun = 3
)

// Window is what one window of audio measured. Channel 0 is left and 1 is
// right; a mono input measures the same on both.
type Window struct {
	// Start is the time of its first frame, from the first frame recorded.
	Start  time.Duration
	Frames int
	// Peak is the largest absolute sample, per channel.
	Peak [2]float64
	// Sum2 is the sum of the squared samples, per channel; SumLR the sum of
	// left times right.
	Sum2  [2]float64
	SumLR float64
	// ClipRuns are the clips that reached MinClipRun samples in this window;
	// Clipped the samples in clips.
	ClipRuns [2]int
	Clipped  [2]int
	// Bands is the mean square of the mix (left plus right, halved) in each
	// of Bands; nil for a last window too short to measure (see minSpectrum).
	Bands []float64
	// Centroid is the spectrum's centre of mass, Loudest its loudest
	// frequency, LoudestPower that bin's power; all zero when silent.
	Centroid, Loudest, LoudestPower float64
}

// MeanSquare is the mean of the squared samples of channel ch.
func (w Window) MeanSquare(ch int) float64 {
	if w.Frames == 0 {
		return 0
	}
	return w.Sum2[ch] / float64(w.Frames)
}

// Analyzer measures interleaved samples as they arrive, window by window.
// It is not safe for concurrent use.
type Analyzer struct {
	rate, channels, size int
	ch                   int        // the channel of the next sample
	frame                [2]float64 // the frame being read
	mix                  []float64  // the window's mix, for the spectrum
	run                  [2]int     // the current run of samples at ClipLevel
	rail                 [2]bool    // the run is at +ClipLevel
	cur                  Window
	windows              []Window
	spec                 []complex128
	hann                 []float64
	total                int // the frames in the windows measured
}

// NewAnalyzer measures audio of rate frames a second and channels channels
// (1 or 2), in windows of window.
func NewAnalyzer(rate, channels int, window time.Duration) *Analyzer {
	size := max(1, int(float64(rate)*window.Seconds()))
	a := &Analyzer{rate: rate, channels: min(max(channels, 1), 2), size: size,
		mix: make([]float64, 0, size), spec: make([]complex128, nextPow2(size)), hann: make([]float64, size)}
	for i := range a.hann {
		a.hann[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(max(size-1, 1)))
	}
	return a
}

// Rate is the frames a second it measures.
func (a *Analyzer) Rate() int { return a.rate }

// Write measures samples, interleaved by channel. A frame may span two
// writes.
func (a *Analyzer) Write(p []float32) {
	for _, v := range p {
		a.frame[a.ch] = float64(v)
		a.ch++
		if a.ch < a.channels {
			continue
		}
		a.ch = 0
		if a.channels == 1 {
			a.frame[1] = a.frame[0]
		}
		a.add(a.frame)
	}
}

// add measures one frame.
func (a *Analyzer) add(f [2]float64) {
	w := &a.cur
	for c, v := range f {
		abs := math.Abs(v)
		w.Peak[c] = max(w.Peak[c], abs)
		w.Sum2[c] += v * v
		if abs < ClipLevel {
			a.run[c] = 0
			continue
		}
		// A run stays on one rail: from +1 to -1 is two runs.
		if a.run[c] > 0 && (v > 0) != a.rail[c] {
			a.run[c] = 0
		}
		a.rail[c] = v > 0
		a.run[c]++
		switch {
		case a.run[c] == MinClipRun:
			w.ClipRuns[c]++
			w.Clipped[c] += MinClipRun
		case a.run[c] > MinClipRun:
			w.Clipped[c]++
		}
	}
	w.SumLR += f[0] * f[1]
	a.mix = append(a.mix, (f[0]+f[1])/2)
	w.Frames++
	if w.Frames == a.size {
		a.finish()
	}
}

// finish measures the window's spectrum and starts the next window.
func (a *Analyzer) finish() {
	w := &a.cur
	n := len(a.spec)
	for i := range a.spec {
		a.spec[i] = 0
	}
	for i, v := range a.mix {
		a.spec[i] = complex(v*a.hann[i], 0)
	}
	var h2 float64 // the window's power, for a partial window too
	for _, h := range a.hann[:len(a.mix)] {
		h2 += h * h
	}
	// A last window of a few frames has no spectrum to speak of: one frame
	// has no power at all through the window (hann[0] is 0), and its bands
	// would be 0/0.
	if h2 == 0 || len(a.mix) < a.size/minSpectrum {
		w.Bands = nil
		a.next()
		return
	}
	fft(a.spec)
	w.Bands = make([]float64, len(Bands))
	binHz := float64(a.rate) / float64(n)
	// A bin's share of the mean square: one side of the spectrum, through
	// Parseval, with the window's loss of power put back.
	scale := 2 / (float64(n) * h2)
	var mags, weighted, loudest float64
	// Below Bands[0].Low is DC and what leaks of it: a pulse wave is off
	// centre, and its offset would be the loudest frequency.
	for k := int(math.Ceil(Bands[0].Low / binHz)); k < n/2; k++ {
		f := float64(k) * binHz
		m := cmplx.Abs(a.spec[k])
		p := m * m
		mags += m
		weighted += m * f
		if p > loudest {
			loudest, w.Loudest = p, f
		}
		for b, band := range Bands {
			if f >= band.Low && f < band.Top {
				w.Bands[b] += p * scale
				break
			}
		}
	}
	if mags > 0 && loudest > 0 {
		w.Centroid, w.LoudestPower = weighted/mags, loudest*scale
	} else {
		w.Loudest = 0
	}
	a.next()
}

// next keeps the window measured and starts the next one.
func (a *Analyzer) next() {
	w := &a.cur
	a.windows = append(a.windows, *w)
	a.total += w.Frames
	a.cur = Window{Start: a.duration(a.total)}
	a.mix = a.mix[:0]
}

// minSpectrum: a window shorter than 1/minSpectrum of the full one gets no
// spectrum.
const minSpectrum = 4

// duration is how long frames last.
func (a *Analyzer) duration(frames int) time.Duration {
	return time.Duration(float64(frames) / float64(a.rate) * float64(time.Second))
}

// Windows are the windows measured so far, a partial last one included
// when flush is set: then the next frame starts a new window.
func (a *Analyzer) Windows(flush bool) []Window {
	if flush && a.cur.Frames > 0 {
		a.finish()
	}
	return append([]Window(nil), a.windows...)
}

// Take returns the windows measured since the last Take and forgets them,
// for a recording that never ends.
func (a *Analyzer) Take() []Window {
	out := a.windows
	a.windows = nil
	return out
}
