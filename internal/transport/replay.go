package transport

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"omm8/internal/recording"
)

// Replay plays a recording back as if it were an M8: Read returns the
// M8's bytes, at their recorded pace when Realtime is set, and writes are
// kept (Sent) and otherwise ignored. It lets everything above the
// transport run without a device.
type Replay struct {
	name    string
	records []recording.Record // the M8's side only
	// Realtime plays the records at their recorded times. Set it before
	// the first Read.
	Realtime bool

	mu     sync.Mutex
	next   int       // the record Read returns next
	start  time.Time // when the first Read came, the recording's time zero
	sent   [][]byte
	closed chan struct{}
	once   sync.Once
}

// NewReplay reads a whole recording. A recording cut short gives the
// replay of the records before the cut, with an error wrapping
// recording.ErrTruncated that says so.
func NewReplay(name string, r io.Reader) (*Replay, error) {
	rr, err := recording.NewReader(r)
	if err != nil {
		return nil, err
	}
	p := &Replay{name: name, closed: make(chan struct{})}
	for {
		rec, err := rr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, recording.ErrTruncated) {
			return p, fmt.Errorf("%s: %w; replaying the M8's %d records before it", name, err, len(p.records))
		}
		if err != nil {
			return nil, err
		}
		if rec.Dir == recording.FromM8 {
			p.records = append(p.records, rec)
		}
	}
	return p, nil
}

// Name describes the replay.
func (p *Replay) Name() string { return "replay of " + p.name }

// isClosed tells whether Close was called.
func (p *Replay) isClosed() bool {
	select {
	case <-p.closed:
		return true
	default:
		return false
	}
}

// Read returns the next chunk the M8 sent; it expects a single reader, the
// connection's goroutine. A chunk larger than b comes over several reads.
// At the end of the recording it blocks until Close, like a quiet M8, and
// after Close it returns io.EOF.
func (p *Replay) Read(b []byte) (int, error) {
	// Nothing to fill: answer now, without waiting for the next record.
	if len(b) == 0 {
		return 0, nil
	}
	if p.isClosed() {
		return 0, io.EOF
	}
	p.mu.Lock()
	if p.start.IsZero() {
		p.start = time.Now()
	}
	if p.next >= len(p.records) {
		p.mu.Unlock()
		<-p.closed
		return 0, io.EOF
	}
	rec := &p.records[p.next]
	wait := time.Until(p.start.Add(rec.At))
	p.mu.Unlock()
	if p.Realtime && wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-p.closed:
			return 0, io.EOF
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := copy(b, rec.Data)
	if n < len(rec.Data) {
		rec.Data = rec.Data[n:]
	} else {
		p.next++
	}
	return n, nil
}

// Write keeps what omm8 sent; after Close it fails, as a closed port does.
func (p *Replay) Write(b []byte) (int, error) {
	if p.isClosed() {
		return 0, io.ErrClosedPipe
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, append([]byte(nil), b...))
	return len(b), nil
}

// Sent returns the messages written so far.
func (p *Replay) Sent() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.sent...)
}

// Close ends the replay and wakes a blocked Read.
func (p *Replay) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}
