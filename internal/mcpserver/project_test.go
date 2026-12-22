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
	// A song this session saved is saved over without overwrite, until a load.
	if out := call(t, cs, "m8_save", map[string]any{"force": true}); !strings.Contains(out, `"overwrote": true`) {
		t.Fatalf("saving again: %s", out)
	}
	// Without directory, a save goes where the session last saved.
	m8.Do(func(m *vm8.M8) { m.Dirs["/SONGS/AGENTIC"] = true })
	call(t, cs, "m8_save", map[string]any{"name": "late", "directory": "/SONGS/AGENTIC", "force": true})
	if out := call(t, cs, "m8_save", map[string]any{"force": true}); !strings.Contains(out, `"path": "/SONGS/AGENTIC/LATE.m8s"`) || !strings.Contains(out, `"overwrote": true`) {
		t.Fatalf("saving again without directory: %s", out)
	}
	call(t, cs, "m8_load", map[string]any{"path": "/SONGS/JAM 2", "allow_dangerous": true, "force": true})
	if out := call(t, cs, "m8_save", map[string]any{"force": true}); !strings.Contains(out, "is on the SD card already") {
		t.Fatalf("saving after a load: %s", out)
	}
}

// m8_load needs allow_dangerous, loads the song from wherever the browser
// opens, and loads nothing when the song isn't there.
func TestLoadTool(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Songs["/SONGS/JAM.m8s"] = true
		m.Songs["/DEMOS/DEMO1.m8s"] = true
	})
	if out := call(t, cs, "m8_load", map[string]any{"path": "/DEMOS/DEMO1.m8s", "force": true}); !strings.Contains(out, "allow_dangerous=true") {
		t.Fatalf("without allow_dangerous: %s", out)
	}
	out := call(t, cs, "m8_load", map[string]any{"path": "/DEMOS/DEMO1", "allow_dangerous": true, "force": true})
	if !strings.HasPrefix(out, "ok\n") || !strings.Contains(out, `"path": "/DEMOS/DEMO1.M8S"`) || !strings.Contains(out, `"name": "DEMO1"`) {
		t.Fatalf("load: %s", out)
	}
	if out := call(t, cs, "m8_load", map[string]any{"path": "/SONGS/NOPE.m8s", "allow_dangerous": true, "force": true}); !strings.Contains(out, "no song NOPE.m8s in /SONGS (it has: JAM.M8S)") {
		t.Fatalf("missing song: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if len(m.Loads) != 1 {
			t.Errorf("loads %v", m.Loads)
		}
	})
}

// A save refused leaves the project's NAME as it was.
func TestSaveRefusedKeepsName(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.Songs["/SONGS/TAKEN.m8s"] = true })
	call(t, cs, "m8_project", map[string]any{"settings": map[string]any{"NAME": "OLD"}, "force": true})
	out := call(t, cs, "m8_save", map[string]any{"name": "taken", "force": true})
	if !strings.HasPrefix(out, "FAILED") || !strings.Contains(out, "NAME is back to 'OLD'") {
		t.Fatalf("refused: %s", out)
	}
	m8.Do(func(m *vm8.M8) {
		if name := strings.TrimRight(string(m.Project.Name[:]), "\x00"); name != "OLD" {
			t.Errorf("NAME %q", name)
		}
	})
}
