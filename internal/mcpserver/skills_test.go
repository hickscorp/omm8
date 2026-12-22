package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"regexp"
	"slices"
	"testing"

	"omm8/internal/reference"
	"omm8/skills"
)

// The skills omm8 comes with name only tools and m8_docs topics that exist,
// so a renamed or removed tool shows here rather than in a jam.
func TestSkillsNameRealTools(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]bool{}
	for _, tl := range res.Tools {
		tools[tl.Name] = true
	}
	all, err := skills.All()
	if err != nil {
		t.Fatal(err)
	}
	tool := regexp.MustCompile(`\bm8_[a-z_]+[a-z]`)
	topic := regexp.MustCompile(`m8_docs\('([a-z-]+)'\)`)
	for _, s := range all {
		for _, f := range s.Files {
			data, err := skills.File(s.Name, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range tool.FindAllString(string(data), -1) {
				if !tools[name] {
					t.Errorf("%s/%s names %s, which the server doesn't have", s.Name, f, name)
				}
			}
			for _, m := range topic.FindAllStringSubmatch(string(data), -1) {
				if !slices.Contains(reference.Topics(), m[1]) {
					t.Errorf("%s/%s names m8_docs topic %q, which doesn't exist", s.Name, f, m[1])
				}
			}
		}
	}
}

// serve --tools perform,conduct gives an agent only the tools those roles
// use: tools/list is much smaller, m8_batch runs only those, and the web UI
// still has every tool.
func TestLeanTools(t *testing.T) {
	t.Parallel()
	only, err := skills.Tools([]string{"perform", "conduct"})
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTools(only); err != nil {
		t.Fatalf("the roles name tools the server lacks: %v", err)
	}
	if err := CheckTools([]string{"m8_state", "m8_nope"}); err == nil || !strings.Contains(err.Error(), "m8_nope") {
		t.Fatalf("unknown tool: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	size := func(tools []string) (int, *mcp.ClientSession) {
		s := New(ctx, Options{Tools: tools})
		t.Cleanup(s.Close)
		st, ct := mcp.NewInMemoryTransports()
		if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
			t.Fatal(err)
		}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		res, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tl := range res.Tools {
			names = append(names, tl.Name)
		}
		if tools != nil && !slices.Equal(names, tools) {
			t.Fatalf("tools %v, want %v", names, tools)
		}
		b, _ := json.Marshal(res)
		return len(b), cs
	}
	full, _ := size(nil)
	lean, cs := size(only)
	perform, err := skills.Tools([]string{"perform"})
	if err != nil {
		t.Fatal(err)
	}
	alone, _ := size(perform)
	t.Logf("tools/list: every tool %d bytes; perform %d (%d tools); perform and conduct %d (%d tools)", full, alone, len(perform), lean, len(only))
	if alone*5 > full*2 {
		t.Errorf("perform alone is %d bytes of %d, over 40%%: not lean", alone, full)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "m8_batch", Arguments: map[string]any{
		"steps": []any{map[string]any{"tool": "m8_press", "args": map[string]any{"chords": "down"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "m8_press") || strings.HasPrefix(text, "ok") {
		t.Fatalf("m8_batch ran a tool the agent doesn't have: %s", text)
	}
	// A lean session's agent, sent to a tool it lacks, hears that the
	// tool exists elsewhere, once, and not that there is no such tool.
	if !strings.Contains(text, notInSession) || strings.Count(text, notInSession) != 1 || strings.Contains(text, "no tool") {
		t.Errorf("m8_batch on a tool the session lacks: %s", text)
	}
}

// An answer that names a tool this server lacks says it isn't in this
// session: the editor's "write a phrase first (m8_write_phrase ...)" sent
// lean agents looking for it.
func TestAnswersNameAbsentTools(t *testing.T) {
	t.Parallel()
	ts := toolset{handlers: map[string]stepHandler{"m8_read": {}, "m8_state": {}}}
	res := ts.noteAbsent(text("FAILED: write a phrase first (m8_write_phrase at that song cell); m8_read, m8_set_* and m8_nothing"))
	got := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(got, "(m8_write_phrase: "+notInSession+".)") {
		t.Errorf("no note on the absent tool: %s", got)
	}
	for _, name := range []string{"m8_read,", "m8_set,", "m8_nothing,", "m8_read:", "m8_set:", "m8_nothing:"} {
		if strings.Contains(got[strings.Index(got, "\n("):], name) {
			t.Errorf("the note names %s, which isn't an absent tool: %s", strings.TrimRight(name, ",:"), got)
		}
	}
	full := toolset{handlers: map[string]stepHandler{}}
	for _, n := range allTools() {
		full.handlers[n] = stepHandler{}
	}
	if got := full.noteAbsent(text("write a phrase first (m8_write_phrase)")).Content[0].(*mcp.TextContent).Text; strings.Contains(got, notInSession) {
		t.Errorf("a server with every tool notes one absent: %s", got)
	}
}

// A lean server's instructions name only the tools it offers: a bullet
// about a tool it lacks is left out, the rest stays.
func TestLeanInstructions(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sent := func(tools []string) string {
		s := New(ctx, Options{Tools: tools})
		t.Cleanup(s.Close)
		st, ct := mcp.NewInMemoryTransports()
		if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
			t.Fatal(err)
		}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return cs.InitializeResult().Instructions
	}
	if got := sent(nil); got != Instructions {
		t.Errorf("every tool: the instructions differ from Instructions")
	}
	checkCap(t, "every tool", Instructions)
	if strings.Contains(Instructions, leanNote) {
		t.Errorf("every tool: the instructions say only some tools are offered")
	}
	for _, roles := range [][]string{{"perform"}, {"conduct"}, {"perform", "conduct"}} {
		tools, err := skills.Tools(roles)
		if err != nil {
			t.Fatal(err)
		}
		text := sent(tools)
		checkCap(t, fmt.Sprint(roles), text)
		if sections := strings.Split(text, "\n\n"); len(sections) < 2 || sections[1] != leanNote {
			t.Errorf("%v: the note that only some tools are offered doesn't follow the first paragraph", roles)
		}
		for _, name := range toolName.FindAllString(text, -1) {
			if !slices.Contains(tools, name) {
				t.Errorf("%v: the instructions name %s, which the server lacks", roles, name)
			}
		}
		for _, want := range []string{"Answers start with a status", "- BUSY:", "m8_state:", "m8_docs(topic)", "m8_batch runs"} {
			if !strings.Contains(text, want) {
				t.Errorf("%v: the instructions lost %q", roles, want)
			}
		}
		for _, section := range strings.Split(text, "\n\n")[1:] {
			if !strings.Contains(section, "\n- ") {
				t.Errorf("%v: a heading without its bullets: %q", roles, section)
			}
		}
	}
}

// checkCap checks that a client which cuts the instructions at
// clientInstructionsCap (omp) keeps every section before "The M8": what
// agents need to use the tools safely. The sections from "The M8" on are
// repeated by the skills and m8_docs.
func checkCap(t *testing.T, name, text string) {
	t.Helper()
	i := strings.Index(text, "\n\nThe M8\n")
	if i < 0 {
		t.Fatalf("%s: no section \"The M8\"", name)
	}
	t.Logf("%s: %d characters before \"The M8\", %d in all", name, i, len(text))
	if i > clientInstructionsCap {
		t.Errorf("%s: %d characters before \"The M8\", over the %d that omp keeps", name, i, clientInstructionsCap)
	}
}

// Mapping, reading the mappings and a cue outside live mode take a turn
// and can leave the cursor elsewhere: no text agents or players read may
// promise that every MIDI tool leaves it alone.
func TestNoCursorPromiseForAllMIDI(t *testing.T) {
	t.Parallel()
	perform, err := skills.File("m8-perform", "SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"Instructions": Instructions, "m8-perform": string(perform)}
	for _, f := range []string{"../../README.md", "../../md/mcp-tools.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = string(b)
	}
	for name, text := range texts {
		for _, claim := range []string{"MIDI never moves the cursor", "without ever moving the cursor", "all without touching the cursor", "MIDI, never touches the cursor"} {
			if strings.Contains(text, claim) {
				t.Errorf("%s says %q", name, claim)
			}
		}
	}
}

// Tool descriptions and the instructions follow the code: no claim the
// code has since disproved, no bullet glued to the line before.
func TestDescriptionsFollowTheCode(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tl := range res.Tools {
		desc[tl.Name] = tl.Description
		if i := strings.Index(tl.Description, ".- "); i >= 0 {
			t.Errorf("%s: a bullet glued to the line before: %q", tl.Name, tl.Description[max(i-30, 0):i+10])
		}
	}
	for _, c := range []struct{ tool, not, why string }{
		{"m8_effects", "doesn't read yet", "m8_eq reads and sets the INPUT EQs"},
		{"m8_scale", "A scale is the M8's", "16 scales per project (manual p. 28)"},
		{"m8_write_phrase", "never reaches this chain", "SNG, HOPFF or a cue can reach it"},
		{"m8_write_phrase", "A chain it created is then taken out", "only a chain built out of the way is"},
	} {
		if strings.Contains(desc[c.tool], c.not) {
			t.Errorf("%s says %q: %s", c.tool, c.not, c.why)
		}
	}
	for _, want := range []string{"audio (serve --audio)", "clock (serve --clock)"} {
		if !strings.Contains(desc["m8_state"], want) {
			t.Errorf("m8_state's description lacks %q, which it answers", want)
		}
	}
	// A view change right after another is dropped while stopped too
	// (protocol-notes.md, Button timing).
	for name, text := range map[string]string{"m8_press": desc["m8_press"], "Instructions": Instructions} {
		if !strings.Contains(text, "even when stopped") {
			t.Errorf("%s says presses are dropped only during playback", name)
		}
	}
	// The cursor goes back only when the user used the M8 lately (turns.Recent).
	for name, text := range map[string]string{"m8_read": desc["m8_read"], "Instructions": Instructions} {
		if !strings.Contains(text, "in the last two minutes") {
			t.Errorf("%s promises the cursor back without saying when", name)
		}
	}
	for _, name := range []string{"m8_effects", "m8_eq", "m8_scale", "m8_conductor", "m8_table_recipe", "m8_save", "m8_load"} {
		if !strings.Contains(Instructions, name) {
			t.Errorf("the instructions don't name %s", name)
		}
	}
}

// The skills' tool table names every tool, and mcp-tools.md lists every
// tool that takes force: the pages agents and players read keep up with
// the tools.
func TestPagesListEveryTool(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	table, err := skills.File("m8-compose", "references/m8.md")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := os.ReadFile("../../md/mcp-tools.md")
	if err != nil {
		t.Fatal(err)
	}
	_, forceList, _ := strings.Cut(string(pages), "`force` (on the writes")
	forceList, _, _ = strings.Cut(forceList, ")")
	for _, tl := range res.Tools {
		if !strings.Contains(string(table), "`"+tl.Name+"`") && !strings.Contains(string(table), "`"+tl.Name+"(") {
			t.Errorf("m8-compose/references/m8.md's tool table lacks %s", tl.Name)
		}
		b, _ := json.Marshal(tl.InputSchema)
		// The MIDI tools aren't "the writes" the list starts with.
		if strings.HasPrefix(tl.Name, "m8_midi_") && strings.Contains(string(b), `"force"`) && !strings.Contains(forceList, tl.Name) {
			t.Errorf("mcp-tools.md doesn't list %s among the tools that take force", tl.Name)
		}
	}
}
