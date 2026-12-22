// Package mcpserver exposes the M8 to AI agents as MCP tools: the screen,
// presses, declarative writes with receipts, reads, playback, MIDI and the
// M8 reference. Tool names, arguments and answers are kept stable: agents
// and the m8-compose skill rely on them.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"omm8/internal/recipe"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/bridge"
	"omm8/internal/device"
	"omm8/internal/manual"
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
const Instructions = `You play a Dirtywave M8 tracker over USB (its remote display and MIDI),
as a musician with expertise in music theory, songwriting and live
performance. A person may be playing the same M8 by hand at the same time:
treat it as a jam with them.

Reading (no presses)
- m8_state: view, cursor, playback, and the cells the user changed since
  your last call. Call it before acting, and often while the user plays.
- m8_read: song, chain, phrase, table, groove or instrument, as JSON.
- m8_listen: hear what plays (levels, clipping, silences, spectrum).
  Listen after each change (start_playback=true if stopped).

Writing
- State the result: give the values you want; only cells that differ are
  pressed, so repeating a call changes nothing. exact=true also empties
  what you didn't give.
- m8_write_phrase (or m8_write_chain, a chain's phrases in one call)
  creates the chain and phrase it needs; m8_set_song,
  m8_set_chain, m8_set_phrase, m8_set_table, m8_instrument, m8_mixer,
  m8_project and m8_groove set existing ones.
- m8_effects sets chorus, delay and reverb; m8_eq the EQs; m8_scale the
  project's scales.
- m8_save and m8_load: only the save, or the song, the user asks for.
- Not idempotent: m8_song_rows (inserts song rows), m8_clone (a new number
  each call).
- Every write answers with receipts: each cell's value before and after.
- A chain or phrase used in several places is refused unless
  allow_shared=true: the change would apply to every use.

Answers start with a status
- ok: done.
- FAILED: why; the receipts say what changed before it failed.
- BUSY: the user is using the M8; nothing changed: retry in a moment.
- STOPPED: the user acted during the write; receipts so far.
- REFUSED: the safety guard blocked a press.

Sharing the M8 (one cursor)
- Writes wait for the user to leave the buttons alone, put their cursor
  back afterwards if they used the M8 in the last two minutes, and report
  what they changed meanwhile.
- force=true skips the wait: only when the user asked for this change now.
- When the user says they aren't using the M8: m8_claim(true). Writes then
  neither wait nor put the cursor back, until the user's next press (an
  answer says so). m8_claim(false) when they want it back.
- CC moves and notes never move the cursor, so use them for live changes
  while the user edits: m8_midi_map once (a write: it takes a turn), then
  m8_midi_cc to set or sweep the parameter; m8_midi_note plays a track's
  instrument.
- m8_midi_cue starts a song row in live mode, at the quantize point.
  Outside live mode it first enters it: a turn, which leaves the cursor
  in the song view.

Several calls at once
- m8_batch runs a list of tool calls in one call, with no wait between
  them: presses (expect checks the cursor before an EDIT), notes or CC
  moves timed with at_ms, or several writes. background=true runs it while
  you go on; m8_state shows it, wait_s waits for it, stop=true stops it.

Low level, when no tool above does it
- m8_screen: the screen as text. Row 3 is the view's title. The view map
  (bottom right) shows S C P I T (song, chain, phrase, instrument, table:
  shift+left/right) and the views above and below (shift+up/down).
- m8_press: buttons up down left right edit option shift play, combined
  with + and repeated with *N. EDIT inserts or confirms; edit+arrows change
  a value (left/right small, up/down large); edit+option deletes.
- Views remember their cursor: read the cursor line before every EDIT.
  During playback the M8 drops presses, and a view change right after
  another even when stopped; the mixer ignores the first press after it
  opens: move one step at a time.
- EDIT on dangerous items (NEW, LOAD, SAVE, USB-DRIVE, settings, prompts,
  file browsers) is refused unless the user asked for that action
  (allow_dangerous). A prompt open since before omm8 connected ignores
  remote buttons: ask the user to answer it.

The M8
- Song: rows 00-FF x tracks 1-8; each cell holds a chain number or is
  empty (--).
- Chain: rows 0-F, each a phrase number and a transpose.
- Phrase: steps 0-F, each a note, volume, instrument and 3 effects.
- Instruments 00-7F; each has its table (rows 0-F run alongside its notes).
  Tables 80-FF belong to no instrument: TBX runs one beside a track.
- Numbers are hex everywhere. m8_docs(topic) is the M8 reference: read it
  before using an effect command or feature you are unsure of.
- m8_manual looks up what m8_docs doesn't cover in Dirtywave's manual.

Making music
- Stay in the song's key and scale (m8_project shows SCALE), and write
  sections in phrase lengths that fit what is playing.
- One idea at a time, audible on its own; while the song plays, make
  changes land in time (m8_midi_cue in live mode starts a row on the beat).
- After each change, say in a sentence what you changed and where to hear
  it. Keep the receipts, so you can put it back.
- m8_table_recipe writes a table that varies as it plays; m8_conductor a
  track that directs the song on a timeline (fades, transposes).

How the song plays
- m8_play starts every track on one song row; each track then goes down
  its own column.
- An empty song cell is that track's loop point: it jumps back to the row
  after the empty cell above. From the song rows alone, a chain below a
  gap isn't reached from above it, and a track empty on the start row
  plays the chains above it.
- What changes that: SNG (song hop) or HOPFF (stop the track) in a
  phrase (not in tables), a cue (m8_midi_cue, live mode), the player.
- So fill every playing track across a section (rest a track with a chain
  of empty phrases, not an empty cell), and keep the chains of a song row
  the same length (m8_read song with lengths=true finds uneven rows).
- m8_play warnings and song write receipts: "track N: <fact> (song rows);
  flow FX: <SNG/HOPFF found | none>"; "flow FX not checked: ... unseen"
  means those phrases may change it (m8_read them); "unless cued" in live
  mode. m8_state unplayed: chains you put in the song not played yet.
`

// clientInstructionsCap is where some clients cut a server's instructions
// (omp keeps the first 4000 characters): what agents need to use the tools
// safely comes before it, and what the skills and m8_docs repeat (the M8,
// making music, how the song plays) after.
const clientInstructionsCap = 4000

// leanNote opens a lean server's instructions, after their first
// paragraph: an agent told elsewhere (a skill, a file, an answer) of a tool
// this server lacks should say so, not look for it.
const leanNote = `Only some tools
- This server offers only some of omm8's tools (serve --tools, or
  OMM8_TOOLS): composing, which needs phrase, instrument and mixer writes,
  may be out of reach. A tool that a description, a file, a skill or an
  answer names but you don't have is one of those: don't look for it.
  When the user asks for what your tools can't do, say so: it takes omm8
  with every tool.`

// toolName finds the tools a text names.
var toolName = regexp.MustCompile(`\bm8_[a-z_]+[a-z]`)

// instructions are the Instructions for a server with only the tools
// named, or every tool when none is: each bullet is tagged by the tools it
// names, and goes when the server lacks one of them, and its heading with
// the last of its bullets. A lean server (serve --tools) shouldn't send its
// agent to tools it doesn't have, and says it has only some (leanNote).
func instructions(only []string) string {
	if len(only) == 0 {
		return Instructions
	}
	var out []string
	for _, section := range strings.Split(strings.TrimSuffix(Instructions, "\n"), "\n\n") {
		var kept []string
		bullets, left := 0, 0
		for _, b := range blocks(section) {
			if !strings.HasPrefix(b, "- ") {
				kept = append(kept, b)
				continue
			}
			bullets++
			if slices.ContainsFunc(toolName.FindAllString(b, -1), func(t string) bool { return !slices.Contains(only, t) }) {
				continue
			}
			kept = append(kept, b)
			left++
		}
		if bullets == 0 || left > 0 {
			out = append(out, strings.Join(kept, "\n"))
		}
	}
	out = slices.Insert(out, 1, leanNote)
	return strings.Join(out, "\n\n") + "\n"
}

// blocks splits a section of the Instructions into its lines, each with the
// indented lines that continue it.
func blocks(section string) []string {
	var bs []string
	for _, l := range strings.Split(section, "\n") {
		if strings.HasPrefix(l, "  ") && len(bs) > 0 {
			bs[len(bs)-1] += "\n" + l
			continue
		}
		bs = append(bs, l)
	}
	return bs
}

// Options configure the server.
type Options struct {
	// Port is the M8's serial device; empty finds it.
	Port string
	// Record writes the session to this file; each reconnection to its
	// own, numbered: F, F.1, F.2...
	Record string
	// Logf reports what the server does, such as where it records; may be
	// nil.
	Logf func(format string, a ...any)
	// Version is reported to clients.
	Version string
	// Unverified allows EDIT on an M8 whose profile was never measured.
	Unverified bool
	// Audio records the M8's audio in the background (serve --audio), for
	// m8_state and m8_listen recent=true.
	Audio bool
	// Clock reads the M8's MIDI clock in the background (serve --clock),
	// for m8_state and the web UI's live strip.
	Clock bool
	// Recipes are the table recipes of m8_table_recipe; nil is omm8's own.
	Recipes map[string]recipe.Recipe
	// Manual says where m8_manual reads the manual from (serve --manual);
	// its zero value downloads the pinned edition on first use.
	Manual manual.Options
	// Tools, when not empty, are the only tools agents get (serve --tools):
	// a lean set for a role, which costs a small model fewer tokens a turn.
	// The web UI always has every tool.
	Tools []string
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

	// records counts the connections recorded so far (Options.Record),
	// under the turns lock. openM8 replaces device.Open in tests.
	records int
	openM8  func(context.Context, device.Options) (*device.Conn, error)

	mu         sync.Mutex // MIDI
	midi       midi.Out
	midiMaps   map[ccOn][]learnedMap // what each CC moves, as omm8 learned it
	mapsRead   time.Time             // when m8_midi_mappings last read the song's mappings, zero once stale
	mappedCCs  map[int]bool          // the CCs the song mapped then, to anything
	ramps      map[ccOn]*sweepRun    // the CC sweeps running
	noteOffs   map[int]heldNote      // notes m8_midi_note plays, until their note-off, by id
	noteID     int
	noteSends  sync.WaitGroup                                        // note-offs being sent: Close waits for them before closing the port
	openMIDI   func(card string) (midi.Out, error)                   // openMIDIDevice; a variable for tests
	openAudio  func(profile.Audio, func([]float32)) (audioIn, error) // openAudioDevice; a variable for tests
	listenMIDI func(context.Context, string, *midi.Clock) error      // listenMIDIDevice; a variable for tests
	closed     atomic.Bool                                           // Close has run: never open the M8 or MIDI again

	ui        uiClient                     // the web UI's MCP session (uiclient.go)
	uiStatus  atomic.Pointer[string]       // m8_state's "ui": nil without --ui
	conductor atomic.Pointer[ui.Conductor] // the last conductor m8_conductor wrote, for the web UI
	bat       batches                      // m8_batch's background batches (batch.go)
	hear      hearing                      // the background recording (hearing.go)
	clk       clocking                     // the background MIDI clock (clock.go)
	listening listeners                    // the m8_listen calls recording (listen.go)
	manual    manualDoc                    // m8_manual's manual, loaded on first use (manual.go)
	keyjazzAt lastKeyjazz                  // the last m8_keyjazz whose track showed (tools_screen.go): in the turns

	// conductorAt is where the last conductor m8_conductor wrote, or left
	// half written, is: the only chain replace=true may empty.
	conductorAt atomic.Pointer[conductorCell]

	// ownSaves are the songs m8_save saved in this session since the last
	// m8_load, by path in upper case: saving there again needs no overwrite.
	ownSaves sync.Map
	// saveDir is the directory of the last song m8_save saved: the next
	// save's default.
	saveDir atomic.Pointer[string]
}

// hardware opens the real M8, its MIDI and its audio. The tests replace it
// (TestMain), so that no test reaches an M8 plugged into the machine.
var hardware = struct {
	m8     func(context.Context, device.Options) (*device.Conn, error)
	midi   func(card string) (midi.Out, error)
	audio  func(profile.Audio, func([]float32)) (audioIn, error)
	listen func(context.Context, string, *midi.Clock) error
}{device.Open, openMIDIDevice, openAudioDevice, listenMIDIDevice}

// New returns a server; it ends with ctx.
func New(ctx context.Context, opts Options) *Server {
	p := profile.Fallback()
	s := &Server{ctx: ctx, opts: opts, model: model.New(&p.Firmware.Layout),
		midiMaps: map[ccOn][]learnedMap{}, ramps: map[ccOn]*sweepRun{}, noteOffs: map[int]heldNote{}, openMIDI: hardware.midi, openAudio: hardware.audio, listenMIDI: hardware.listen}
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
	record := s.recordPath()
	if open == nil {
		openM8 := s.openM8
		if openM8 == nil {
			openM8 = hardware.m8
		}
		open = func(ctx context.Context) (*device.Conn, error) {
			return openM8(ctx, device.Options{Port: s.opts.Port, Record: record, Unverified: s.opts.Unverified})
		}
	}
	conn, err := open(ctx)
	if err != nil {
		return nil, nil, err
	}
	if record != "" && s.opts.Open == nil {
		// The next connection gets the next file: a reconnect keeps the
		// recording of what led to it. A failed open's file is reused.
		s.records++
		s.logf("omm8: recording this connection to %s", record)
	}
	conn.WaitSettled(ctx, 150*time.Millisecond, 2*time.Second)
	p := conn.Profile()
	s.prof.Store(&p)
	s.model.MarkStale() // the M8 may have changed meanwhile
	octx, cancel := context.WithCancel(s.ctx)
	conn.SetKeyjazzCure(s.keyjazzCure) // omm8 owns the MIDI
	s.conn, s.obs, s.stopObs = conn, observer.Start(octx, conn, s.model), cancel
	s.cur.Store(conn)
	s.obs.ObserveNow()
	return conn, s.obs, nil
}

// recordPath is the file the next connection is recorded to: Options.Record
// for the first, then Record.1, Record.2... Empty: no recording. The turns
// lock is held.
func (s *Server) recordPath() string {
	if s.opts.Record == "" || s.records == 0 {
		return s.opts.Record
	}
	return fmt.Sprintf("%s.%d", s.opts.Record, s.records)
}

// logf reports through Options.Logf, if set.
func (s *Server) logf(format string, a ...any) {
	if s.opts.Logf != nil {
		s.opts.Logf(format, a...)
	}
}

// dropConn closes the current connection and its observer, if any. The
// turns lock is held.
func (s *Server) dropConn() {
	if s.conn == nil {
		return
	}
	s.stopObs()
	<-s.obs.Done() // it reads the connection: let it end first
	s.conn.Close()
	s.conn, s.obs = nil, nil
	s.cur.Store(nil)
}

// Close lets go of the M8 and the MIDI device.
func (s *Server) Close() {
	s.closed.Store(true)
	s.hear.stopHearing()
	s.clk.stopClock()
	// Background batches first: none sends a note after the note-offs below.
	s.bat.close()
	s.mu.Lock()
	for _, r := range s.ramps {
		r.stop()
	}
	held := slices.Collect(maps.Values(s.noteOffs))
	clear(s.noteOffs)
	s.mu.Unlock()
	// The note-offs whose time came are on their way: let them go out on
	// the port before it closes. They lock s.mu: never wait holding it.
	s.noteSends.Wait()
	s.mu.Lock()
	port := s.midi
	s.midi = nil // a closed port is never used again
	s.mu.Unlock()
	if port != nil {
		for _, n := range held { // no note keeps sounding
			port.NoteOff(n.channel, n.note)
		}
		port.Close()
	}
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

// Conductor is the last conductor track m8_conductor wrote, for the web UI.
func (s *Server) Conductor() *ui.Conductor { return s.conductor.Load() }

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
	// Shut down when ctx ends; a server that stops for another reason
	// unregisters this, so no goroutine waits on ctx for nothing.
	unregister := context.AfterFunc(ctx, func() {
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	})
	defer unregister()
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
//
// The link is made once the M8 is connected: its port is exclusive, so a
// second omm8 that can't have the M8 leaves the first's link alone. On the
// way out the link is removed only if it still points to this pty.
func (s *Server) ServePTY(ctx context.Context, link string, logf func(string, ...any)) error {
	pty, err := bridge.OpenPTY()
	if err != nil {
		return err
	}
	defer pty.Close()
	linked := false
	defer func() {
		if to, err := os.Readlink(link); linked && err == nil && to == pty.Path {
			os.Remove(link)
		}
	}()
	if link == "" {
		logf("omm8: m8c's device: %s", pty.Path)
	}
	go func() { <-ctx.Done(); pty.Close() }() // ends a blocked read
	for ctx.Err() == nil {
		conn, err := s.Connect(ctx)
		if err == nil && link != "" && !linked {
			// Replace a link left by an earlier run, but never another kind of file.
			if fi, err := os.Lstat(link); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				os.Remove(link)
			}
			if err := os.Symlink(pty.Path, link); err != nil {
				return err
			}
			linked = true
			logf("omm8: m8c's device: %s -> %s", link, pty.Path)
		}
		if err == nil {
			err = (&bridge.Bridge{Conn: conn, Model: s.model, Logf: logf, Redraw: s.redrawForM8c}).Run(ctx, pty)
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

// redrawForM8c redraws the screen for m8c (the bridge) as an action of
// omm8's, in its turn: no tool reads the blank screen the redraw starts
// with, and what it draws is not taken for the player's moves.
func (s *Server) redrawForM8c(ctx context.Context) error {
	return s.turns.Raw(ctx, func(c *device.Conn, _ *observer.Observer) error {
		end := c.BeginAction()
		defer end()
		return c.Redraw(ctx)
	})
}

// MCP returns the MCP server agents connect to: every tool, or those
// Options.Tools names.
func (s *Server) MCP() *mcp.Server { return s.mcpServer(s.opts.Tools) }

// mcpServer is an MCP server with the tools named, or every tool when none
// is.
func (s *Server) mcpServer(only []string) *mcp.Server {
	version := s.opts.Version
	if version == "" {
		version = "dev"
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "m8", Version: version}, &mcp.ServerOptions{Instructions: instructions(only)})
	s.addTools(srv, only)
	return srv
}

var (
	allToolsOnce  sync.Once
	allToolsNames []string
)

// allTools are the names of every tool, lean server or not. A function
// and not a sync.OnceValue: m8_batch, which the tools include, calls it.
func allTools() []string {
	allToolsOnce.Do(func() {
		ts := toolset{srv: mcp.NewServer(&mcp.Implementation{Name: "m8"}, nil), handlers: map[string]stepHandler{}}
		New(context.Background(), Options{}).addAll(ts)
		allToolsNames = slices.Sorted(maps.Keys(ts.handlers))
	})
	return allToolsNames
}

// CheckTools says which of the tools named don't exist.
func CheckTools(names []string) error {
	var unknown []string
	for _, n := range names {
		if !slices.Contains(allTools(), n) {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		err := fmt.Errorf("no tool %s", strings.Join(unknown, ", "))
		if strings.ContainsAny(strings.Join(unknown, ""), " \t") {
			err = fmt.Errorf("%w: tool names are comma-separated, such as m8_screen,m8_press", err)
		}
		return err
	}
	return nil
}

// Run serves MCP on stdin and stdout until the client leaves (stdin
// ends, or the program that started omm8 ends) or ctx ends, the web UI
// on uiListen and m8c's pty at ptyLink unless they are empty. Then it lets
// go of the M8 and returns within twice shutdownGrace, even when a tool
// call or the M8 doesn't answer: a server left running holds the M8.
func Run(ctx context.Context, opts Options, uiListen, ptyLink string, logf func(string, ...any)) error {
	if err := CheckTools(opts.Tools); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	if opts.Logf == nil {
		opts.Logf = logf
	}
	s := New(ctx, opts)
	// Stop the UI and the pty first, so nothing opens the M8 again while it
	// closes.
	defer func() {
		cancel()
		if within(shutdownGrace, s.Close) {
			logf("omm8: letting go of the M8 took over %v: exiting anyway", shutdownGrace)
		}
	}()
	s.StartBackground(ctx)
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
	gone := make(chan string, 2)
	go watchParent(ctx, os.Getppid, parentPoll, gone)
	in := &watchedStdin{ReadCloser: os.Stdin, gone: gone}
	return untilGone(ctx, func(ctx context.Context) error {
		return s.MCP().Run(ctx, &mcp.IOTransport{Reader: in, Writer: nopWriteCloser{os.Stdout}})
	}, gone, shutdownGrace, logf)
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
	g := map[string]profile.Grid{"chain": lay.Chain, "phrase": lay.Phrase, "table": lay.Table, "groove": lay.Groove}[kind]
	var out []string
	for _, c := range g.Columns {
		out = append(out, c.Name)
	}
	return out
}
