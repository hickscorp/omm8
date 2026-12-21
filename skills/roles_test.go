package skills

import (
	"slices"
	"strings"
	"testing"
)

func TestTools(t *testing.T) {
	t.Parallel()
	for _, all := range [][]string{nil, {"compose"}, {"perform", "m8-autopilot"}} {
		if tools, err := Tools(all); err != nil || tools != nil {
			t.Errorf("Tools(%v) = %v, %v: want every tool (nil)", all, tools, err)
		}
	}
	perform, err := Tools([]string{"perform"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"m8_state", "m8_midi_cc", "m8_midi_map", "m8_batch", "m8_claim"} {
		if !slices.Contains(perform, want) {
			t.Errorf("perform lacks %s: %v", want, perform)
		}
	}
	for _, not := range []string{"m8_press", "m8_write_phrase", "m8_conductor", "m8_load"} {
		if slices.Contains(perform, not) {
			t.Errorf("perform has %s: %v", not, perform)
		}
	}
	both, err := Tools([]string{"perform,"})
	if err == nil {
		t.Fatalf("a name with a comma is one role: %v", both)
	}
	both, err = Tools([]string{"perform", "conduct"})
	if err != nil || !slices.Contains(both, "m8_conductor") || !slices.Contains(both, "m8_midi_cc") {
		t.Fatalf("perform and conduct: %v %v", both, err)
	}
	if _, err := Tools([]string{"nope"}); err == nil || !strings.Contains(err.Error(), "perform") {
		t.Fatalf("unknown role: %v", err)
	}
}

func TestPrompt(t *testing.T) {
	t.Parallel()
	for _, r := range Roles() {
		p, err := Prompt([]string{r.Name})
		if err != nil {
			t.Fatal(err)
		}
		// No path to read: the files are in the prompt, once.
		if strings.Contains(p, ".md`") || strings.Contains(p, "\n---\n") {
			t.Errorf("%s: a path or a front matter left in the prompt", r.Name)
		}
		if n := strings.Count(p, "\n# Working on the M8"); n != 1 {
			t.Errorf("%s: the shared facts %d times", r.Name, n)
		}
	}
	autopilot, _ := Prompt([]string{"autopilot"})
	for _, want := range []string{"# Compose on the M8", "# The producer: your brief", "`m8_press`"} {
		if !strings.Contains(autopilot, want) {
			t.Errorf("autopilot prompt lacks %q", want)
		}
	}
	live, _ := Prompt([]string{"perform", "conduct"})
	tools, _ := Tools([]string{"perform", "conduct"})
	for _, l := range strings.Split(live, "\n") {
		if !strings.HasPrefix(l, "|") {
			continue
		}
		for _, name := range toolName.FindAllString(l, -1) {
			if !slices.Contains(tools, name) {
				t.Errorf("live prompt's table names %s, which a live server lacks: %s", name, l)
			}
		}
	}
	if !strings.Contains(live, "Play ahead") || strings.Contains(live, "# Compose on the M8") {
		t.Error("live prompt: no play-ahead rule, or the compose skill in it")
	}
}

// A lean role's prompt names only the tools its server offers (serve
// --tools), keeps the table rows of those it has, and loses only the
// names of those it lacks.
func TestPromptNamesOnlyItsTools(t *testing.T) {
	t.Parallel()
	for _, names := range [][]string{{"perform"}, {"conduct"}, {"perform", "conduct"}} {
		p, err := Prompt(names)
		if err != nil {
			t.Fatal(err)
		}
		tools, _ := Tools(names)
		for _, l := range strings.Split(p, "\n") {
			for _, name := range toolName.FindAllString(l, -1) {
				if !slices.Contains(tools, name) {
					t.Errorf("%v: the prompt names %s, which the role's server lacks: %s", names, name, l)
				}
			}
		}
		for _, want := range []string{"`m8_play`, `m8_stop`", "`m8_docs(topic)`", "`m8_midi_cue`"} {
			if !strings.Contains(p, want) {
				t.Errorf("%v: the prompt lacks %s", names, want)
			}
		}
	}
	perform, _ := Tools([]string{"perform"})
	for _, want := range []string{"m8_midi_mappings", "m8_listen"} {
		if !slices.Contains(perform, want) {
			t.Errorf("perform lacks %s, which its prompt or its tools' answers send it to", want)
		}
	}
}

func TestKeepRows(t *testing.T) {
	t.Parallel()
	tools := []string{"m8_play", "m8_stop", "m8_docs", "m8_project"}
	for in, want := range map[string]string{
		"| play, stop | `m8_play`, `m8_stop`; `m8_midi_cue` |":    "| play, stop | `m8_play`, `m8_stop` |",
		"| look up | `m8_manual(query)`, `m8_docs(topic)` |":      "| look up | `m8_docs(topic)` |",
		"| a swing | `m8_groove`, then `m8_project` GROOVE |":     "",
		"| a swing | `m8_project` GROOVE, then `m8_groove` |":     "",
		"| a fill | `m8_midi_note` on a track; on the beat |":     "",
		"| save; load | `m8_save`; `m8_load` |":                   "",
		"| Move | How |":                                          "| Move | How |",
		"- **Cues.** `m8_midi_cue` starts a row (not in a table)": "- **Cues.** `m8_midi_cue` starts a row (not in a table)",
	} {
		if got := keepRows(in, tools); got != want {
			t.Errorf("keepRows(%q) = %q, want %q", in, got, want)
		}
	}
}
