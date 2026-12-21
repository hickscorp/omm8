package audio

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jfreymuth/pulse"

	"omm8/internal/profile"
)

// Capture records an audio input through PipeWire or PulseAudio (PipeWire
// serves the PulseAudio protocol), alongside any other program recording
// it.
type Capture struct {
	// Source is the input's description, such as "M8 Analog Stereo".
	Source         string
	Rate, Channels int

	client *pulse.Client
	stream *pulse.RecordStream

	mu     sync.Mutex
	write  func([]float32)
	first  time.Time // when the first frame was recorded
	frames int
	closed bool
}

// Open finds the input dev and starts recording it. write gets the samples,
// interleaved by channel, from another goroutine; it is not called after
// Close returns.
func Open(dev profile.Audio, write func(p []float32)) (*Capture, error) {
	if dev.Source == "" {
		return nil, errors.New("this M8's profile has no audio input")
	}
	client, err := pulse.NewClient(pulse.ClientApplicationName("omm8"), pulse.ClientTimeout(3*time.Second))
	if err != nil {
		return nil, fmt.Errorf("no PipeWire or PulseAudio server answers (%v): omm8 hears the M8 through one", err)
	}
	src, err := find(client, dev.Source)
	if err != nil {
		client.Close()
		return nil, err
	}
	c := &Capture{Source: src.Name(), Rate: dev.Rate, Channels: dev.Channels, client: client, write: write}
	layout := pulse.RecordMono
	if dev.Channels == 2 {
		layout = pulse.RecordStereo
	}
	c.stream, err = client.NewRecord(pulse.Float32Writer(c.recv), pulse.RecordSource(src), layout,
		pulse.RecordSampleRate(dev.Rate), pulse.RecordLatency(0.05), pulse.RecordMediaName("omm8 listening"))
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("recording %s: %w", src.Name(), err)
	}
	c.stream.Start()
	return c, nil
}

// find is the input whose name contains name; not a monitor of an output.
func find(c *pulse.Client, name string) (*pulse.Source, error) {
	srcs, err := c.ListSources()
	if err != nil {
		return nil, fmt.Errorf("listing the audio inputs: %w", err)
	}
	var seen []string
	for _, s := range srcs {
		if strings.Contains(s.ID(), name) && !strings.HasSuffix(s.ID(), ".monitor") {
			return s, nil
		}
		seen = append(seen, s.Name())
	}
	return nil, fmt.Errorf("no audio input of the M8 (%q) in PipeWire or PulseAudio, which has: %s; is the M8 plugged in, and its audio profile not off?",
		name, strings.Join(seen, ", "))
}

// recv takes the samples the server sends.
func (c *Capture) recv(p []float32) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return len(p), nil
	}
	if c.first.IsZero() {
		// The first frame was recorded a buffer ago.
		c.first = time.Now().Add(-time.Duration(float64(len(p)/c.Channels) / float64(c.Rate) * float64(time.Second)))
	}
	c.frames += len(p) / c.Channels
	c.write(p)
	return len(p), nil
}

// Started is when the first frame was recorded; zero before any arrived.
func (c *Capture) Started() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.first
}

// Frames is how many frames arrived.
func (c *Capture) Frames() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frames
}

// Close stops recording. It returns the stream's error, if it failed.
func (c *Capture) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	err := c.stream.Error()
	c.stream.Stop()
	c.stream.Close()
	c.client.Close()
	if errors.Is(err, pulse.ErrConnectionClosed) {
		return errors.New("the PipeWire or PulseAudio server closed the connection")
	}
	return err
}

// Name is the input's description.
func (c *Capture) Name() string { return c.Source }
