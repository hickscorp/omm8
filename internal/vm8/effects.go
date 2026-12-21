package vm8

// The effect settings view, below the mixer (shift+down there, shift+up
// back), as on a Model:02 with firmware 6.6.5, with three of its rows:
// one setting of each effect, under the effect's name. Up and down move
// between them; their values don't change here.

// effectRows are the rows shown: the screen row, the effect's name, the
// setting's label and its value.
var effectRows = []struct {
	row          int
	head, label  string
	defaultValue int
}{
	{5, "MODFX", "MOD TYPE", 0x00},
	{13, "DELAY", "FEEDBACK", 0x80},
	{18, "REVERB", "ROOM SIZE", 0xFF},
}

// effectsValueCol is the column of the settings' values.
const effectsValueCol = 22

// effectsMove moves the cursor up or down the settings.
func (m *M8) effectsMove(dr int) {
	m.effectsAt = clamp(m.effectsAt+dr, 0, len(effectRows)-1)
}

// drawEffects draws the effect settings, and returns where the cursor is.
func (m *M8) drawEffects(put putFunc) (curRow, curCol, curW int) {
	for _, e := range effectRows {
		put(e.row, 1, e.head, white, black)
		put(e.row, 8, e.label, white, black)
		put(e.row, effectsValueCol, hex(e.defaultValue), white, black)
	}
	return effectRows[m.effectsAt].row, effectsValueCol, 2
}
