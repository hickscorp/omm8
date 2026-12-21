// Package recording reads and writes omm8 recordings: every byte between
// omm8 and the M8, with when it passed and which way. Recordings are how
// omm8 is tested without a device, and how a new model is described.
//
// The format (OMM8REC1) is the magic, then records of a little-endian
// header (seconds since the start as float64, direction as a byte, length
// as uint32) followed by the bytes.
package recording

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"time"
)

// Magic starts every recording.
const Magic = "OMM8REC1"

// headSize is the record header: time (8), direction (1), length (4).
const headSize = 8 + 1 + 4

// maxRecord is the largest record accepted. Records are single reads and
// writes, so a bigger length means a corrupt file, and we must not try to
// allocate it.
const maxRecord = 16 << 20

// Direction is which way bytes went.
type Direction uint8

const (
	// FromM8 is the display stream.
	FromM8 Direction = 0
	// ToM8 is omm8's messages (buttons, enable, redraw...).
	ToM8 Direction = 1
)

// Record is one chunk of bytes, as one read or write passed them.
type Record struct {
	At   time.Duration // since the recording started
	Dir  Direction
	Data []byte
}

// Reader reads a recording.
type Reader struct {
	r *bufio.Reader
}

// NewReader checks the magic and returns a Reader.
func NewReader(r io.Reader) (*Reader, error) {
	br := bufio.NewReader(r)
	magic := make([]byte, len(Magic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != Magic {
		return nil, errors.New("not an omm8 recording")
	}
	return &Reader{r: br}, nil
}

// ErrTruncated is what Next returns when the recording ends inside a
// record: omm8 stopped between a record's header and its bytes, or the
// disk filled. The records before it are whole.
var ErrTruncated = errors.New("the recording ends in a cut record")

// Next returns the next record, or io.EOF at the end, or ErrTruncated.
func (r *Reader) Next() (Record, error) {
	var head [headSize]byte
	if _, err := io.ReadFull(r.r, head[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return Record{}, fmt.Errorf("%w (in a header): %w", ErrTruncated, err)
		}
		return Record{}, err
	}
	secs := math.Float64frombits(binary.LittleEndian.Uint64(head[0:8]))
	n := binary.LittleEndian.Uint32(head[9:13])
	if n > maxRecord {
		return Record{}, fmt.Errorf("corrupt record: length %d", n)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r.r, data); err != nil {
		return Record{}, fmt.Errorf("%w: %w", ErrTruncated, err)
	}
	return Record{
		At:   time.Duration(secs * float64(time.Second)),
		Dir:  Direction(head[8]),
		Data: data,
	}, nil
}

// Writer writes a recording. It is safe for concurrent use: the reader
// goroutine and the presses write to the same recording.
type Writer struct {
	mu    sync.Mutex
	w     io.Writer
	start time.Time
	err   error
}

// NewWriter writes the magic and starts the clock.
func NewWriter(w io.Writer) (*Writer, error) {
	if _, err := io.WriteString(w, Magic); err != nil {
		return nil, err
	}
	return &Writer{w: w, start: time.Now()}, nil
}

// Write records data going in direction dir, timed now. After an error,
// every later write returns that error (a record is never half skipped).
func (w *Writer) Write(dir Direction, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return w.err
	}
	var head [headSize]byte
	binary.LittleEndian.PutUint64(head[0:8], math.Float64bits(time.Since(w.start).Seconds()))
	head[8] = byte(dir)
	binary.LittleEndian.PutUint32(head[9:13], uint32(len(data)))
	if _, w.err = w.w.Write(head[:]); w.err == nil {
		_, w.err = w.w.Write(data)
	}
	return w.err
}

// Err is the error that stopped the recording, if one did: later writes
// were dropped, so the recording ends there.
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}
