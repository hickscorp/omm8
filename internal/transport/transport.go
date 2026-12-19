// Package transport carries bytes between omm8 and an M8: the serial port,
// finding the M8 among USB devices, and recordings played back as if they
// were an M8.
//
// A Port is an io.ReadWriteCloser. Close unblocks a Read in progress.
package transport

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"omm8/internal/profile"
)

// Port is a connection to an M8.
type Port interface {
	io.ReadWriteCloser
	// Name is the device path, or a description.
	Name() string
}

// Candidate is a serial device that may be an M8.
type Candidate struct {
	Path string
	// USB is the device's USB ID, if it is a USB device.
	USB   profile.USBID
	HasID bool
}

// IsM8 tells whether the candidate has the USB ID of a known M8.
func (c Candidate) IsM8(ids []profile.USBID) bool {
	if !c.HasID {
		return false
	}
	for _, id := range ids {
		if id == c.USB {
			return true
		}
	}
	return false
}

// sysfs is the root of /sys, replaced in tests.
var sysfs = "/sys"

// devGlob lists the USB serial devices; replaced in tests.
var devGlob = "/dev/ttyACM*"

// Candidates lists the USB serial devices (/dev/ttyACM*) and their USB IDs.
// A link to a device that is not there is left out: the dev container links
// /dev/ttyACM0-3 to the host's, plugged in or not.
func Candidates() []Candidate {
	paths, _ := filepath.Glob(devGlob)
	sort.Strings(paths)
	var out []Candidate
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		c := Candidate{Path: p}
		c.USB, c.HasID = usbID(filepath.Base(p))
		out = append(out, c)
	}
	return out
}

// usbID reads the USB vendor and product of a tty from sysfs: the tty's
// device is a USB interface, whose parent is the USB device.
func usbID(tty string) (profile.USBID, bool) {
	dev, err := filepath.EvalSymlinks(filepath.Join(sysfs, "class", "tty", tty, "device"))
	if err != nil {
		return profile.USBID{}, false
	}
	usb := filepath.Dir(dev)
	vendor, err1 := readHex(filepath.Join(usb, "idVendor"))
	product, err2 := readHex(filepath.Join(usb, "idProduct"))
	if err1 != nil || err2 != nil {
		return profile.USBID{}, false
	}
	return profile.USBID{Vendor: vendor, Product: product}, true
}

// readHex reads a sysfs file holding a hexadecimal number.
func readHex(path string) (uint16, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 16, 16)
	return uint16(n), err
}

// Find returns the first serial device with one of the USB IDs.
func Find(ids []profile.USBID) (string, bool) {
	for _, c := range Candidates() {
		if c.IsM8(ids) {
			return c.Path, true
		}
	}
	return "", false
}
