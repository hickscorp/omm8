package mcpserver

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
)

func TestProjectTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_project", nil)
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"TEMPO": "120.00"`) || !strings.Contains(out, `"LIVE QUANTIZ": "00CHAIN LEN"`) {
		t.Fatalf("read: %s", out)
	}
	out = call(t, cs, "m8_project", map[string]any{"settings": map[string]any{"tempo": "98", "Live Quantize": "02"}, "force": true})
	if !strings.Contains(out, `"cell":"project TEMPO","before":"120.00","after":"098.00"`) ||
		!strings.Contains(out, `"cell":"project LIVE QUANTIZ","before":"00CHAIN LEN","after":"02STEPS"`) {
		t.Fatalf("write: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if m.Project.Tempo != 9800 || m.Project.Quantize != 2 {
			t.Errorf("project %+v", m.Project)
		}
	})
	if out := call(t, cs, "m8_screen", nil); !strings.Contains(out, " 3  SONG") {
		t.Fatalf("not put back:\n%s", out)
	}
	if out := call(t, cs, "m8_project", map[string]any{"settings": map[string]any{"SWING": "10"}}); !strings.Contains(out, "no setting 'SWING'") {
		t.Fatalf("typo: %s", out)
	}
}

func TestSaveTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.Songs["/SONGS/JAM.m8s"] = true })
	if out := call(t, cs, "m8_save", map[string]any{"name": "jam", "force": true}); !strings.Contains(out, "/SONGS/JAM.m8s is on the SD card already") {
		t.Fatalf("overwrite: %s", out)
	}
	out := call(t, cs, "m8_save", map[string]any{"name": "jam 2", "force": true})
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"path": "/SONGS/JAM 2.m8s"`) || !strings.Contains(out, `"cell":"project NAME"`) {
		t.Fatalf("save: %s", out)
	}
}
