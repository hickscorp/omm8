package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"omm8/internal/manual"
)

// manualHelp is the help of the --manual flag of serve, bridge and manual.
const manualHelp = "a copy of the M8 manual, PDF or text (default: download it on first use)"

// readManual looks something up in the M8 manual, as m8_manual does: the
// sections matching the words given, a page with --page, else the
// contents.
func readManual(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("manual", flag.ContinueOnError)
	path := fs.String("manual", "", manualHelp)
	page := fs.String("page", "", "read this page whole, by its printed number")
	if _, err := parseWithSettings(fs, "manual", args); err != nil {
		return err
	}
	m, err := manual.Load(ctx, manual.Options{Path: *path})
	if err != nil {
		return err
	}
	switch query := strings.Join(fs.Args(), " "); {
	case *page != "":
		i, ok := m.FindPage(*page)
		if !ok {
			return fmt.Errorf("the manual has no page %q", *page)
		}
		fmt.Fprint(out, m.PageText(i))
	case query != "":
		fmt.Fprint(out, m.Answer(query, 1<<20))
	default:
		fmt.Fprint(out, m.Contents())
	}
	return nil
}
