package manual

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// unit is a span of the manual a search ranks: a section, or a page when
// the manual has no outline.
type unit struct {
	title      string
	page, line int // where it starts
	endPage    int // where it ends: endPage, endLine excluded
	endLine    int
}

// units are the spans a search ranks.
func (m *Manual) units() []unit {
	var out []unit
	if len(m.Sections) == 0 {
		for i := range m.Pages {
			out = append(out, unit{title: m.PageLabel(i), page: i, endPage: i + 1})
		}
		return out
	}
	for i, s := range m.Sections {
		u := unit{title: s.Title, page: s.Page, line: s.Line, endPage: len(m.Pages)}
		if i+1 < len(m.Sections) {
			u.endPage, u.endLine = m.Sections[i+1].Page, m.Sections[i+1].Line
		}
		out = append(out, u)
	}
	return out
}

// lines are a unit's lines, each with the index of its page.
func (m *Manual) lines(u unit) (lines []string, pages []int) {
	for pi := u.page; pi < len(m.Pages) && pi <= u.endPage; pi++ {
		p := m.Pages[pi]
		from, to := 0, len(p.Lines)
		if pi == u.page {
			from = u.line
		}
		if pi == u.endPage {
			to = min(u.endLine, to)
		}
		for li := from; li < to; li++ {
			lines = append(lines, p.Lines[li])
			pages = append(pages, pi)
		}
	}
	return lines, pages
}

// span cites the pages of a unit: "p. 22" or "p. 22-23".
func (m *Manual) span(pages []int, start int) string {
	if len(pages) == 0 {
		return m.PageLabel(start)
	}
	first, last := m.PageLabel(pages[0]), m.PageLabel(pages[len(pages)-1])
	if first == last {
		return first
	}
	return first + "-" + strings.TrimPrefix(last, "p. ")
}

// stopWords are words too common to search for.
var stopWords = map[string]bool{"a": true, "an": true, "and": true, "are": true, "do": true, "does": true, "for": true,
	"how": true, "i": true, "in": true, "is": true, "it": true, "of": true, "on": true, "or": true, "the": true,
	"to": true, "what": true, "when": true, "with": true}

// words are the words of a query to search for, in lower case.
func words(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '.'
	}) {
		w = strings.Trim(w, ".")
		if w != "" && !stopWords[w] && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Hit is a span of the manual that matches a search.
type Hit struct {
	Title   string
	Pages   string // "p. 22-23"
	Matched int    // how many of the query's words it has
	Score   int
	Lines   []string
	words   []string
}

// Search ranks the manual's sections (its pages, without an outline) by
// how many of the query's words they have, then by how often, a word in a
// title counting more. It answers the best limit.
func (m *Manual) Search(query string, limit int) []Hit {
	ws := words(query)
	if len(ws) == 0 {
		return nil
	}
	var hits []Hit
	for _, u := range m.units() {
		lines, pages := m.lines(u)
		body := strings.ToLower(strings.Join(lines, "\n"))
		title := strings.ToLower(u.title)
		h := Hit{Title: u.title, Pages: m.span(pages, u.page), Lines: lines, words: ws}
		for _, w := range ws {
			n := strings.Count(body, w)
			t := strings.Count(title, w)
			if n+t > 0 {
				h.Matched++
				h.Score += n + 5*t
			}
		}
		if h.Matched > 0 {
			hits = append(hits, h)
		}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		if a.Matched != b.Matched {
			return b.Matched - a.Matched
		}
		return b.Score - a.Score
	})
	return hits[:min(limit, len(hits))]
}

// Snippets are the lines of a hit with one of the query's words, with the
// line before and after, "..." between the runs, at most max lines.
func (h Hit) Snippets(max int) []string {
	keep := make([]bool, len(h.Lines))
	for i, l := range h.Lines {
		low := strings.ToLower(l)
		for _, w := range h.words {
			if strings.Contains(low, w) {
				for j := max0(i - 1); j <= i+1 && j < len(h.Lines); j++ {
					keep[j] = true
				}
				break
			}
		}
	}
	var out []string
	for i, k := range keep {
		if len(out) >= max {
			out = append(out, "...")
			break
		}
		if !k {
			continue
		}
		if i > 0 && !keep[i-1] && len(out) > 0 {
			out = append(out, "...")
		}
		out = append(out, h.Lines[i])
	}
	return out
}

// max0 is n, or 0 when n is negative.
func max0(n int) int { return max(n, 0) }

// Answer renders a search for m8_manual: the best section whole when it is
// short, else its lines with the query's words, then the next best ones
// as snippets, in at most budget characters.
func (m *Manual) Answer(query string, budget int) string {
	hits := m.Search(query, 4)
	if len(hits) == 0 {
		return fmt.Sprintf("Nothing in the manual matches %q. Try other words, or no query for the contents.", query)
	}
	var b strings.Builder
	b.WriteString(m.header())
	for i, h := range hits {
		lines := h.Snippets(12)
		if i == 0 && len(strings.Join(h.Lines, "\n")) <= budget/2 {
			lines = h.Lines
		}
		part := fmt.Sprintf("\n## %s [%s]\n%s\n", h.Title, h.Pages, strings.Join(lines, "\n"))
		if b.Len()+len(part) > budget {
			if i == 0 {
				part = strings.ToValidUTF8(part[:max0(budget-b.Len())], "") + "\n[cut: ask for the page]\n"
			} else {
				fmt.Fprintf(&b, "\nAlso: %s [%s]", h.Title, h.Pages)
				continue
			}
		}
		b.WriteString(part)
	}
	return b.String()
}

// PageText renders a page for m8_manual.
func (m *Manual) PageText(i int) string {
	p := m.Pages[i]
	return fmt.Sprintf("%s\n## %s\n%s\n", m.header(), m.PageLabel(i), strings.Join(p.Lines, "\n"))
}

// Contents renders the outline: each section with the page it starts on.
func (m *Manual) Contents() string {
	var b strings.Builder
	b.WriteString(m.header())
	if len(m.Sections) == 0 {
		fmt.Fprintf(&b, "\nThis copy has no outline: %d pages; search it with a query, or read a page.\n", len(m.Pages))
		return b.String()
	}
	b.WriteString("\n")
	for _, s := range m.Sections {
		fmt.Fprintf(&b, "%s%s [%s]\n", strings.Repeat("  ", s.Depth), s.Title, m.PageLabel(s.Page))
	}
	return b.String()
}

// header names the manual an answer comes from.
func (m *Manual) header() string {
	edition := ""
	if m.Edition != "" {
		edition = ", edition " + m.Edition
	}
	return fmt.Sprintf("M8 Operation Manual (Dirtywave%s), from %s.\n", edition, m.Source)
}
