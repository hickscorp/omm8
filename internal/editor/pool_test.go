package editor

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

// An empty slot is refused before any level changes, wherever it is in the
// list.
func TestSetPoolEmptySlotFirst(t *testing.T) {
	r := tableRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Pool[0] = vm8.PoolSlot{Name: "KICK", Dry: 0x90, EQ: -1} })
	ed := r.editor()
	_, err := ed.SetPool(map[int]map[string]string{0: {"DRY": "A0"}, 5: {"DRY": "10"}})
	if err == nil || !strings.Contains(err.Error(), "instrument 05 is an empty slot") {
		t.Fatalf("an empty slot: %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Pool[0].Dry != 0x90 {
			t.Errorf("instrument 00 DRY %02X, want 90: changed before the refusal", m.Pool[0].Dry)
		}
	})
	if rs := ed.Receipts(); len(rs) != 0 {
		t.Errorf("receipts %v", rs)
	}
}
