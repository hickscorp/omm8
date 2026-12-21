package midi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The M8's card is found in the card list, and messages are checked.
func TestFindAndSend(t *testing.T) {
	dir := t.TempDir()
	cardsFile = filepath.Join(dir, "cards")
	t.Cleanup(func() { cardsFile = "/proc/asound/cards" })
	if err := os.WriteFile(cardsFile, []byte(" 0 [PCH            ]: HDA-Intel - HDA Intel PCH\n 3 [M8             ]: USB-Audio - M8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Find("M8"); err == nil {
		t.Fatal("found a device that does not exist")
	}
	if _, err := Find("M9"); err == nil {
		t.Fatal("found a card that does not exist")
	}

	path := filepath.Join(dir, "midi")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{r.CC(1, 7, 100), r.NoteOn(11, 0x12, 100), r.NoteOff(16, 0x12)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := r.CC(17, 1, 1); err == nil {
		t.Error("channel 17 accepted")
	}
	if err := r.CC(1, 128, 1); err == nil {
		t.Error("CC 128 accepted")
	}
	if err := r.NoteOn(1, 60, -1); err == nil {
		t.Error("velocity -1 accepted")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0xB0, 7, 100, 0x9A, 0x12, 100, 0x8F, 0x12, 0}
	if string(b) != string(want) {
		t.Fatalf("sent % X, want % X", b, want)
	}
}

// Opening never waits for the device: ALSA's raw MIDI open sleeps until
// another program lets go of the port, unless non-blocking. A FIFO with
// no one at the other end blocks the same way.
func TestOpenDoesNotWait(t *testing.T) {
	t.Parallel()
	// One each: a reader and a writer of one FIFO would meet.
	out, in := filepath.Join(t.TempDir(), "out"), filepath.Join(t.TempDir(), "in")
	for _, fifo := range []string{out, in} {
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Skip(err)
		}
	}
	done := make(chan error, 2)
	go func() {
		r, err := Open(out) // no reader: fails at once
		if err == nil {
			r.Close()
		}
		done <- err
	}()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		done <- Listen(ctx, in, &Clock{}) // no writer: opens at once
	}()
	for range 2 {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("an open waited for the other end")
		}
	}
}

// A port another program holds is said so.
func TestBusy(t *testing.T) {
	t.Parallel()
	err := opened(&os.PathError{Op: "open", Path: "/dev/snd/midiC2D0", Err: syscall.EBUSY})
	if err == nil || !strings.Contains(err.Error(), "another program has the M8's MIDI open") || !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("%v", err)
	}
}
