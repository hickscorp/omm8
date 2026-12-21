package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"omm8/skills"
)

// prompt prints a system prompt for the roles named, from their skills, for
// agents that take one at startup (omp --system-prompt).
func prompt(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		var b strings.Builder
		b.WriteString("usage: omm8 prompt ROLE [ROLE...]\n\nThe roles:\n")
		for _, r := range skills.Roles() {
			fmt.Fprintf(&b, "  %-10s you %s (skill %s)\n", r.Name, r.Does, r.Skill)
		}
		if len(args) == 0 {
			return errors.New(b.String())
		}
		_, err := io.WriteString(out, b.String())
		return err
	}
	text, err := skills.Prompt(splitList(args))
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, text)
	return err
}

// splitList takes names given as separate arguments, comma-separated, or
// both: "perform conduct" or "perform,conduct".
func splitList(args []string) []string {
	var names []string
	for _, a := range args {
		for _, n := range strings.Split(a, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
		}
	}
	return names
}
