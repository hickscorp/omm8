// Package profile holds everything omm8 knows that depends on the M8 it
// talks to: the hardware model, the firmware version and the font. No other
// package may hold a screen coordinate, a timing or a firmware quirk: they
// read a resolved Profile.
//
// A Profile is resolved from the M8's SystemInfo packet, at connection and
// each time that packet changes (the player can switch fonts at any time).
// Resolve always returns a profile. What omm8 has not measured on a device
// is filled from the nearest description and listed in Notes, and the
// profile is then not Verified: reading works, writing is refused unless
// the user allows it, since a wrong layout makes presses land on the wrong
// cell.
//
// Adding a model: record a tour of its views (--record on omm8 press, serve or bridge) into
// testdata/recordings/<model>/, describe its hardware, firmware or font
// (or a Patch, for a quirk), and let the recording's golden files test it.
package profile

import (
	"fmt"
	"slices"

	"omm8/internal/wire"
)

// Profile is what omm8 knows about the connected M8.
type Profile struct {
	Hardware Hardware
	Firmware Firmware
	Font     Font
	// Version is the firmware version the M8 reported; Firmware is the
	// description used for it.
	Version wire.Version
	// Patches applied, by name.
	Patches []string
	// Notes says what was not measured on a device and had to be guessed.
	// The profile is verified when there are none.
	Notes []string
}

// Verified tells whether every part of the profile was measured on a device.
func (p Profile) Verified() bool { return len(p.Notes) == 0 }

// String is a one-line description, for omm8 detect and the logs.
func (p Profile) String() string {
	s := fmt.Sprintf("%s, firmware %s (%s), font %s", p.Hardware.Name, p.Version, p.Firmware.Name, p.Font.Name)
	if !p.Verified() {
		s += ", unverified"
	}
	return s
}

// Registry is the set of known descriptions. Default holds omm8's own.
type Registry struct {
	Hardware []Hardware
	Firmware []Firmware
	Patches  []Patch
}

// Default is the registry of the M8s omm8 knows.
var Default = &Registry{
	Hardware: []Hardware{model02, model01, headless, beta},
	Firmware: []Firmware{firmware6},
}

// Resolve returns the profile of an M8 that reported info.
func Resolve(info wire.SystemInfo) Profile { return Default.Resolve(info) }

// Fallback is the profile assumed before the M8 says what it is (a
// recording that starts after the handshake): a Model:02 on 6.6.5 with the
// large font. It is not verified, so nothing is written on its word.
func Fallback() Profile {
	p := Resolve(wire.SystemInfo{Hardware: uint8(Model02), Firmware: wire.Version{Major: 6, Minor: 6, Patch: 5}, Font: 1})
	p.Notes = append(p.Notes, "assumed: the M8 has not sent its system info")
	return p
}

// Resolve returns the profile of an M8 that reported info.
func (r *Registry) Resolve(info wire.SystemInfo) Profile {
	p := Profile{Version: info.Firmware}

	hw, ok := r.hardware(HardwareID(info.Hardware))
	if !ok {
		hw = unknownHardware(HardwareID(info.Hardware))
		p.Notes = append(p.Notes, fmt.Sprintf("hardware %d is unknown: screen size and cursor are guessed", info.Hardware))
	} else if !hw.Verified {
		p.Notes = append(p.Notes, hw.Name+" was never measured: its description is a guess")
	}
	p.Hardware = hw.clone()

	fw, exact := r.firmware(info.Firmware)
	if !exact {
		p.Notes = append(p.Notes, fmt.Sprintf("firmware %s is not described: using %s", info.Firmware, fw.Name))
	}
	p.Firmware = fw.clone()

	if f, ok := hw.font(info.Font); ok {
		p.Font = f
	} else {
		p.Font = Font{ID: info.Font, Name: fmt.Sprintf("unknown(%d)", info.Font)}
		p.Notes = append(p.Notes, fmt.Sprintf("font %d of %s is not described: the cell size is inferred from the drawing", info.Font, hw.Name))
	}

	for _, patch := range r.Patches {
		if patch.matches(p.Hardware.ID, info.Firmware, info.Font) {
			patch.Apply(&p)
			p.Patches = append(p.Patches, patch.Name)
		}
	}
	return p
}

// hardware returns the description of a hardware ID.
func (r *Registry) hardware(id HardwareID) (Hardware, bool) {
	for _, h := range r.Hardware {
		if h.ID == id {
			return h, true
		}
	}
	return Hardware{}, false
}

// firmware returns the description covering v, or else the newest one
// older than v (or the oldest one, if v is older than all of them).
func (r *Registry) firmware(v wire.Version) (Firmware, bool) {
	var best *Firmware
	for i := range r.Firmware {
		f := &r.Firmware[i]
		if f.Versions.Contains(v) {
			return *f, true
		}
		if f.Versions.From.Less(v) && (best == nil || best.Versions.From.Less(f.Versions.From)) {
			best = f
		}
	}
	if best != nil {
		return *best, false
	}
	if len(r.Firmware) == 0 {
		return Firmware{}, false
	}
	oldest := r.Firmware[0]
	for _, f := range r.Firmware[1:] {
		if f.Versions.From.Less(oldest.Versions.From) {
			oldest = f
		}
	}
	return oldest, false
}

// USBIDs lists the USB IDs of every known M8, for discovery.
func (r *Registry) USBIDs() []USBID {
	var ids []USBID
	for _, h := range r.Hardware {
		for _, id := range h.USB {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Range is a range of firmware versions, both ends included. A zero To
// means no upper bound.
type Range struct {
	From, To wire.Version
}

// Contains tells whether v is in the range.
func (r Range) Contains(v wire.Version) bool {
	if v.Less(r.From) {
		return false
	}
	return r.To == (wire.Version{}) || !r.To.Less(v)
}

// Patch is a named change to resolved profiles, for one quirk of some
// hardware, firmware versions or fonts. Empty Hardware or Fonts match all,
// and so does a zero Firmware range. Why holds the evidence.
type Patch struct {
	Name     string
	Why      string
	Hardware []HardwareID
	Firmware Range
	Fonts    []uint8
	Apply    func(*Profile)
}

// matches tells whether the patch applies to this hardware, firmware and font.
func (p Patch) matches(hw HardwareID, v wire.Version, font uint8) bool {
	return (len(p.Hardware) == 0 || slices.Contains(p.Hardware, hw)) &&
		p.Firmware.Contains(v) &&
		(len(p.Fonts) == 0 || slices.Contains(p.Fonts, font))
}
