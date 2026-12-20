package transport

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"omm8/internal/profile"
)

// Candidates in a fake /sys and /dev: ttyACM0 is an M8, ttyACM1 something
// else, ttyACM2 has no USB parent, and ttyACM3 is a link to a device that
// is not there.
func TestCandidates(t *testing.T) {
	root := t.TempDir()
	dev := filepath.Join(root, "dev")
	must(t, os.MkdirAll(dev, 0o755))
	usbDev := func(name, vendor, product string) string {
		d := filepath.Join(root, "sys", "devices", name)
		must(t, os.MkdirAll(filepath.Join(d, "iface"), 0o755))
		must(t, os.WriteFile(filepath.Join(d, "idVendor"), []byte(vendor+"\n"), 0o644))
		must(t, os.WriteFile(filepath.Join(d, "idProduct"), []byte(product+"\n"), 0o644))
		return filepath.Join(d, "iface")
	}
	link := func(tty, target string) {
		d := filepath.Join(root, "sys", "class", "tty", tty)
		must(t, os.MkdirAll(d, 0o755))
		if target != "" {
			must(t, os.Symlink(target, filepath.Join(d, "device")))
		}
		must(t, os.WriteFile(filepath.Join(dev, tty), nil, 0o644))
	}
	link("ttyACM0", usbDev("m8", "16c0", "048a"))
	link("ttyACM1", usbDev("other", "2341", "0043"))
	link("ttyACM2", "")
	must(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(dev, "ttyACM3")))

	sysfs, devGlob = filepath.Join(root, "sys"), filepath.Join(dev, "ttyACM*")
	t.Cleanup(func() { sysfs, devGlob = "/sys", "/dev/ttyACM*" })

	cs := Candidates()
	if len(cs) != 3 {
		t.Fatalf("%d candidates", len(cs))
	}
	ids := profile.Default.USBIDs()
	if !cs[0].IsM8(ids) || cs[1].IsM8(ids) || cs[2].IsM8(ids) || cs[2].HasID {
		t.Fatalf("%+v", cs)
	}
	if p, ok := Find(ids); !ok || filepath.Base(p) != "ttyACM0" {
		t.Fatalf("find: %q %v", p, ok)
	}
	// A clone with its own USB ID is found once its ID is known.
	if _, ok := Find([]profile.USBID{{Vendor: 0x2341, Product: 0x0043}}); !ok {
		t.Fatal("clone ID not found")
	}
}

// A replay returns the M8's bytes, keeps what is written, and ends at
// Close even with records left.
func TestReplay(t *testing.T) {
	f, err := os.Open("../../testdata/recordings/model02/first.bin")
	must(t, err)
	defer f.Close()
	p, err := NewReplay("first", f)
	must(t, err)
	buf := make([]byte, 7)
	total := 0
	for range 50 {
		n, err := p.Read(buf)
		must(t, err)
		total += n
	}
	if total == 0 {
		t.Fatal("nothing read")
	}
	if _, err := p.Write([]byte("E")); err != nil || len(p.Sent()) != 1 {
		t.Fatal("write not kept")
	}
	p.Close()
	if n, err := p.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("read after close: %d, %v", n, err)
	}
}

// must fails the test on an error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
