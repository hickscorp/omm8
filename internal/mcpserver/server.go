// Package mcpserver exposes the M8 to AI agents as MCP tools: the screen,
// presses, declarative writes with receipts, reads, playback, MIDI and the
// M8 reference. Tool names, arguments and answers are kept stable: agents
// and the m8-compose skill rely on them.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/bridge"
	"omm8/internal/device"
	"omm8/internal/midi"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/turns"
	"omm8/internal/ui"
	"omm8/internal/view"
)

// Instructions tell agents how to use the tools.
const Instructions = `You are operating a Dirtywave M8 tracker through its remote display
and its USB MIDI, possibly while a person uses the same M8 with its buttons.

Song structure: song rows (00-FF) x 8 tracks hold chain numbers; a chain is
16 rows of phrase numbers (+ transpose); a phrase is 16 steps (note, volume,
instrument, 3 effects); each instrument has a table (16 rows run alongside
its notes). Hex everywhere. m8_docs(topic) has the M8 reference (effects,
instruments, modulation, tables, shortcuts, live-performance): read it before
using commands you are unsure about.

Know before acting:
- m8_state: the M8's view, cursor, playback, and what the user changed
  since the last call (omm8's own changes are only counted). omm8 watches
  the screen all the time, so this reflects what the user does on the
  device. Call it often.
- m8_read: song rows, a chain, phrase, table or instrument as JSON (from what
  omm8 has seen when current, otherwise it visits the screen).

Write by stating the result (idempotent: only differing cells are touched,
repeating a call changes nothing):
- m8_write_phrase: notes at a song position, creating chain and phrase.
- m8_set_song / m8_set_chain / m8_set_phrase / m8_set_table / m8_instrument /
  m8_mixer (levels: MIX, track volumes, returns, DJ filter...):
  set cells by number; exact=true makes a chain/phrase/table exactly that.
Not idempotent, the one exception: m8_song_rows inserts song rows (copies
of a section, or empty rows) and moves the rows below down, all or nothing.
Every write returns receipts: each cell's value before and after. A phrase
used in several places (title mark) is refused unless allow_shared.

Sharing the M8 with the user (one cursor):
- Writes wait until the user has left the buttons alone for a moment, then
  answer BUSY if they keep going: retry later; force=true only when the user
  asked for this change right now.
- If the user acts during a write, it stops with STOPPED and the receipts so
  far; nothing is overwritten behind their back. Writes report what the user
  changed meanwhile.
- After a write, the user's cursor is put back where it was.
- MIDI never touches the cursor: use it for live moves while the user edits.
  m8_midi_map maps a CC to an instrument parameter once (a write); then
  m8_midi_cc sets or sweeps it instantly. m8_midi_cue cues song rows in live
  mode; m8_midi_note plays a track's instrument.

Several calls at once: m8_batch runs a list of tool calls in one call, so
you don't wait between them. Use it for a series of presses (with expect
to check the cursor before an EDIT), the notes of a melody or CC moves
timed with at_ms, or several writes. background=true runs it on its own
while you go on; m8_state shows it, wait_s=N waits for it to end (and
says why it failed), stop=true stops it.

Low level: m8_screen returns the screen as text (ruler, numbered rows,
cursor: the cells EDIT acts on, accent: highlighted text). Row 3 is the
view's title; the map at the bottom right has S C P I T (song, chain, phrase,
instrument, table, shift+left/right) with views above and below (shift+up/
down). m8_press presses buttons (up down left right edit option shift play,
combined with '+', repeated with '*N'). EDIT inserts or confirms, edit+arrows
change values (left/right small, up/down large), edit+option deletes. Views
remember their cursor: check the cursor line before pressing EDIT after
moves. EDIT on dangerous items (NEW, LOAD, SAVE, USB-DRIVE, settings, prompts,
file browsers) is refused unless the user explicitly asked for it. A prompt opened before omm8
reconnected ignores remote buttons: then ask the user to answer it.
`

// Options configure the server.
type Options struct {
	// Port is the M8's serial device; empty finds it.
	Port string
	// Record writes the session to this file.
	Record string
	// Version is reported to clients.
	Version string
	// Unverified allows EDIT on an M8 whose profile was never measured.
	Unverified bool
	// Open connects to the M8 instead of the serial port (tests).
	Open func(context.Context) (*device.Conn, error)
}

// Server is the M8 behind the MCP tools. It connects on the first tool
// call, and again after the connection is lost.
type Server struct {
	ctx   context.Context // the server's lifetime: the observer runs in it
	opts  Options
	model *model.Model
	turns *turns.Turns

	// Under the turns lock.
	conn    *device.Conn
	obs     *observer.Observer
	stopObs context.CancelFunc
	prof    atomic.Pointer[profile.Profile] // the M8's, once connected
	cur     atomic.Pointer[device.Conn]     // s.conn, for readers without the lock

	mu       sync.Mutex // MIDI
	midi     midi.Out
	midiMaps map[int]model.Key          // CC -> what omm8 mapped it to
	ramps    map[int]context.CancelFunc // CC -> its running sweep
	noteOffs map[int]func()             // pending note-offs of m8_midi_note, by id
	noteID   int
	closed   atomic.Bool // Close has run: never open the M8 or MIDI again

	ui       uiClient               // the web UI's MCP session (uiclient.go)
	uiStatus atomic.Pointer[string] // m8_state's "ui": nil without --ui
	bat      batches                // m8_batch's background batches (batch.go)
}

// New returns a server; it ends with ctx.
func New(ctx context.Context, opts Options) *Server {
	p := profile.Fallback()
	s := &Server{ctx: ctx, opts: opts, model: model.New(&p.Firmware.Layout),
		midiMaps: map[int]model.Key{}, ramps: map[int]context.CancelFunc{}, noteOffs: map[int]func(){}}
	s.turns = turns.New(s, s.model)
	return s
}

// Conn connects to the M8, or reconnects after an error. The turns lock
// is held.
func (s *Server) Conn(ctx context.Context) (*device.Conn, *observer.Observer, error) {
	if s.conn != nil && s.conn.Err() == nil {
		return s.conn, s.obs, nil
	}
	s.dropConn()
	if s.closed.Load() {
		return nil, nil, errors.New("omm8 is shutting down")
	}
	// Never open the M8 for a caller that has given up (such as Close).
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	open := s.opts.Open
	if open == nil {
		open = func(ctx context.Context) (*device.Conn, error) {
			return device.Open(ctx, device.Options{Port: s.opts.Port, Record: s.opts.Record, Unverified: s.opts.Unverified})
		}
	}
	conn, err := open(ctx)
	if err != nil {
		return nil, nil, err
	}
	conn.WaitSettled(ctx, 150*time.Millisecond, 2*time.Second)
	p := conn.Profile()
	s.prof.Store(&p)
	s.model.MarkStale() // the M8 may have changed meanwhile
	octx, cancel := context.WithCancel(s.ctx)
	s.conn, s.obs, s.stopObs = conn, observer.Start(octx, conn, s.model), cancel
	s.cur.Store(conn)
	s.obs.ObserveNow()
	return conn, s.obs, nil
}

// dropConn closes the current connection and its observer, if any. The
// turns lock is held.
func (s *Server) dropConn() {
	if s.conn == nil {
		return
	}
	s.stopObs()
	s.conn.Close()
	s.conn, s.obs = nil, nil
	s.cur.Store(nil)
}

// Close lets go of the M8 and the MIDI device.
func (s *Server) Close() {
	s.closed.Store(true)
	// Background batches first: none sends a note after the note-offs below.
	s.bat.close()
	s.mu.Lock()
	for _, stop := range s.ramps {
		stop()
	}
	for _, off := range s.noteOffs { // no note keeps sounding
		off()
	}
	clear(s.noteOffs)
	if s.midi != nil {
		s.midi.Close()
		s.midi = nil // a closed port is never used again
	}
	s.mu.Unlock()
	// Take the turns lock so no action is running while the connection
	// closes. The cancelled context keeps Conn from opening the M8 just to
	// close it again; Conn drops a broken connection itself.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.turns.Raw(ctx, func(*device.Conn, *observer.Observer) error {
		s.dropConn()
		return nil
	})
}

// Current is the connection, or nil before the first one (the UI).
func (s *Server) Current() *device.Conn { return s.cur.Load() }

// Connect connects to the M8, or reconnects after an error, waiting for
// a running action to end (the UI).
func (s *Server) Connect(ctx context.Context) (*device.Conn, error) {
	var c *device.Conn
	err := s.turns.Raw(ctx, func(conn *device.Conn, _ *observer.Observer) error { c = conn; return nil })
	return c, err
}

// Model is what omm8 knows of the project (the UI).
func (s *Server) Model() *model.Model { return s.model }

// LastAction is the last editor action's result (the UI).
func (s *Server) LastAction() (turns.Result, time.Time) { return s.turns.Last() }

// ServeUI serves the web UI on listen until ctx ends.
func (s *Server) ServeUI(ctx context.Context, listen string, ready func(addr string)) error {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           ui.Handler(s, ln.Addr().String()),
		ReadHeaderTimeout: 5 * time.Second,
		// Long-lived streams (the screen) end with ctx: Shutdown alone
		// would wait for them.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	if ready != nil {
		ready(ln.Addr().String())
	}
	if err := srv.Serve(ln); err != http.ErrServerClosed {
		return err
	}
	return nil
}

// uiRetry is how often serve tries the web UI's address again while
// another program holds it.
var uiRetry = 5 * time.Second

// serveUIRetrying serves the web UI on listen until ctx ends. While
// another program holds the address (another omm8 serve just starting or
// ending, an editor forwarding the port), it tries again every uiRetry, so
// the UI comes up once the address is free. m8_state's "ui" says where
// the UI is, or why it isn't.
func (s *Server) serveUIRetrying(ctx context.Context, listen string, logf func(string, ...any)) {
	said := ""
	for ctx.Err() == nil {
		err := s.ServeUI(ctx, listen, func(addr string) {
			u := "http://" + addr
			s.uiStatus.Store(&u)
			logf("omm8: UI on %s", u)
			said = ""
		})
		if err == nil || ctx.Err() != nil {
			return
		}
		if !errors.Is(err, syscall.EADDRINUSE) { // a bad address: trying again won't help
			why := fmt.Sprintf("not served: %v", err)
			s.uiStatus.Store(&why)
			logf("omm8: UI %s", why)
			return
		}
		why := fmt.Sprintf("not served: %v; omm8 tries %s again every %v", err, listen, uiRetry)
		s.uiStatus.Store(&why)
		if why != said {
			logf("omm8: UI %s", why)
			said = why
		}
		select {
		case <-ctx.Done():
		case <-time.After(uiRetry):
		}
	}
}

// ServePTY gives m8c a pseudo-terminal that behaves like the M8, linked
// from link (if not empty), until ctx ends. It reconnects to the M8 when
// the connection is lost.
func (s *Server) ServePTY(ctx context.Context, link string, logf func(string, ...any)) error {
	pty, err := bridge.OpenPTY()
	if err != nil {
		return err
	}
	defer pty.Close()
	where := pty.Path
	if link != "" {
		// Replace a link left by an earlier run, but never another kind of file.
		if fi, err := os.Lstat(link); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			os.Remove(link)
		}
		if err := os.Symlink(pty.Path, link); err != nil {
			return err
		}
		defer os.Remove(link)
		where = link + " -> " + pty.Path
	}
	logf("omm8: m8c's device: %s", where)
	go func() { <-ctx.Done(); pty.Close() }() // ends a blocked read
	for ctx.Err() == nil {
		conn, err := s.Connect(ctx)
		if err == nil {
			err = (&bridge.Bridge{Conn: conn, Model: s.model, Logf: logf}).Run(ctx, pty)
		}
		if err != nil && ctx.Err() == nil {
			logf("omm8: pty: %v", err)
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
	return nil
}

// MCP returns the MCP server with every tool.
func (s *Server) MCP() *mcp.Server {
	version := s.opts.Version
	if version == "" {
		version = "dev"
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "m8", Version: version}, &mcp.ServerOptions{Instructions: Instructions})
	s.addTools(srv)
	return srv
}

// Run serves MCP on stdin and stdout until the client leaves, the web UI
// on uiListen and m8c's pty at ptyLink unless they are empty.
func Run(ctx context.Context, opts Options, uiListen, ptyLink string, logf func(string, ...any)) error {
	ctx, cancel := context.WithCancel(ctx)
	s := New(ctx, opts)
	// Stop the UI and the pty first, so nothing opens the M8 again while it
	// closes.
	defer func() {
		cancel()
		s.Close()
	}()
	if uiListen != "" {
		go s.serveUIRetrying(ctx, uiListen, logf)
	}
	if ptyLink != "" {
		go func() {
			if err := s.ServePTY(ctx, ptyLink, logf); err != nil {
				logf("omm8: pty: %v", err)
			}
		}()
	}
	return s.MCP().Run(ctx, &mcp.StdioTransport{})
}

// screen is the screen for agents: the M8 and its profile, an open
// prompt, then the rendered text.
func screen(c *device.Conn) string {
	p := c.Profile()
	head := fmt.Sprintf("[%s fw %s]", p.Hardware.Name, p.Version)
	for _, n := range p.Notes {
		head += "\nguess: " + n
	}
	if !p.Verified() && !c.Unverified() {
		head += "\nomm8 has not measured this M8: EDIT is refused, so nothing is written. Ask the user to restart omm8 with --unverified to write anyway."
	}
	var q *string
	c.WithScreen(func(sc *raster.Screen) { q = view.PromptText(sc.Lines(), p.Firmware.Layout.Prompt) })
	if q != nil {
		head += fmt.Sprintf("\nA prompt is open: %s. OPTION cancels. If the M8 ignores the buttons (it does after a reconnect), "+
			"ask the user to answer it on the device.", quote(*q))
	}
	return head + "\n" + c.Render()
}

// midiOut opens the M8's MIDI device on first use.
func (s *Server) midiOut() (midi.Out, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() {
		return nil, errors.New("omm8 is shutting down")
	}
	if s.midi != nil {
		return s.midi, nil
	}
	h := s.profile().Hardware
	if !h.MIDI {
		return nil, fmt.Errorf("%s has no MIDI over USB", h.Name)
	}
	path, err := midi.Find(h.MIDIName)
	if err != nil {
		return nil, err
	}
	out, err := midi.Open(path)
	if err != nil {
		return nil, err
	}
	s.midi = out
	return out, nil
}

// profile is the M8's profile, or the fallback before it connected.
func (s *Server) profile() profile.Profile {
	if p := s.prof.Load(); p != nil {
		return *p
	}
	return profile.Fallback()
}

// columns is a grid's columns, in order.
func (s *Server) columns(kind string) []string {
	lay := s.profile().Firmware.Layout
	g := map[string]profile.Grid{"chain": lay.Chain, "phrase": lay.Phrase, "table": lay.Table}[kind]
	var out []string
	for _, c := range g.Columns {
		out = append(out, c.Name)
	}
	return out
}

func quote(s string) string { return raster.Quote(s) }

// text is a tool's plain text answer.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// failed is a tool's answer when the arguments are wrong: "FAILED: why".
func failed(format string, a ...any) *mcp.CallToolResult {
	return text("FAILED: " + fmt.Sprintf(format, a...))
}

// outOfRange is "FAILED: ..." when an argument is outside lo-hi, else nil.
// MIDI values are checked before anything is sent: masking them would play
// another note than the one asked for.
func outOfRange(what string, v, lo, hi int) *mcp.CallToolResult {
	if v < lo || v > hi {
		return failed("%s must be %d-%d, got %d", what, lo, hi, v)
	}
	return nil
}

// firstFailed is the first answer that is not nil, or nil.
func firstFailed(answers ...*mcp.CallToolResult) *mcp.CallToolResult {
	for _, a := range answers {
		if a != nil {
			return a
		}
	}
	return nil
}

// hexArg parses a hex argument, such as "0A"; what names it in the error.
func hexArg(value, what string) (int, error) {
	var n int
	v := strings.TrimSpace(value)
	if _, err := fmt.Sscanf(v, "%x", &n); err != nil || v == "" || strings.Trim(v, "0123456789abcdefABCDEF") != "" {
		return 0, fmt.Errorf("%s must be hex, got %s", what, quote(value))
	}
	if n > 0xFF {
		return 0, fmt.Errorf("%s must be 00-FF, got %s", what, quote(value))
	}
	return n, nil
}

// rowArg is a chain, phrase or table row: hex 0-F.
func rowArg(value, what string) (int, error) {
	n, err := hexArg(value, what)
	if err == nil && n > 0xF {
		err = fmt.Errorf("%s must be 0-F, got %s", what, quote(value))
	}
	return n, err
}

// trackArg is a track, 1-8.
func trackArg(t int) (int, error) {
	if t < 1 || t > 8 {
		return 0, fmt.Errorf("track must be 1-8, got %d", t)
	}
	return t, nil
}

// or is *p, or def when p is nil: the default of an optional argument.
func or[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// instrumentArg is an instrument number: hex 00-7F.
func instrumentArg(value, what string) (int, error) {
	n, err := hexArg(value, what)
	if err == nil && n > 0x7F {
		err = fmt.Errorf("%s must be 00-7F, got %s", what, quote(value))
	}
	return n, err
}

// maxNoteMS is the longest note m8_keyjazz and m8_midi_note play.
const maxNoteMS = 60_000

// noteOff sends off after d, or when the server closes, whichever is first.
func (s *Server) noteOff(d time.Duration, off func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteID++
	id := s.noteID
	var once sync.Once
	send := func() { once.Do(off) }
	s.noteOffs[id] = send
	time.AfterFunc(d, func() {
		s.mu.Lock()
		delete(s.noteOffs, id)
		s.mu.Unlock()
		send()
	})
}

// tracksArg is a range of tracks, "1-8", "3" or "2-4".
func tracksArg(value string) (first, last int, err error) {
	v := strings.TrimSpace(value)
	a, b, isRange := strings.Cut(v, "-")
	if !isRange {
		b = a
	}
	if _, err1 := fmt.Sscanf(strings.TrimSpace(a), "%d", &first); err1 != nil {
		return 0, 0, fmt.Errorf("tracks must be like 1-8 or 3, got %s", quote(value))
	}
	if _, err2 := fmt.Sscanf(strings.TrimSpace(b), "%d", &last); err2 != nil {
		return 0, 0, fmt.Errorf("tracks must be like 1-8 or 3, got %s", quote(value))
	}
	if first < 1 || last > 8 || first > last {
		return 0, 0, fmt.Errorf("tracks must be 1-8, first to last, got %s", quote(value))
	}
	return first, last, nil
}
