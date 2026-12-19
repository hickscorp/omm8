// Package reference is the M8 reference for agents (m8_docs), digested
// from the official manual and embedded in the binary.
package reference

import (
	"embed"
	"slices"
	"strings"
)

//go:embed topics/*.md
var files embed.FS

// Topics lists the topics, sorted.
func Topics() []string {
	entries, _ := files.ReadDir("topics")
	var out []string
	for _, e := range entries {
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	slices.Sort(out)
	return out
}

// Topic returns a topic's text.
func Topic(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !slices.Contains(Topics(), name) {
		return "", false
	}
	b, err := files.ReadFile("topics/" + name + ".md")
	return string(b), err == nil
}
