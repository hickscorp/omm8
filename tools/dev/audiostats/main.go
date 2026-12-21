// Command audiostats measures an audio file as m8_listen measures the M8:
// levels, clipping, silences and the spectrum, second by second, to check a
// recording without listening to it. It decodes with ffmpeg.
//
//	go run ./tools/dev/audiostats FILE
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"

	"omm8/internal/audio"
)

const rate = 44100

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: audiostats FILE")
		os.Exit(2)
	}
	raw, err := exec.Command("ffmpeg", "-loglevel", "error", "-i", os.Args[1],
		"-ac", "2", "-ar", fmt.Sprint(rate), "-f", "f32le", "-").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "audiostats: ffmpeg:", err)
		os.Exit(1)
	}
	p := make([]float32, len(raw)/4)
	for i := range p {
		p[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
	}
	a := audio.NewAnalyzer(rate, 2, 100*time.Millisecond)
	a.Write(p)
	s := audio.Summarize(a.Windows(true), rate, audio.Options{})
	fmt.Printf("%.1f s  peak L %.1f R %.1f dBFS  rms L %.1f R %.1f dBFS  balance %+.1f dB  correlation %.2f\n",
		s.Duration.Seconds(), s.Peak[0], s.Peak[1], s.RMS[0], s.RMS[1], s.Balance, s.Correlation)
	for _, c := range s.Clips {
		fmt.Printf("clipping %s  %.1f-%.1f s  %d runs\n", c.Channels, c.Start.Seconds(), c.End.Seconds(), c.Runs)
	}
	for _, sp := range s.Silences {
		fmt.Printf("silent %s  %.1f-%.1f s\n", sp.Channels, sp.Start.Seconds(), sp.End.Seconds())
	}
	var names []string
	for _, b := range audio.Bands {
		names = append(names, fmt.Sprintf("%6.6s", b.Name))
	}
	fmt.Printf("%4s %6s %8s %8s  %s\n", "s", "rms", "centroid", "loudest", strings.Join(names, " "))
	for _, sg := range s.Segments {
		var bands []string
		for _, v := range sg.Bands {
			bands = append(bands, fmt.Sprintf("%6.0f", v))
		}
		fmt.Printf("%4.0f %6.1f %8.0f %8.0f  %s  %s\n", sg.Start.Seconds(), sg.RMS, sg.Centroid, sg.Loudest,
			strings.Join(bands, " "), strings.Repeat("#", max(0, int(sg.RMS+60)/2)))
	}
}
