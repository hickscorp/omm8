package profile

import (
	"fmt"
	"image"
	"slices"
	"time"
)

// HardwareID is the hardware byte of SystemInfo.
type HardwareID uint8

// Known hardware IDs.
const (
	Headless HardwareID = 0
	Beta     HardwareID = 1
	Model01  HardwareID = 2
	Model02  HardwareID = 3
)

// USBID is a USB vendor and product ID.
type USBID struct{ Vendor, Product uint16 }

// String is the ID as vendor:product in hex, as lsusb shows it.
func (u USBID) String() string { return fmt.Sprintf("%04x:%04x", u.Vendor, u.Product) }

// teensy is the USB ID of the Teensy-based M8s (Model:01, Model:02, headless).
var teensy = USBID{0x16c0, 0x048a}

// Hardware describes one M8 model, or a clone.
type Hardware struct {
	ID   HardwareID
	Name string
	// Screen is the display size in pixels. Zero when unknown: the screen
	// is then read as the fallback profile's (see raster.ConfigFor).
	Screen image.Point
	// USB IDs its serial port and MIDI device show.
	USB []USBID
	// MIDIName is the name of its ALSA sound card.
	MIDIName string
	// Audio is its USB audio input, as PipeWire or PulseAudio list it.
	Audio Audio
	// Fonts it has, by the font byte of SystemInfo.
	Fonts  []Font
	Cursor Cursor
	Press  Timing
	// Waits are how long omm8 waits for the screen, by purpose.
	Waits Waits
	// OwnButtons: the player can press buttons on the device itself, which
	// omm8 does not see (it infers them from the screen). A headless M8 has
	// none: its player goes through omm8's bridge.
	OwnButtons bool
	// MIDI: the device has USB MIDI.
	MIDI bool
	// Verified: measured on a device, with recordings in testdata.
	Verified bool
}

// Audio is a USB audio input: the M8's mix, as the host records it.
type Audio struct {
	// Source is part of the source's name (from its USB vendor and product
	// strings), as in alsa_input.usb-Dirtywave_M8_<serial>.analog-stereo.
	// The monitor of the M8's output never matches.
	Source string
	// Rate and Channels are the format omm8 records in.
	Rate, Channels int
}

// m8Audio is the M8's USB audio input, measured on the Model:02: 44.1 kHz
// stereo, 24-bit.
var m8Audio = Audio{Source: "Dirtywave_M8", Rate: 44100, Channels: 2}

// Font is a character grid: column = (x - Origin.X) / Cell.X, and the same
// for rows. A zero Cell means unknown: the grid is inferred from the
// positions the M8 draws at.
type Font struct {
	ID     uint8
	Name   string
	Cell   image.Point
	Origin image.Point
	// Glyph is where a character's pixels are, from the position the M8
	// draws it at: rectangles are drawn at their position, characters
	// lower. Empty means unknown: the web UI then fills the cell.
	Glyph image.Rectangle
}

// CursorStyle is a way the M8 draws its cursor.
type CursorStyle int

const (
	// CursorBrackets: four corner brackets drawn with tiny rectangles,
	// animated by redrawing them in fading colours (Model:02, firmware 6).
	CursorBrackets CursorStyle = iota
	// CursorBackground: characters drawn on a highlight background.
	CursorBackground
)

// Cursor tells how to find the cursor.
type Cursor struct {
	// Styles to look for, all of them: the cursor is what any one finds.
	Styles []CursorStyle
	// Bar is the size of the bars of a bracket corner.
	Bar image.Point
	// TinyArea: background rectangles up to this many pixels erase cursor
	// corners, never text, and are not screen activity.
	TinyArea int
	// Flicker: a character that goes back within Flicker to what it showed
	// before its last change is animated, not changed (the phrase view's
	// cursor row marker flips between two colours twice a frame during
	// playback), and is not screen activity.
	Flicker time.Duration
}

// Timing of button presses. The M8 reads the remote buttons about once per
// frame: shorter holds get missed.
type Timing struct {
	Hold, Gap time.Duration
}

// font returns the description of a font ID.
func (h Hardware) font(id uint8) (Font, bool) {
	for _, f := range h.Fonts {
		if f.ID == id {
			return f, true
		}
	}
	return Font{}, false
}

// clone copies the slices, so a patch can change a resolved profile without
// touching the registry.
func (h Hardware) clone() Hardware {
	h.USB = slices.Clone(h.USB)
	h.Fonts = slices.Clone(h.Fonts)
	h.Cursor.Styles = slices.Clone(h.Cursor.Styles)
	return h
}

// The cursor and timing measured on the Model:02, also the guess for the
// others until they are measured.
var (
	bracketCursor = Cursor{
		Styles:   []CursorStyle{CursorBrackets, CursorBackground},
		Bar:      image.Pt(3, 1),
		TinyArea: 3,
		Flicker:  40 * time.Millisecond,
	}
	// 15 ms holds were missed one time in three; 25-30 ms were reliable.
	frameTiming = Timing{Hold: 30 * time.Millisecond, Gap: 20 * time.Millisecond}
)

// model02 was measured on firmware 6.2.0 and 6.6.5, with the large font.
var model02 = Hardware{
	ID:       Model02,
	Name:     "M8 Model:02",
	Screen:   image.Pt(480, 320),
	USB:      []USBID{teensy},
	MIDIName: "M8",
	Audio:    m8Audio,
	Fonts: []Font{
		// A 10x10 glyph 4 pixels below the character's position, as m8c
		// draws the font (text_offset_y 4); recordings agree: the cursor's
		// brackets around a value on row y run from y+1 to y+17, one pixel
		// clear of the glyphs above and below.
		{ID: 1, Name: "large", Cell: image.Pt(12, 14), Glyph: image.Rect(0, 4, 10, 14)},
	},
	Cursor:     bracketCursor,
	Press:      frameTiming,
	Waits:      frameWaits,
	OwnButtons: true,
	MIDI:       true,
	Verified:   true,
}

// model01, the original M8: not measured yet. Its fonts are unknown, so the
// grid is inferred.
var model01 = Hardware{
	ID:         Model01,
	Name:       "M8 Model:01",
	Screen:     image.Pt(320, 240),
	USB:        []USBID{teensy},
	MIDIName:   "M8",
	Audio:      m8Audio,
	Cursor:     bracketCursor,
	Press:      frameTiming,
	Waits:      frameWaits,
	OwnButtons: true,
	MIDI:       true,
}

// headless is the M8 firmware on a bare Teensy (and the clones built on
// it): no screen and no buttons of its own. Not measured yet.
var headless = Hardware{
	ID:       Headless,
	Name:     "M8 Headless",
	Screen:   image.Pt(320, 240),
	USB:      []USBID{teensy},
	MIDIName: "M8",
	Audio:    m8Audio,
	Cursor:   bracketCursor,
	Press:    frameTiming,
	Waits:    frameWaits,
	MIDI:     true,
}

// beta is the beta M8. Not measured.
var beta = Hardware{
	ID:         Beta,
	Name:       "M8 Beta",
	Screen:     image.Pt(320, 240),
	USB:        []USBID{teensy},
	MIDIName:   "M8",
	Audio:      m8Audio,
	Cursor:     bracketCursor,
	Press:      frameTiming,
	Waits:      frameWaits,
	OwnButtons: true,
	MIDI:       true,
}

// unknownHardware stands for a hardware ID omm8 has never heard of.
func unknownHardware(id HardwareID) Hardware {
	return Hardware{
		ID:     id,
		Name:   fmt.Sprintf("unknown M8 (hardware %d)", id),
		Cursor: bracketCursor,
		Press:  frameTiming,
		Waits:  frameWaits,
		// Assume the player has buttons: omm8 then watches for them.
		OwnButtons: true,
	}
}
