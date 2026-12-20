package wire

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// rect is a draw-rectangle packet with its size and colour.
func rect(x, y, w, h int, c Color) []byte {
	b := []byte{cmdRect}
	for _, v := range []int{x, y, w, h} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	return append(b, c.R, c.G, c.B)
}

// Packets survive SLIP framing, however the stream is split.
func TestSLIPRoundTrip(t *testing.T) {
	packets := [][]byte{
		{0xFD, 'A', 0xC0, 0xDB, 1},
		{0xFF, 3, 6, 6, 5, 1},
		{0xDB, 0xDC, 0xDD, 0xC0},
	}
	var stream []byte
	for _, p := range packets {
		stream = append(stream, SLIPEncode(p)...)
	}
	// Odd chunk sizes exercise packets and escapes split across reads.
	for _, chunk := range []int{1, 2, 3, 7, len(stream)} {
		var d SLIPDecoder
		var got [][]byte
		for i := 0; i < len(stream); i += chunk {
			got = append(got, d.Feed(stream[i:min(i+chunk, len(stream))])...)
		}
		if len(got) != len(packets) {
			t.Fatalf("chunk %d: %d packets, want %d", chunk, len(got), len(packets))
		}
		for i := range packets {
			if !bytes.Equal(got[i], packets[i]) {
				t.Errorf("chunk %d packet %d: % x, want % x", chunk, i, got[i], packets[i])
			}
		}
	}
}

// Two END bytes in a row make no packet.
func TestSLIPSkipsEmptyPackets(t *testing.T) {
	var d SLIPDecoder
	if got := d.Feed([]byte{0xC0, 0xC0, 0xFB, 1, 0xC0}); len(got) != 1 {
		t.Fatalf("got %d packets, want 1", len(got))
	}
}

// Rectangles of every length parse, and keep the last colour.
func TestParseRects(t *testing.T) {
	red := Color{255, 0, 0}
	var p Parser
	full := p.Parse(rect(1, 2, 3, 4, red)).(DrawRect)
	if full != (DrawRect{1, 2, 3, 4, red}) {
		t.Fatalf("12 bytes: %+v", full)
	}
	// 9 bytes: size, no colour: the last colour.
	sized := p.Parse(rect(5, 6, 7, 8, red)[:9]).(DrawRect)
	if sized != (DrawRect{5, 6, 7, 8, red}) {
		t.Fatalf("9 bytes: %+v", sized)
	}
	// 8 bytes: a pixel with a colour.
	blue := Color{0, 0, 255}
	px := p.Parse(append(rect(9, 10, 0, 0, blue)[:5], blue.R, blue.G, blue.B)).(DrawRect)
	if px != (DrawRect{9, 10, 1, 1, blue}) {
		t.Fatalf("8 bytes: %+v", px)
	}
	// 5 bytes: a pixel in the last colour.
	if got := p.Parse(rect(11, 12, 0, 0, red)[:5]).(DrawRect); got != (DrawRect{11, 12, 1, 1, blue}) {
		t.Fatalf("5 bytes: %+v", got)
	}
	if _, ok := p.Parse(rect(0, 0, 0, 0, red)[:6]).(Unknown); !ok {
		t.Fatal("a 6-byte rect should be Unknown")
	}
}

// Characters, the oscilloscope and SystemInfo parse; an unknown command
// is Unknown.
func TestParseOthers(t *testing.T) {
	var p Parser
	c := p.Parse([]byte{0xFD, 'Q', 12, 0, 28, 0, 1, 2, 3, 4, 5, 6}).(DrawChar)
	if c != (DrawChar{'Q', 12, 28, Color{1, 2, 3}, Color{4, 5, 6}}) {
		t.Fatalf("char: %+v", c)
	}
	info := p.Parse([]byte{0xFF, 3, 6, 6, 5, 1}).(SystemInfo)
	if info != (SystemInfo{3, Version{6, 6, 5}, 1}) {
		t.Fatalf("info: %+v", info)
	}
	w := p.Parse([]byte{0xFC, 9, 8, 7, 1, 2}).(Waveform)
	if w.Color != (Color{9, 8, 7}) || !bytes.Equal(w.Data, []byte{1, 2}) {
		t.Fatalf("waveform: %+v", w)
	}
	if _, ok := p.Parse([]byte{0x42}).(Unknown); !ok {
		t.Fatal("unknown command")
	}
}

// Versions compare by major, then minor, then patch.
func TestVersionLess(t *testing.T) {
	cases := []struct {
		a, b Version
		less bool
	}{
		{Version{6, 2, 0}, Version{6, 6, 5}, true},
		{Version{6, 6, 5}, Version{6, 6, 5}, false},
		{Version{7, 0, 0}, Version{6, 9, 9}, false},
		{Version{6, 6, 4}, Version{6, 6, 5}, true},
	}
	for _, c := range cases {
		if got := c.a.Less(c.b); got != c.less {
			t.Errorf("%s < %s = %v", c.a, c.b, got)
		}
	}
}

// Chords parse from names and short forms, and print back.
func TestChords(t *testing.T) {
	b, err := ParseChord("Shift+UP")
	if err != nil || b != Shift|Up {
		t.Fatalf("got %v, %v", b, err)
	}
	if b.String() != "shift+up" {
		t.Fatalf("name %q", b.String())
	}
	if (Edit | Option | Right).String() != "edit+option+right" {
		t.Fatal((Edit | Option | Right).String())
	}
	for _, bad := range []string{"", "shift+jump", "+"} {
		if _, err := ParseChord(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	if Buttons(0).String() != "none" {
		t.Fatal("none")
	}
}

// The messages to the M8 are the bytes m8c sends.
func TestMessages(t *testing.T) {
	if !bytes.Equal(Controller(Shift|Up), []byte{'C', 0x50}) {
		t.Fatalf("controller % x", Controller(Shift|Up))
	}
	if !bytes.Equal(Keyjazz(60, 200), []byte{'K', 60, 0x7F}) {
		t.Fatalf("keyjazz % x", Keyjazz(60, 200))
	}
	if !bytes.Equal(KeyjazzOff(), []byte{'K', 0xFF, 0}) {
		t.Fatal("keyjazz off")
	}
}
