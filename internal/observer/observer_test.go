package observer

import (
	"context"
	"os"
	"testing"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/transport"
)

// A recorded session played back: the observer records the last screen,
// phrase 01, into the model.
func TestObservesRecordedSession(t *testing.T) {
	f, err := os.Open("../../testdata/recordings/model02/editor2.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	port, err := transport.NewReplay("editor2", f)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := device.New(port, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lay := profile.Fallback().Firmware.Layout
	m := model.New(&lay)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Start(ctx, conn, m)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if v, ok := m.Fresh(model.GridKey(model.Phrase, 1, 0, "note")); ok {
			if v != "C-4" {
				t.Fatalf("phrase 01 row 0: %q", v)
			}
			if v, _ := m.Fresh(model.GridKey(model.Phrase, 1, 0xE, "volume")); v != "50" {
				t.Fatalf("phrase 01 row E volume: %q", v)
			}
			ui := m.UI()
			if ui.Kind != "phrase" || ui.Number == nil || *ui.Number != 1 {
				t.Fatalf("ui %+v", ui)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("phrase 01 never observed")
}
