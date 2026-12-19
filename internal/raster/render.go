package raster

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Render is the screen as text for people and agents: a column ruler,
// numbered rows, then the cursor's cells and the text in the accent colour.
//
//	   0         1
//	   0123456789012345
//	 3  PHRASE 00
//	 6 <0 C-4 64 00 ---00
//	cursor: row 6 col 3-5 'C-4'
//	accent: r3c1 'PHRASE', r3c8 '00'
func (s *Screen) Render() string {
	lines := s.Lines()
	width := 0
	for _, l := range lines {
		width = max(width, utf8.RuneCountInString(l))
	}
	var tens, ones strings.Builder
	for i := range width {
		if i%10 == 0 {
			fmt.Fprintf(&tens, "%d", i/10)
		} else {
			tens.WriteByte(' ')
		}
		fmt.Fprintf(&ones, "%d", i%10)
	}
	out := []string{"   " + tens.String(), "   " + ones.String()}
	for i, l := range lines {
		out = append(out, fmt.Sprintf("%2d %s", i, l))
	}
	for _, h := range s.Cursor() {
		out = append(out, fmt.Sprintf("cursor: row %d col %d-%d %s", h.Row, h.ColStart, h.ColEnd, Quote(h.Text)))
	}
	if acc := s.Accents(); len(acc) > 0 {
		parts := make([]string, len(acc))
		for i, h := range acc {
			parts[i] = fmt.Sprintf("r%dc%d %s", h.Row, h.ColStart, Quote(strings.TrimSpace(h.Text)))
		}
		out = append(out, "accent: "+strings.Join(parts, ", "))
	}
	return strings.Join(out, "\n")
}

// Quote puts text in quotes for an answer: single quotes, unless the text
// holds a single quote and no double one, with backslashes, quotes, tabs
// and newlines escaped. The golden renders depend on it.
func Quote(s string) string {
	q := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		q = `"`
	}
	r := strings.NewReplacer(`\`, `\\`, q, `\`+q, "\n", `\n`, "\t", `\t`)
	return q + r.Replace(s) + q
}
