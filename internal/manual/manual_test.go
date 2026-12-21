package manual

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sample is a small manual: contents, then two pages with headings.
func sample(t *testing.T) *Manual {
	t.Helper()
	pages := []Page{
		newPage(1, []string{"Table of Contents", "Views 2", "Instrument Pool View 2"}),
		newPage(2, []string{"Views", "The M8 has views.", "Instrument Pool View",
			"An overview of all instrument slots.", "[SHIFT]+[UP] from the modulators.", "22"}),
		newPage(3, []string{"Mixer View", "Levels of the tracks.", "23"}),
	}
	m, err := build(pages, []Section{{Title: "Views"}, {Title: "Instrument Pool View", Depth: 1}, {Title: "Mixer View", Depth: 1}})
	if err != nil {
		t.Fatal(err)
	}
	m.Source = "test"
	return m
}

func TestSections(t *testing.T) {
	m := sample(t)
	if len(m.Sections) != 3 || m.Sections[1].Page != 1 || m.Sections[1].Line != 2 {
		t.Fatalf("sections %+v", m.Sections)
	}
	if m.Pages[1].Printed != "22" {
		t.Fatalf("printed %q", m.Pages[1].Printed)
	}
	got := m.Contents()
	if !strings.Contains(got, "\n  Instrument Pool View [p. 22]\n") || !strings.Contains(got, "Mixer View [p. 23]") {
		t.Fatalf("contents:\n%s", got)
	}
}

func TestSearch(t *testing.T) {
	m := sample(t)
	hits := m.Search("how do I open the instrument pool?", 3)
	if len(hits) == 0 || hits[0].Title != "Instrument Pool View" || hits[0].Pages != "p. 22" {
		t.Fatalf("hits %+v", hits)
	}
	if got := hits[0].Lines; len(got) != 3 || got[2] != "[SHIFT]+[UP] from the modulators." {
		t.Fatalf("lines %q", got)
	}
	a := m.Answer("instrument pool", 2000)
	if !strings.Contains(a, "## Instrument Pool View [p. 22]\nInstrument Pool View\nAn overview") {
		t.Fatalf("answer:\n%s", a)
	}
	if a := m.Answer("zebra", 2000); !strings.HasPrefix(a, "Nothing in the manual matches") {
		t.Fatalf("no match: %s", a)
	}
	if i, ok := m.FindPage("p. 23"); !ok || !strings.Contains(m.PageText(i), "Levels of the tracks.") {
		t.Fatalf("page 23: %d %v", i, ok)
	}
	if _, ok := m.FindPage("99"); ok {
		t.Fatal("page 99 found")
	}
}

func TestFromText(t *testing.T) {
	m, err := FromText("Intro\n1\n\fThe mixer sets levels.\n2\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sections) != 0 || m.Pages[1].Printed != "2" {
		t.Fatalf("%+v", m)
	}
	if hits := m.Search("mixer", 3); len(hits) != 1 || hits[0].Title != "p. 2" {
		t.Fatalf("hits %+v", hits)
	}
}

// tinyPDF is a PDF of one page per text, each line drawn on its own row.
func tinyPDF(pages ...[]string) []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(s string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	b.WriteString("%PDF-1.4\n")
	n := len(pages)
	kids := make([]string, n)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, lines := range pages {
		var s strings.Builder
		for j, l := range lines {
			fmt.Fprintf(&s, "BT /F1 12 Tf 1 0 0 1 50 %d Tm (%s) Tj ET\n", 750-40*j, l)
		}
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", s.Len(), s.String()))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

func TestDownload(t *testing.T) {
	doc := tinyPDF([]string{"The mixer sets levels.", "7"})
	sum := sha256.Sum256(doc)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write(doc)
	}))
	defer srv.Close()
	dir := t.TempDir()
	o := Options{CacheDir: dir, URL: srv.URL, SHA256: hex.EncodeToString(sum[:])}
	for range 2 { // the second load comes from the cache
		m, err := Load(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		if hits := m.Search("levels", 1); len(hits) != 1 || hits[0].Pages != "p. 7" {
			t.Fatalf("hits %+v, pages %+v", hits, m.Pages)
		}
	}
	if calls != 1 {
		t.Fatalf("%d downloads", calls)
	}
	o.SHA256, o.CacheDir = strings.Repeat("0", 64), t.TempDir()
	if _, err := Load(context.Background(), o); err == nil || !strings.Contains(err.Error(), "--manual") {
		t.Fatalf("wrong file: %v", err)
	}
	// A copy on disk instead.
	path := filepath.Join(t.TempDir(), "m8.pdf")
	os.WriteFile(path, doc, 0o644)
	m, err := Load(context.Background(), Options{Path: path})
	if err != nil || m.Source != path || len(m.Search("mixer", 1)) != 1 {
		t.Fatalf("copy: %v %+v", err, m)
	}
}

// The pin is the one tools/pins.sh fetches for development.
func TestPin(t *testing.T) {
	b, err := os.ReadFile("../../tools/pins.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"MANUAL_URL": URL, "MANUAL_SHA256": SHA256} {
		m := regexp.MustCompile(name + `="([^"]+)"`).FindSubmatch(b)
		if m == nil || string(m[1]) != want {
			t.Errorf("%s in tools/pins.sh is not the pin of internal/manual", name)
		}
	}
}

// The real manual, when tools/fetch.sh manual has fetched it.
func TestRealManual(t *testing.T) {
	path := "../../tools/cache/manual.pdf"
	if _, err := os.Stat(path); err != nil {
		t.Skip("no tools/cache/manual.pdf (tools/fetch.sh manual)")
	}
	m, err := Load(context.Background(), Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if m.Edition != Edition || len(m.Sections) < 40 {
		t.Fatalf("edition %q, %d sections", m.Edition, len(m.Sections))
	}
	hits := m.Search("instrument pool", 3)
	if len(hits) == 0 || !strings.HasPrefix(hits[0].Title, "Instrument Pool View") || hits[0].Pages != "p. 22-23" {
		t.Fatalf("hits %+v", hits)
	}
}
