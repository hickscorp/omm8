// Package wire is the M8 remote display protocol, as m8c implements it.
//
// M8 to host: SLIP-framed packets, the first byte being the command:
//
//	0xFE  draw rectangle  (5, 8, 9 or 12 bytes; the colour is kept when omitted)
//	0xFD  draw character  (12 bytes)
//	0xFC  oscilloscope    (4 + N bytes)
//	0xFB  joypad state    (3 bytes)
//	0xFF  system info     (6 bytes)
//
// Host to M8: raw (not SLIP) messages:
//
//	'C' <state>          button state, a bitmask
//	'K' <note> <vel>     keyjazz (note 0xFF is note off)
//	'E' / 'R' / 'D'      enable display, redraw, disconnect
//
// The package does no I/O and knows nothing about models: what a packet
// means for one M8 or another is the profile's business.
package wire

// SLIP framing bytes.
const (
	slipEnd    = 0xC0
	slipEsc    = 0xDB
	slipEscEnd = 0xDC
	slipEscEsc = 0xDD
)

// SLIPDecoder turns a byte stream into packets. Feed it bytes as they come:
// a packet split across reads is kept until its end arrives.
type SLIPDecoder struct {
	buf []byte
	esc bool
}

// Feed decodes data and returns the packets it completed. Empty packets
// (two END bytes in a row) are skipped. The returned slices are new.
func (d *SLIPDecoder) Feed(data []byte) [][]byte {
	var out [][]byte
	for _, b := range data {
		switch {
		case b == slipEnd:
			if d.esc { // a dangling escape: keep it
				d.buf = append(d.buf, slipEsc)
			}
			if len(d.buf) > 0 {
				out = append(out, d.buf)
				d.buf = nil
			}
			d.esc = false
		case d.esc:
			d.esc = false
			switch b {
			case slipEscEnd:
				d.buf = append(d.buf, slipEnd)
			case slipEscEsc:
				d.buf = append(d.buf, slipEsc)
			default: // not a valid escape: keep both bytes
				d.buf = append(d.buf, slipEsc, b)
			}
		case b == slipEsc:
			d.esc = true
		default:
			d.buf = append(d.buf, b)
		}
	}
	return out
}

// SLIPEncode frames one packet, the way the M8 sends it. Used by tests and
// by the bridge, which passes the display stream on to m8c.
func SLIPEncode(p []byte) []byte {
	out := make([]byte, 0, len(p)+2)
	for _, b := range p {
		switch b {
		case slipEnd:
			out = append(out, slipEsc, slipEscEnd)
		case slipEsc:
			out = append(out, slipEsc, slipEscEsc)
		default:
			out = append(out, b)
		}
	}
	return append(out, slipEnd)
}
