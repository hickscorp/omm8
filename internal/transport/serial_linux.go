package transport

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Serial is an M8's USB serial port, in raw mode and held exclusively: only
// one program can talk to the M8 at a time.
type Serial struct {
	*os.File
}

// busyHint follows the error of a port another program holds: the kernel
// refuses to open a port held exclusively (EBUSY), as omm8 and m8c hold it.
const busyHint = "m8c or another omm8 (serve, bridge) has the M8: stop it, or go through it (its web UI, its m8c device)"

// OpenSerial opens a serial device for the M8.
func OpenSerial(path string) (*Serial, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.EBUSY) {
		return nil, fmt.Errorf("open %s: %w (%s)", path, err, busyHint)
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := setup(fd); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// A non-blocking descriptor goes to Go's poller: reads park the
	// goroutine, and Close wakes them.
	return &Serial{os.NewFile(uintptr(fd), path)}, nil
}

// setup takes the port exclusively, sets raw mode and drops what is queued.
func setup(fd int) error {
	if err := unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err != nil {
		return fmt.Errorf("exclusive access: %w (is m8c or another omm8 using it?)", err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return err
	}
	// Raw mode, as cfmakeraw.
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8 | unix.CLOCAL | unix.CREAD
	// The baud rate means nothing to USB CDC; set it anyway.
	t.Cflag = t.Cflag&^unix.CBAUD | unix.B115200
	t.Ispeed, t.Ospeed = unix.B115200, unix.B115200
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		return err
	}
	return unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIOFLUSH)
}

// Busy tells whether another program holds the serial device exclusively
// (omm8, m8c), as OpenSerial would find it: it opens the device and closes
// it at once, without taking it or changing its settings.
func Busy(path string) bool {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.Is(err, unix.EBUSY)
	}
	unix.Close(fd)
	return false
}
