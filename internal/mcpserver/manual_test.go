package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"omm8/internal/manual"
)

// m8_manual answers from a copy of the manual: a query, a page, the
// contents; a missing copy says how to give one.
func TestManualTool(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	s.opts.Manual = manual.Options{Path: filepath.Join(t.TempDir(), "none.txt")}
	if out := call(t, cs, "m8_manual", map[string]any{"query": "mixer"}); !strings.HasPrefix(out, "FAILED: the manual:") {
		t.Fatalf("missing copy: %s", out)
	}
	path := filepath.Join(t.TempDir(), "m8.txt")
	if err := os.WriteFile(path, []byte("Overview\n1\n\fThe mixer view sets the levels.\nSHIFT+DOWN opens it.\n2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.opts.Manual = manual.Options{Path: path}
	out := call(t, cs, "m8_manual", map[string]any{"query": "how do I open the mixer?"})
	if !strings.Contains(out, "## p. 2 [p. 2]\nThe mixer view sets the levels.\nSHIFT+DOWN opens it.") {
		t.Fatalf("query: %s", out)
	}
	if out := call(t, cs, "m8_manual", map[string]any{"page": "1"}); !strings.Contains(out, "## p. 1\nOverview") {
		t.Fatalf("page: %s", out)
	}
	if out := call(t, cs, "m8_manual", map[string]any{"page": 1}); !strings.Contains(out, "## p. 1\nOverview") {
		t.Fatalf("page as a number: %s", out)
	}
	if out := call(t, cs, "m8_manual", map[string]any{"page": "9"}); out != `FAILED: the manual has no page '9'` {
		t.Fatalf("no page: %s", out)
	}
	if out := call(t, cs, "m8_manual", nil); !strings.Contains(out, "no outline: 2 pages") {
		t.Fatalf("contents: %s", out)
	}
}
