package ui

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// jsFunctions returns the source of ui.js's top-level functions named.
func jsFunctions(t *testing.T, names ...string) string {
	t.Helper()
	src, err := assets.ReadFile("assets/ui.js")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range names {
		f := regexp.MustCompile(`(?ms)^(async )?function ` + n + `\(.*?^}\n`).Find(src)
		if f == nil {
			t.Fatalf("ui.js has no function %s", n)
		}
		out = append(out, string(f))
	}
	return strings.Join(out, "\n")
}

// runJS runs a script in node and returns what it printed; without node
// the test is skipped.
func runJS(t *testing.T, script string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// The Tools card never brings back allow_dangerous or force from an
// earlier run: they hold for one action only.
func TestSavedArgsLeaveTheGuardFlags(t *testing.T) {
	got := runJS(t, `
const store = {"omm8.args.m8_press": JSON.stringify({chords: "edit", allow_dangerous: true, force: true})};
const localStorage = {getItem: (k) => store[k] ?? null, setItem: (k, v) => { store[k] = v; }};
`+jsFunctions(t, "savedArgs", "keptArgs")+`
console.log(JSON.stringify(savedArgs("m8_press")), JSON.stringify(keptArgs({chords: "down", force: true})));
`)
	if want := `{"chords":"edit"} {"chords":"down"}`; got != want {
		t.Errorf("saved %s, want %s", got, want)
	}
}

// The conductor editor's fields are as wide as their placeholders, which
// are also their tooltips: "bar or m:ss" was cut to "bar or r".
func TestEditorFieldsFitTheirPlaceholders(t *testing.T) {
	got := runJS(t, `
const document = {createElement: () => ({})};
`+jsFunctions(t, "input")+`
const a = input("when", "", "bar or m:ss", 6), b = input("v", "", "81", 3);
console.log(a.size, a.title, b.size);
`)
	if want := "11 bar or m:ss 3"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
