package transport

import (
	"errors"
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
	name     string
	records  []recording.Record
	Realtime bool

	mu     sync.Mutex
	next   int
	start  time.Time
	sent   [][]byte
	closed chan struct{}
	once   sync.Once
}

// NewReplay reads a whole recording.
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

// Read returns the next chunk the M8 sent; it expects a single reader, the
// connection's goroutine. At the end of the recording it blocks until
// Close, like a quiet M8, then returns io.EOF.
func (p *Replay) Read(b []byte) (int, error) {
	// Nothing to fill: answer now, without waiting for the next record.
	if len(b) == 0 {
		return 0, nil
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
		select {
		case <-time.After(wait):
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

// Write keeps what omm8 sent.
func (p *Replay) Write(b []byte) (int, error) {
	select {
	case <-p.closed:
		return 0, io.ErrClosedPipe
	default:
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
