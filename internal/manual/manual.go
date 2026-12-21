// Package manual is the M8's operation manual, for m8_manual and omm8
// manual: its pages as text, its sections by title, and a word search.
//
// The manual is Dirtywave's, so omm8 doesn't ship it. On first use it
// downloads the edition it pins, checks it against its SHA-256, reads the
// text out of the PDF and keeps that text in the user's cache directory
// (~/.cache/omm8 on Linux). A copy on disk, a PDF or the text of one with a
// form feed between pages, can stand in for the download (--manual, or
// "manual" in a settings file): for a machine without internet, or another
// edition.
package manual

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// The edition omm8 pins: tools/pins.sh pins the same file for development
// (a test checks that they agree).
//
// The SHA-256 is a security check, not only a version check. A PDF is a
// complex format, and the parser (a third-party library) runs on whatever
// bytes it is given: a crafted file could crash it, exhaust memory or
// exploit a bug in it. Its text also reaches the agent as m8_manual's
// answers, so a poisoned manual could carry instructions meant for the
// agent (prompt injection). Anyone who can change what the URL serves (a
// compromised CDN, a hijacked link, a man in the middle) could publish one.
// So a download is parsed only when its hash is the pinned one; any other
// file is refused before the parser sees it. Never relax this to "any PDF
// at the URL": a new edition means a new pin, checked by a person.
//
// A copy given with --manual is not checked against the pin (another
// edition must stay possible): the user chose that file, so it is trusted
// as much as anything else on their disk. Answers name its path. The
// cached text, written after a checked download, is trusted the same way:
// it is in the user's own cache directory.
const (
	URL     = "https://cdn.shopify.com/s/files/1/0455/0485/6229/files/m8_operation_manual_v20260421.pdf?v=1776791699"
	SHA256  = "006360bd2a2819e900d785b8ed4bafdc14030eb74acc4add265fdaca65dbeac7"
	Edition = "2026-04-21"
)

// maxSize bounds the download: the pinned PDF is about 4 MB.
const maxSize = 64 << 20

// Page is one page of the manual.
type Page struct {
	// Number is the page in the file, from 1; Printed is the number printed
	// at its foot, which the manual's own contents and m8_docs cite ("" when
	// none).
	Number  int      `json:"number"`
	Printed string   `json:"printed,omitempty"`
	Lines   []string `json:"lines"`
}

// Section is a heading of the manual's outline, found on its page.
type Section struct {
	Title string `json:"title"`
	Depth int    `json:"depth"` // 0 for a chapter
	Page  int    `json:"page"`  // index in Pages
	Line  int    `json:"line"`  // index in the page's Lines
}

// Manual is the manual as text.
type Manual struct {
	Edition  string    `json:"edition"`
	Source   string    `json:"-"` // where it was read from, for answers
	Pages    []Page    `json:"pages"`
	Sections []Section `json:"sections"`
}

// Options say where the manual comes from.
type Options struct {
	// Path is a copy on disk (PDF, or text with a form feed between pages);
	// empty downloads the pinned edition.
	Path string
	// CacheDir keeps the downloaded edition's text; empty is omm8's
	// directory in the user's cache directory.
	CacheDir string
	// URL and SHA256 override the pin (tests).
	URL, SHA256 string
	// Client downloads; nil is a client with a one-minute timeout.
	Client *http.Client
}

// Load reads the manual: from Path, else from the cache, else by
// downloading it (and filling the cache).
func Load(ctx context.Context, o Options) (*Manual, error) {
	if o.Path != "" {
		return loadFile(o.Path)
	}
	url, sum := o.URL, o.SHA256
	if url == "" {
		url, sum = URL, SHA256
	}
	dir := o.CacheDir
	if dir == "" {
		d, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("no cache directory for the manual (%v): give a copy of it with --manual", err)
		}
		dir = filepath.Join(d, "omm8")
	}
	cache := filepath.Join(dir, "manual-"+sum[:12]+".json")
	if b, err := os.ReadFile(cache); err == nil {
		var m Manual
		if err := json.Unmarshal(b, &m); err == nil && len(m.Pages) > 0 {
			m.Source = cache
			return &m, nil
		}
	}
	b, err := download(ctx, o.Client, url, sum)
	if err != nil {
		return nil, fmt.Errorf("could not download the M8 manual (%v): download it from dirtywave.com and give its path "+
			"with --manual, or \"manual\" in a settings file", err)
	}
	m, err := FromPDF(b)
	if err != nil {
		return nil, err
	}
	m.Edition, m.Source = Edition, cache
	if o.URL != "" {
		m.Edition = ""
	}
	if j, err := json.Marshal(m); err == nil && os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(cache, j, 0o644) // without a cache, the next run downloads again
	}
	return m, nil
}

// download fetches url and checks its SHA-256.
func download(ctx context.Context, c *http.Client, url, sum string) ([]byte, error) {
	if c == nil {
		c = &http.Client{Timeout: time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSize {
		return nil, fmt.Errorf("%s is over %d MB", url, maxSize>>20)
	}
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("%s is not the edition omm8 knows (its SHA-256 differs)", url)
	}
	return b, nil
}

// loadFile reads a copy of the manual on disk.
func loadFile(path string) (*Manual, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the manual: %w", err)
	}
	var m *Manual
	if bytes.HasPrefix(b, []byte("%PDF")) {
		m, err = FromPDF(b)
	} else {
		m, err = FromText(string(b))
	}
	if err != nil {
		return nil, fmt.Errorf("the manual %s: %w", path, err)
	}
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) == SHA256 {
		m.Edition = Edition
	}
	m.Source = path
	return m, nil
}

// FromPDF reads a PDF's text, page by page, and its outline.
func FromPDF(b []byte) (m *Manual, err error) {
	defer func() { // the reader panics on some malformed files
		if r := recover(); r != nil {
			m, err = nil, fmt.Errorf("unreadable PDF: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("unreadable PDF: %w", err)
	}
	pages := make([]Page, 0, r.NumPage())
	for n := 1; n <= r.NumPage(); n++ {
		p := r.Page(n)
		if p.V.IsNull() {
			continue
		}
		rows, err := p.GetTextByRow()
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", n, err)
		}
		var lines []string
		for _, row := range rows {
			var s strings.Builder
			for _, w := range row.Content {
				s.WriteString(w.S)
			}
			lines = append(lines, s.String())
		}
		pages = append(pages, newPage(n, lines))
	}
	var outline []Section
	var walk func(o pdf.Outline, depth int)
	walk = func(o pdf.Outline, depth int) {
		for _, c := range o.Child {
			outline = append(outline, Section{Title: clean(c.Title), Depth: depth})
			walk(c, depth+1)
		}
	}
	walk(r.Outline(), 0)
	return build(pages, outline)
}

// FromText reads the text of a PDF with a form feed between pages, as
// pdftotext writes it. It has no outline: the search is by page.
func FromText(s string) (*Manual, error) {
	var pages []Page
	for i, text := range strings.Split(s, "\f") {
		pages = append(pages, newPage(i+1, strings.Split(text, "\n")))
	}
	return build(pages, nil)
}

// printedRe matches a page number printed alone on a line.
var printedRe = regexp.MustCompile(`^\d{1,3}$`)

// newPage makes a page of lines, cleaned, and takes the printed page
// number off its last line.
func newPage(n int, raw []string) Page {
	p := Page{Number: n}
	for _, l := range raw {
		p.Lines = append(p.Lines, strings.TrimRight(strings.ReplaceAll(l, "\u00a0", " "), " \t\r"))
	}
	for len(p.Lines) > 0 && strings.TrimSpace(p.Lines[len(p.Lines)-1]) == "" {
		p.Lines = p.Lines[:len(p.Lines)-1]
	}
	if k := len(p.Lines) - 1; k >= 0 && printedRe.MatchString(strings.TrimSpace(p.Lines[k])) {
		p.Printed, p.Lines = strings.TrimSpace(p.Lines[k]), p.Lines[:k]
	}
	return p
}

// build finds each outline heading on its page, in order, after the
// table of contents (which lists them all).
func build(pages []Page, outline []Section) (*Manual, error) {
	if len(pages) == 0 {
		return nil, errors.New("no pages")
	}
	m := &Manual{Pages: pages}
	page, line := 0, 0
	for i, p := range pages { // start after the contents
		for _, l := range p.Lines {
			if strings.EqualFold(clean(l), "Table of Contents") {
				page, line = i+1, 0
			}
		}
		if page > 0 {
			break
		}
	}
	for _, s := range outline {
		if pi, li, ok := find(pages, page, line, s.Title); ok {
			s.Page, s.Line = pi, li
			m.Sections = append(m.Sections, s)
			page, line = pi, li+1
		}
	}
	return m, nil
}

// find looks for a line that is title, from page, line on.
func find(pages []Page, page, line int, title string) (int, int, bool) {
	for pi := page; pi < len(pages); pi++ {
		from := 0
		if pi == page {
			from = line
		}
		for li := from; li < len(pages[pi].Lines); li++ {
			if strings.EqualFold(clean(pages[pi].Lines[li]), title) {
				return pi, li, true
			}
		}
	}
	return 0, 0, false
}

// clean trims s and collapses its spaces.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// PageLabel is how answers cite a page: its printed number, else its
// number in the file.
func (m *Manual) PageLabel(i int) string {
	if p := m.Pages[i]; p.Printed != "" {
		return "p. " + p.Printed
	}
	return "page " + strconv.Itoa(m.Pages[i].Number) + " of the file"
}

// FindPage finds a page by its printed number, else by its number in the
// file; ok is false when there is none.
func (m *Manual) FindPage(n string) (int, bool) {
	n = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n), "p."))
	for i, p := range m.Pages {
		if p.Printed != "" && p.Printed == n {
			return i, true
		}
	}
	if k, err := strconv.Atoi(n); err == nil {
		for i, p := range m.Pages {
			if p.Number == k {
				return i, true
			}
		}
	}
	return 0, false
}
