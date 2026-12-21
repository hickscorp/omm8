package mcpserver

import (
	"context"
	"errors"
	"os"
	"testing"

	"omm8/internal/device"
	"omm8/internal/midi"
	"omm8/internal/profile"
)

// TestMain keeps every test away from the real M8: a test that needs a
// device gives the server its own fake (Options.Open, s.openMIDI and the
// like). Without this, a test calling a MIDI tool sent to an M8 plugged
// into the machine running the tests.
func TestMain(m *testing.M) {
	no := errors.New("tests never open a real device: give the server a fake")
	hardware.m8 = func(context.Context, device.Options) (*device.Conn, error) { return nil, no }
	hardware.midi = func(string) (midi.Out, error) { return nil, no }
	hardware.audio = func(profile.Audio, func([]float32)) (audioIn, error) { return nil, no }
	hardware.listen = func(context.Context, string, *midi.Clock) error { return no }
	os.Exit(m.Run())
}
