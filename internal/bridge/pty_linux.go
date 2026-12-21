package bridge

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// PTY is a pseudo-terminal that another program opens as if it were the
// M8's serial port.
//
// omm8 keeps no descriptor of the other program's end: while no program
// has it open, a read gives EIO, which is how the bridge sees m8c quit or
// die.
type PTY struct {
	master *os.File
	Path   string // the device to open, /dev/pts/N
}

// OpenPTY creates a pseudo-terminal in raw mode.
func OpenPTY() (*PTY, error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}
	fail := func(err error) (*PTY, error) {
		unix.Close(fd)
		return nil, err
	}
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		return fail(fmt.Errorf("unlock pty: %w", err))
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		return fail(fmt.Errorf("pty number: %w", err))
	}
	path := fmt.Sprintf("/dev/pts/%d", n)
	sfd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(fmt.Errorf("open %s: %w", path, err))
	}
	// Raw mode outlives this descriptor: the other program finds it set.
	err = Raw(sfd)
	unix.Close(sfd)
	if err != nil {
		return fail(err)
	}
	return &PTY{master: os.NewFile(uintptr(fd), "/dev/ptmx"), Path: path}, nil
}

// Raw puts a terminal in raw mode, as cfmakeraw.
func Raw(fd int) error {
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return err
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 1, 0
	return unix.IoctlSetTermios(fd, unix.TCSETS, t)
}

// Read reads what the other program wrote. It fails with EIO while no
// program has the other end open.
func (p *PTY) Read(b []byte) (int, error) { return p.master.Read(b) }

// Write sends b to the other program.
func (p *PTY) Write(b []byte) (int, error) { return p.master.Write(b) }

// SetReadDeadline makes a blocked Read fail at t (the zero time: never).
func (p *PTY) SetReadDeadline(t time.Time) error { return p.master.SetReadDeadline(t) }

// Close closes omm8's end.
func (p *PTY) Close() error { return p.master.Close() }

// SetWriteDeadline makes a blocked Write fail at t (the zero time: never).
func (p *PTY) SetWriteDeadline(t time.Time) error { return p.master.SetWriteDeadline(t) }
