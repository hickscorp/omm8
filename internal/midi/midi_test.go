package midi

import (
	"os"
	"path/filepath"
	"testing"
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
