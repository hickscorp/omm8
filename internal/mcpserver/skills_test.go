package mcpserver

import (
	"context"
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
