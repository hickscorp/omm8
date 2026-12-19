// Command audiostats prints the loudness (RMS dBFS), brightness (spectral
// centroid) and loudest frequency of an audio file, second by second, to
// check a recording without listening to it. It decodes with ffmpeg.
//
//	go run ./tools/dev/audiostats FILE
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"os/exec"
	"strings"
)

const rate = 22050

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: audiostats FILE")
		os.Exit(2)
	}
	raw, err := exec.Command("ffmpeg", "-loglevel", "error", "-i", os.Args[1],
		"-ac", "1", "-ar", fmt.Sprint(rate), "-f", "f32le", "-").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "audiostats: ffmpeg:", err)
		os.Exit(1)
	}
	x := make([]float64, len(raw)/4)
	for i := range x {
		x[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:])))
	}
	const n = 32768 // the FFT size: one second, zero-padded
	buf := make([]complex128, n)
	for s := 0; (s+1)*rate <= len(x); s++ {
		seg := x[s*rate : (s+1)*rate]
		var sum float64
		for i, v := range seg {
			sum += v * v
			hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(rate-1))
			buf[i] = complex(v*hann, 0)
		}
		for i := rate; i < n; i++ {
			buf[i] = 0
		}
		fft(buf)
		var mags, weighted, peak float64
		peakBin := 0
		for k := 0; k <= n/2; k++ {
			m := cmplx.Abs(buf[k])
			mags += m
			weighted += m * float64(k) * rate / n
			if m > peak {
				peak, peakBin = m, k
			}
		}
		db := 20 * math.Log10(math.Sqrt(sum/rate)+1e-12)
		fmt.Printf("%3ds %6.1f dB  centroid %6.0f Hz  peak %6.0f Hz  %s\n", s, db,
			weighted/(mags+1e-12), float64(peakBin)*rate/n, strings.Repeat("#", max(0, int(db+60)/2)))
	}
}

// fft transforms a in place; len(a) is a power of two.
func fft(a []complex128) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j |= bit
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				u, v := a[start+k], a[start+k+size/2]*wk
				a[start+k], a[start+k+size/2] = u+v, u-v
				wk *= w
			}
		}
	}
}
