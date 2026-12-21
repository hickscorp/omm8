package transport

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// A port another program holds (omm8 serve, m8c) answers the busy error
// with a hint, and Busy says it is taken.
func TestSerialBusy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens a port held exclusively")
	}
	m, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Skipf("no pty here: %v", err)
	}
	defer unix.Close(m)
	if err := unix.IoctlSetPointerInt(m, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(m, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/dev/pts/%d", n)
	if Busy(path) {
		t.Fatal("a free port is busy")
	}
	first, err := OpenSerial(path)
	if err != nil {
		t.Fatal(err)
	}
	if !Busy(path) {
		t.Fatal("a port held is not busy")
	}
	_, err = OpenSerial(path)
	if err == nil || !strings.Contains(err.Error(), "another omm8") {
		t.Fatalf("second open: %v", err)
	}
	// Not checked: a port let go is free again. A pty keeps its exclusive
	// flag while its master is open; a USB port is new at each open.
	first.Close()
}
