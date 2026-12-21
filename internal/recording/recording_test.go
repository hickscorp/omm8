package recording

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"

	"omm8/internal/wire"
)

// Records read back as written.
func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(ToM8, []byte("E")); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(FromM8, []byte{0xC0, 1, 2}); err != nil {
		t.Fatal(err)
	}
	r, err := NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Record{{Dir: ToM8, Data: []byte("E")}, {Dir: FromM8, Data: []byte{0xC0, 1, 2}}} {
		got, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		if got.Dir != want.Dir || !bytes.Equal(got.Data, want.Data) || got.At < 0 {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if _, err := r.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("end: %v", err)
	}
}

// A file without the magic is refused.
func TestNotARecording(t *testing.T) {
	if _, err := NewReader(bytes.NewReader([]byte("OMM8REC0"))); err == nil {
		t.Fatal("wrong magic accepted")
	}
}

// A real Model:02 session decodes to the packet count and SystemInfo it
// is known to have.
func TestModel02Session(t *testing.T) {
	f, err := os.Open("../../testdata/recordings/model02/build-song-to-table.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var dec wire.SLIPDecoder
	var parser wire.Parser
	var packets, unknown int
	var infos []wire.SystemInfo
	for {
		rec, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if rec.Dir != FromM8 {
			continue
		}
		for _, p := range dec.Feed(rec.Data) {
			packets++
			switch pkt := parser.Parse(p).(type) {
			case wire.SystemInfo:
				infos = append(infos, pkt)
			case wire.Unknown:
				unknown++
			}
		}
	}
	if packets != 6549 {
		t.Errorf("%d packets, want 6549", packets)
	}
	if unknown != 0 {
		t.Errorf("%d unknown packets", unknown)
	}
	want := wire.SystemInfo{Hardware: 3, Firmware: wire.Version{Major: 6, Minor: 2}, Font: 1}
	if len(infos) == 0 || infos[0] != want {
		t.Errorf("system info %+v, want %+v", infos, want)
	}
}

// A corrupt length must be an error, not a huge allocation.
func TestReaderRejectsHugeRecord(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString(Magic)
	head := make([]byte, headSize)
	binary.LittleEndian.PutUint32(head[9:13], 0xFFFFFFFF)
	buf.Write(head)
	r, err := NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Next(); err == nil {
		t.Fatal("expected an error for a 4 GiB record")
	}
}

// A recording cut inside a record ends in ErrTruncated, after the whole
// records before the cut; a Writer that failed says why.
func TestTruncatedAndFailed(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.Write(FromM8, []byte{1, 2, 3}); err != nil {
			t.Fatal(err)
		}
	}
	if w.Err() != nil {
		t.Fatal(w.Err())
	}
	whole := buf.Bytes()
	for _, cut := range []int{len(whole) - 1, len(whole) - 3 - 5} { // in the bytes, in the header
		r, err := NewReader(bytes.NewReader(whole[:cut]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Next(); err != nil {
			t.Fatalf("cut at %d: the first record: %v", cut, err)
		}
		if _, err := r.Next(); !errors.Is(err, ErrTruncated) {
			t.Errorf("cut at %d: %v, want ErrTruncated", cut, err)
		}
	}
	w = &Writer{w: failing{}}
	if w.Write(ToM8, []byte("E")) == nil || w.Err() == nil {
		t.Error("a failed write left no error")
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("disk full") }
