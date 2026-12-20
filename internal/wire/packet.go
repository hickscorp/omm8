package wire

import "fmt"

// Color is an RGB colour as the M8 sends it.
type Color struct{ R, G, B uint8 }

// String is the colour as #rrggbb.
func (c Color) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Packet is one decoded packet from the M8: DrawRect, DrawChar, Waveform,
// Joypad, SystemInfo or Unknown.
type Packet interface{ packet() }

// DrawRect fills a rectangle. A full-screen one in the background colour
// clears the screen.
type DrawRect struct {
	X, Y, W, H int
	Color      Color
}

// DrawChar draws one character at a pixel position.
type DrawChar struct {
	Char   byte
	X, Y   int
	FG, BG Color
}

// Waveform is the oscilloscope: one sample (a y position) per column.
type Waveform struct {
	Color Color
	Data  []byte
}

// Joypad is the controller state the M8 reports.
type Joypad struct{ Raw []byte }

// Version is a firmware version.
type Version struct{ Major, Minor, Patch uint8 }

// String is "major.minor.patch".
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Less tells whether v comes before w.
func (v Version) Less(w Version) bool {
	if v.Major != w.Major {
		return v.Major < w.Major
	}
	if v.Minor != w.Minor {
		return v.Minor < w.Minor
	}
	return v.Patch < w.Patch
}

// SystemInfo is the M8's answer to Enable, sent again when the font
// changes. Hardware and Font are raw bytes: the profile knows what they mean.
type SystemInfo struct {
	Hardware uint8
	Firmware Version
	Font     uint8
}

// Unknown is a packet the parser does not recognise. Counting them tells
// when a firmware changes the protocol.
type Unknown struct{ Raw []byte }

// packet marks the Packet types.
func (DrawRect) packet()   {}
func (DrawChar) packet()   {}
func (Waveform) packet()   {}
func (Joypad) packet()     {}
func (SystemInfo) packet() {}
func (Unknown) packet()    {}

// Command bytes.
const (
	cmdRect     = 0xFE
	cmdChar     = 0xFD
	cmdWaveform = 0xFC
	cmdJoypad   = 0xFB
	cmdInfo     = 0xFF
)

// Parser decodes packets. It keeps state: a rectangle may omit its colour,
// which then is the last one sent.
type Parser struct {
	lastColor Color
}

// u16 reads a little-endian 16-bit number at b[i].
func u16(b []byte, i int) int { return int(b[i]) | int(b[i+1])<<8 }

// color reads three RGB bytes at b[i].
func color(b []byte, i int) Color { return Color{b[i], b[i+1], b[i+2]} }

// Parse decodes one packet (as returned by SLIPDecoder). It never fails:
// what it cannot read comes back as Unknown.
func (p *Parser) Parse(b []byte) Packet {
	if len(b) == 0 {
		return Unknown{}
	}
	n := len(b)
	switch b[0] {
	case cmdRect:
		// 5: position; 8: + colour; 9: + size; 12: + size and colour.
		if n != 5 && n != 8 && n != 9 && n != 12 {
			break
		}
		r := DrawRect{X: u16(b, 1), Y: u16(b, 3), W: 1, H: 1, Color: p.lastColor}
		switch n {
		case 8:
			r.Color = color(b, 5)
		case 9:
			r.W, r.H = u16(b, 5), u16(b, 7)
		case 12:
			r.W, r.H = u16(b, 5), u16(b, 7)
			r.Color = color(b, 9)
		}
		p.lastColor = r.Color
		return r
	case cmdChar:
		if n == 12 {
			return DrawChar{Char: b[1], X: u16(b, 2), Y: u16(b, 4), FG: color(b, 6), BG: color(b, 9)}
		}
	case cmdWaveform:
		if n >= 4 {
			return Waveform{Color: color(b, 1), Data: b[4:]}
		}
	case cmdJoypad:
		return Joypad{Raw: b[1:]}
	case cmdInfo:
		if n >= 6 {
			return SystemInfo{Hardware: b[1], Firmware: Version{b[2], b[3], b[4]}, Font: b[5]}
		}
	}
	return Unknown{Raw: b}
}
