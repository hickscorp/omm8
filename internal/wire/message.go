package wire

// Messages to the M8. They are raw bytes, not SLIP-framed.
var (
	// Enable asks for the display stream; the M8 answers with SystemInfo.
	Enable = []byte{'E'}
	// Reset asks for a full redraw: a clear, then the whole screen.
	Reset = []byte{'R'}
	// Disconnect ends the display session.
	Disconnect = []byte{'D'}
)

// Controller sets the button state.
func Controller(b Buttons) []byte { return []byte{'C', byte(b)} }

// Keyjazz plays a note with the current instrument; note 0xFF is note off.
// The velocity is clamped to 0-127.
func Keyjazz(note, velocity uint8) []byte {
	return []byte{'K', note, min(velocity, 0x7F)}
}

// KeyjazzOff stops the keyjazz note.
func KeyjazzOff() []byte { return Keyjazz(0xFF, 0) }
