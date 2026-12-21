// Package midi sends MIDI to the M8 over USB, and reads the clock the M8
// sends back (clock.go).
//
// USB MIDI does what the M8's MIDI sockets do: notes (track input, song
// row cues), CCs (mapped to instrument and mixer parameters), program
// changes, clock and transport. None of it moves the cursor, so it does
// not get in the way of someone editing on the device.
//
// It opens the M8's ALSA raw MIDI device, which takes one program each
// way: while omm8 holds it, a DAW can't open it, and the other way round
// (a busy port fails at once, with EBUSY).
package midi

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"syscall"
)

// Out sends MIDI messages. Channels are 1-16.
type Out interface {
	CC(channel, cc, value int) error
	NoteOn(channel, note, velocity int) error
	NoteOff(channel, note int) error
	Close() error
}

// cardsFile lists the sound cards; a variable for tests.
var cardsFile = "/proc/asound/cards"

// cardRe matches a card's first line in the card list: " 3 [M8   ]: ...",
// its number and its name.
var cardRe = regexp.MustCompile(`(?m)^\s*(\d+)\s+\[(\S+)\s*\]`)

// Find returns the raw MIDI device of the sound card named card ("M8"):
// /dev/snd/midiCnD0.
func Find(card string) (string, error) {
	b, err := os.ReadFile(cardsFile)
	if err != nil {
		return "", fmt.Errorf("no sound cards: %w", err)
	}
	for _, m := range cardRe.FindAllStringSubmatch(string(b), -1) {
		if m[2] == card {
			path := fmt.Sprintf("/dev/snd/midiC%sD0", m[1])
			if _, err := os.Stat(path); err != nil {
				return "", fmt.Errorf("sound card %s has no raw MIDI device: %w", card, err)
			}
			return path, nil
		}
	}
	return "", fmt.Errorf("no MIDI device for the M8 (%s has no card named %s)", cardsFile, card)
}

// Raw is an ALSA raw MIDI device.
type Raw struct {
	mu sync.Mutex
	f  *os.File
}

// Open opens a raw MIDI device for writing.
func Open(path string) (*Raw, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, opened(err)
	}
	return &Raw{f: f}, nil
}

// opened is an error of opening a raw MIDI device, said plainly. ALSA
// sleeps in a blocking open until the port is free (the M8 has one each
// way), so omm8 opens without blocking (Go's poller still waits in reads
// and writes) and gets EBUSY instead.
func opened(err error) error {
	if errors.Is(err, syscall.EBUSY) {
		return fmt.Errorf("another program has the M8's MIDI open (a DAW, aconnect, another omm8): close it, then try again (%w)", err)
	}
	return err
}

// send writes one message; the lock keeps messages from interleaving.
func (r *Raw) send(b ...byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.f.Write(b)
	return err
}

// status is the status byte of a message of this kind on a channel (1-16).
func status(kind byte, channel int) (byte, error) {
	if channel < 1 || channel > 16 {
		return 0, fmt.Errorf("MIDI channel %d is not 1-16", channel)
	}
	return kind | byte(channel-1), nil
}

// data is a message's data byte (0-127); what names it in the error.
func data(what string, v int) (byte, error) {
	if v < 0 || v > 127 {
		return 0, fmt.Errorf("MIDI %s %d is not 0-127", what, v)
	}
	return byte(v), nil
}

// message checks a message's channel and data bytes, then sends it.
func (r *Raw) message(kind byte, channel int, what1 string, v1 int, what2 string, v2 int) error {
	s, err := status(kind, channel)
	if err != nil {
		return err
	}
	d1, err := data(what1, v1)
	if err != nil {
		return err
	}
	d2, err := data(what2, v2)
	if err != nil {
		return err
	}
	return r.send(s, d1, d2)
}

// CC sends a control change.
func (r *Raw) CC(channel, cc, value int) error {
	return r.message(0xB0, channel, "CC", cc, "value", value)
}

// NoteOn starts a note.
func (r *Raw) NoteOn(channel, note, velocity int) error {
	return r.message(0x90, channel, "note", note, "velocity", velocity)
}

// NoteOff stops a note.
func (r *Raw) NoteOff(channel, note int) error {
	return r.message(0x80, channel, "note", note, "velocity", 0)
}

// Close closes the device.
func (r *Raw) Close() error {
	if r == nil || r.f == nil {
		return errors.New("not open")
	}
	return r.f.Close()
}
