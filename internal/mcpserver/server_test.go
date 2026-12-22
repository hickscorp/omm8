package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// client connects an MCP client to a server on a virtual M8.
func client(t *testing.T) (*mcp.ClientSession, *vm8.M8, *Server) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	m8 := vm8.New(profile.Fallback())
	s := New(ctx, Options{Open: func(ctx context.Context) (*device.Conn, error) {
		c, err := device.New(m8, nil)
		if err != nil {
			return nil, err
		}
		return c, c.Handshake(ctx)
	}})
	t.Cleanup(s.Close)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.MCP().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, m8, s
}

// call calls a tool and returns its text; a tool error fails the test.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			out = append(out, tc.Text)
		}
	}
	if res.IsError {
		t.Fatalf("%s: error %s", name, out)
	}
	return strings.Join(out, "\n")
}

func TestTools(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	want := "m8_batch m8_claim m8_clone m8_conductor m8_docs m8_effects m8_eq m8_goto m8_groove m8_instrument m8_instrument_pool m8_keyjazz m8_listen m8_load m8_manual m8_midi_cc m8_midi_cue m8_midi_map m8_midi_mappings m8_midi_note m8_mixer m8_play m8_press m8_project " +
		"m8_read m8_redraw m8_save m8_scale m8_screen m8_set_chain m8_set_phrase m8_set_song m8_set_table m8_song_rows m8_state m8_stop m8_table_recipe m8_write_chain m8_write_phrase"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("tools:\n%s\nwant\n%s", got, want)
	}
	// The web UI lists the same tools, with the same descriptions and input
	// schemas (its forms are built from them): it has no list of its own to
	// fall behind.
	uiTools, err := s.Tools(context.Background())
	if err != nil || len(uiTools) != len(names) {
		t.Fatalf("UI tools: %v, %d tools", err, len(uiTools))
	}
	agent := map[string]*mcp.Tool{}
	for _, tl := range res.Tools {
		agent[tl.Name] = tl
	}
	for _, tl := range uiTools {
		a, ok := agent[tl.Name]
		if !ok {
			t.Fatalf("the UI lists %s, which agents don't see", tl.Name)
		}
		schema, err := json.Marshal(a.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if tl.Description != a.Description || string(tl.InputSchema) != string(schema) {
			t.Errorf("%s: the UI's description or schema differs from the agent's", tl.Name)
		}
		if !strings.Contains(string(tl.InputSchema), `"type":"object"`) {
			t.Fatalf("%s: schema %s", tl.Name, tl.InputSchema)
		}
	}
}

func TestWriteAndRead(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	out := call(t, cs, "m8_write_phrase", map[string]any{
		"track": 1, "song_row": "00", "chain_row": "0",
		"steps": []map[string]any{{"row": "0", "note": "C-4", "volume": "40"}, {"row": "4", "note": "OFF"}},
	})
	if !strings.HasPrefix(out, "ok\nwritten: [") || !strings.Contains(out, `"cell":"phrase 00 row 4 note","before":"---","after":"OFF"`) {
		t.Fatalf("write: %s", out)
	}
	if m8.Phrases[0][0].Note != 48 {
		t.Fatalf("phrase 00 row 0 note %d", m8.Phrases[0][0].Note)
	}
	// The phrase was seen while writing it: no visit.
	out = call(t, cs, "m8_read", map[string]any{"what": "phrase", "number": "00"})
	var read struct {
		Source string
		Shared *bool
		Rows   map[string]map[string]string
	}
	body, ok := strings.CutPrefix(out, "ok\n")
	if !ok {
		t.Fatalf("read, no status line: %s", out)
	}
	if err := json.Unmarshal([]byte(body), &read); err != nil {
		t.Fatalf("read: %v\n%s", err, out)
	}
	if read.Source != "seen" || read.Shared == nil || *read.Shared || read.Rows["0"]["note"] != "C-4" || read.Rows["4"]["note"] != "OFF" {
		t.Fatalf("read: %s", out)
	}
	// On screen, in the same shape; a table has no shared mark.
	if out := call(t, cs, "m8_read", map[string]any{"what": "phrase", "number": "00", "refresh": true}); !strings.HasPrefix(out, "ok\n") ||
		!strings.Contains(out, `"source": "screen"`) || !strings.Contains(out, `"shared": false`) {
		t.Fatalf("read on screen: %s", out)
	}
	if out := call(t, cs, "m8_read", map[string]any{"what": "table", "number": "00"}); strings.Contains(out, "shared") ||
		!strings.Contains(out, `"source": "screen"`) {
		t.Fatalf("read a table: %s", out)
	}
	out = call(t, cs, "m8_read", map[string]any{"what": "song", "rows": 2})
	if !strings.Contains(out, `"00": {`) || !strings.Contains(out, `"1": "00"`) {
		t.Fatalf("song: %s", out)
	}
	// The user changes a cell on the M8: m8_state reports it, once.
	m8.Do(func(m *vm8.M8) { m.Song[1][0] = 0x0A })
	// The web UI's m8_state sees it too, and doesn't take it from the agent.
	eventually(t, "the UI's m8_state reports the change", func() bool {
		res, err := s.Call(context.Background(), "m8_state", nil)
		return err == nil && !res.Error && strings.Contains(res.Text, "song row 01 track 1")
	})
	out = call(t, cs, "m8_state", nil)
	var st struct {
		View    string
		Changes []map[string]any
		Known   map[string]string
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("state: %v\n%s", err, out)
	}
	if st.View != "song" || len(st.Changes) != 1 || st.Changes[0]["cell"] != "song row 01 track 1" ||
		st.Changes[0]["source"] != "user" || st.Known["phrase"] != "00" {
		t.Fatalf("state: %s", out)
	}
	if out := call(t, cs, "m8_write_phrase", map[string]any{
		"track": 1, "song_row": "00", "chain_row": "0", "steps": []map[string]any{{"row": "G"}},
	}); !strings.HasPrefix(out, "FAILED: row must be hex, got 'G'") {
		t.Fatalf("bad row: %s", out)
	}
}

func TestScreenAndDocs(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	if out := call(t, cs, "m8_screen", nil); !strings.HasPrefix(out, "[M8 Model:02 fw 6.6.5]\n") || !strings.Contains(out, " 3  SONG") {
		t.Fatalf("screen: %s", out)
	}
	if out := call(t, cs, "m8_press", map[string]any{"chords": "down*2"}); !strings.Contains(out, "cursor: row 8 col 4-5") {
		t.Fatalf("press: %s", out)
	}
	if out := call(t, cs, "m8_docs", nil); out != "Topics: effects, generative, instruments, live-performance, modulation, overview, shortcuts, tables" {
		t.Fatalf("docs: %s", out)
	}
	if out := call(t, cs, "m8_docs", map[string]any{"topic": "nope"}); !strings.HasPrefix(out, "FAILED: unknown topic 'nope'.") {
		t.Fatalf("docs: %s", out)
	}
}

func TestMIDIRanges(t *testing.T) {
	// Values out of range are refused before anything is sent (this test
	// has no MIDI port: a call that got that far would answer an error).
	t.Parallel()
	cs, _, _ := client(t)
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"m8_midi_note", map[string]any{"note": 200}, "note must be 0-127, got 200"},
		{"m8_midi_note", map[string]any{"note": 60, "velocity": -1}, "velocity must be 0-127"},
		{"m8_midi_note", map[string]any{"note": 60, "channel": 17}, "channel must be 1-16"},
		{"m8_midi_cc", map[string]any{"cc": 120, "value": 1}, "cc must be 0-119"},
		{"m8_midi_map", map[string]any{"cc": 123, "instrument": "00", "parameter": "CUTOFF"}, "cc must be 0-119"},
		{"m8_midi_map", map[string]any{"cc": 1, "instrument": "00", "parameter": "CUTOFF", "channel": 17}, "channel must be 1-16"},
		{"m8_midi_note", map[string]any{"note": 60, "duration_ms": 3600000}, "duration_ms must be 0-60000"},
		{"m8_keyjazz", map[string]any{"note": 60, "duration_ms": -5}, "duration_ms must be 0-5000"},
		{"m8_keyjazz", map[string]any{"note": 60, "duration_ms": 10000}, "duration_ms must be 0-5000"},
		{"m8_set_phrase", map[string]any{"phrase": "01", "exact": true, "steps": nil}, "exact=true without steps would empty phrase 01"},
		{"m8_set_chain", map[string]any{"chain": "01", "exact": true, "rows": nil}, "exact=true without rows would empty chain 01"},
		{"m8_set_table", map[string]any{"instrument": "01", "exact": true, "rows": nil}, "exact=true without rows"},
		{"m8_set_table", map[string]any{"rows": []any{}}, "give either instrument or table"},
		{"m8_set_table", map[string]any{"instrument": "01", "table": "81", "rows": []any{}}, "give either instrument or table"},
		{"m8_set_table", map[string]any{"table": "81", "tic": "06", "rows": []any{}}, "table 81 belongs to no instrument, so it has no TBL.TIC"},
		{"m8_set_table", map[string]any{"table": "100", "rows": []any{}}, "table must be 00-FF"},
		{"m8_set_table", map[string]any{"table": "auto", "rows": []any{}}, "table \"auto\" needs rows"},
		{"m8_set_table", map[string]any{"table": "auto", "tic": "06", "rows": []any{map[string]any{"row": "0", "fx1": "PVB44"}}}, "tables 80-FF have no TBL.TIC"},
		{"m8_read", map[string]any{"what": "song", "first_row": "100"}, "first_row must be 00-FF"},
		{"m8_read", map[string]any{"what": "song", "rows": 0}, "rows must be 1-256"},
		{"m8_read", map[string]any{"what": "instrument", "number": "FF"}, "number must be 00-7F"},
		{"m8_midi_cc", map[string]any{"cc": 1, "value": 1, "from_value": 300, "duration_ms": 100}, "from_value must be 0-127"},
		{"m8_midi_cue", map[string]any{"song_row": "01", "channel": 0}, "channel must be 1-16"},
		{"m8_keyjazz", map[string]any{"note": 128}, "note must be 0-127"},
	} {
		if got := call(t, cs, c.tool, c.args); !strings.Contains(got, "FAILED: "+c.want) {
			t.Errorf("%s %v: %s", c.tool, c.args, got)
		}
	}
}

// A prompt hides the track display: playback is unknown, not stopped.
func TestPlaybackUnderAPrompt(t *testing.T) {
	q := "LOSE CHANGES TO INSTRUMENT?"
	row := 3
	for _, c := range []struct {
		ui      model.UI
		playing any
	}{
		{model.UI{Playing: []int{1}}, true},
		{model.UI{PlayRow: &row}, true},
		{model.UI{}, false},
		{model.UI{Prompt: &q}, nil},
		{model.UI{Prompt: &q, Playing: []int{1}}, nil},
	} {
		if got, tracks := playback(c.ui, nil); got != c.playing || (c.playing == nil && tracks != nil) {
			t.Errorf("%+v: playing %v, tracks %v", c.ui, got, tracks)
		}
	}
}

// m8_goto only goes: an empty song cell is an error, not a new chain.
func TestGotoNeverCreates(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	got := call(t, cs, "m8_goto", map[string]any{"view": "chain", "song_row": "05", "track": 2, "force": true})
	if !strings.Contains(got, "FAILED: song row 05 track 2 is empty") {
		t.Fatalf("%s", got)
	}
	if m8.Song[5][1] != -1 {
		t.Fatalf("a chain was created: %02X", m8.Song[5][1])
	}
	if got := call(t, cs, "m8_write_phrase", map[string]any{"track": 9, "song_row": "00", "chain_row": "0",
		"steps": []any{}, "force": true}); !strings.Contains(got, "FAILED: track must be 1-8") {
		t.Fatalf("track 9: %s", got)
	}
}

// A UI address another program holds is tried again until it is free,
// and m8_state says why there is no UI meanwhile.
func TestUIRetriesItsAddress(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	if strings.Contains(call(t, cs, "m8_state", nil), `"ui"`) {
		t.Fatal("m8_state has a ui without --ui")
	}
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := taken.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	uiRetry = 50 * time.Millisecond // tests don't run in parallel with themselves
	var logged []string
	var mu sync.Mutex
	go s.serveUIRetrying(ctx, addr, func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, fmt.Sprintf(f, a...))
	})
	waitState := func(want string) {
		t.Helper()
		for range 100 {
			if strings.Contains(call(t, cs, "m8_state", nil), want) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("m8_state never said %s:\n%s", want, call(t, cs, "m8_state", nil))
	}
	waitState(`"ui": "not served: listen tcp ` + addr)
	time.Sleep(200 * time.Millisecond) // a few retries
	taken.Close()
	waitState(`"ui": "http://` + addr + `"`)
	mu.Lock()
	defer mu.Unlock()
	if len(logged) != 2 {
		t.Errorf("logged %q, want the failure once and the address", logged)
	}
}

// A UI address that can't be used is not tried again.
func TestUIBadAddressIsNotRetried(t *testing.T) {
	t.Parallel()
	cs, _, s := client(t)
	done := make(chan struct{})
	go func() {
		s.serveUIRetrying(context.Background(), "127.0.0.1:99999", func(string, ...any) {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("still trying a port that can't be")
	}
	if st := call(t, cs, "m8_state", nil); !strings.Contains(st, `"ui": "not served: listen tcp: address 99999: invalid port"`) {
		t.Fatalf("m8_state: %s", st)
	}
}

// A chain or phrase is read by its place in the song, without its number.
func TestReadBySongPosition(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[2][3] = 0x05
		m.Chains[5][1].Phrase = 0x07
		m.Phrases[7][2].Note = 50
	})
	out := call(t, cs, "m8_read", map[string]any{"what": "phrase", "song_row": "02", "track": 4, "chain_row": "1"})
	if !strings.Contains(out, `"number": "07"`) || !strings.Contains(out, `"note": "D-4"`) {
		t.Fatalf("phrase at 02/4/1: %s", out)
	}
	out = call(t, cs, "m8_read", map[string]any{"what": "chain", "song_row": "02", "track": 4})
	if !strings.Contains(out, `"number": "05"`) || !strings.Contains(out, `"phrase": "07"`) {
		t.Fatalf("chain at 02/4: %s", out)
	}
	for _, bad := range []map[string]any{
		{"what": "chain", "song_row": "02"},
		{"what": "chain", "song_row": "02", "track": 4, "number": "05"},
		{"what": "chain", "song_row": "02", "track": 4, "chain_row": "1"},
		{"what": "table", "song_row": "02", "track": 4},
		{"what": "phrase", "song_row": "03", "track": 4},
	} {
		if out := call(t, cs, "m8_read", bad); !strings.HasPrefix(out, "FAILED") {
			t.Errorf("%v: %s", bad, out)
		}
	}
}

// lengths=true says how long each chain is, and which song rows have
// chains of different lengths.
func TestSongLengths(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[0][1], m.Song[1][0], m.Song[1][2] = 1, 2, 1, 3
		for r := range 4 {
			m.Chains[1][r].Phrase = r
			m.Chains[3][r].Phrase = r
		}
		m.Chains[2][0].Phrase = 9
	})
	out := call(t, cs, "m8_read", map[string]any{"what": "song", "rows": 2, "lengths": true})
	var got struct {
		ChainRows  map[string]int            `json:"chain_rows"`
		UnevenRows map[string]map[string]int `json:"uneven_rows"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.ChainRows["01"] != 4 || got.ChainRows["02"] != 1 || got.ChainRows["03"] != 4 {
		t.Errorf("chain_rows: %s", out)
	}
	if len(got.UnevenRows) != 1 || got.UnevenRows["00"]["1"] != 4 || got.UnevenRows["00"]["2"] != 1 {
		t.Errorf("uneven_rows: %s", out)
	}
}

// A write that has to leave live mode to edit the song puts it back (bug
// 45), m8_state says so, and a chain put on a track that isn't playing
// says it stays silent until a restart or cue (bug 46).
func TestWriteKeepsLiveMode(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	s.turns.Recent = 0 // the player is away: the cursor is not put back
	m8.Do(func(m *vm8.M8) {
		m.Live = true
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
	})
	eventually(t, "m8_state says live", func() bool {
		return strings.Contains(call(t, cs, "m8_state", nil), `"live": true`)
	})
	out := call(t, cs, "m8_write_phrase", map[string]any{
		"track": 2, "song_row": "00", "chain_row": "0",
		"steps": []map[string]any{{"row": "0", "note": "E-4"}},
	})
	if !strings.Contains(out, "track 2 isn't playing") || strings.Count(out, "isn't playing") != 1 {
		t.Fatalf("write: %s", out)
	}
	live := false
	m8.Do(func(m *vm8.M8) { live = m.Live })
	if !live {
		t.Fatalf("live mode was left\n%s", m8.Text())
	}
	if out := call(t, cs, "m8_state", nil); !strings.Contains(out, `"live": true`) {
		t.Fatalf("state: %s", out)
	}
}

// m8_midi_cue puts the M8 in live mode before cueing: outside it a cue
// starts or stops playback (bug 45).
func TestCueEntersLiveMode(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	// The test has no MIDI port: the cue itself fails, after live mode.
	cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "m8_midi_cue", Arguments: map[string]any{"song_row": "00"}})
	live := false
	m8.Do(func(m *vm8.M8) { live = m.Live })
	if !live {
		t.Fatalf("not in live mode\n%s", m8.Text())
	}
}

// A chain row range gives every row of it the same phrase and transpose
// (bug 44: a 12-bar chain of one phrase was 12 rows typed by hand).
func TestChainRowRange(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.Song[0][0] = 5 })
	out := call(t, cs, "m8_set_chain", map[string]any{"chain": "05",
		"rows": []map[string]any{{"row": "0-3", "phrase": "22"}, {"row": "4", "phrase": "23", "transpose": "05"}}})
	if !strings.HasPrefix(out, "ok") {
		t.Fatalf("set chain: %s", out)
	}
	c := m8.Chains[5]
	for r := range 4 {
		if c[r].Phrase != 0x22 {
			t.Fatalf("row %d phrase %X", r, c[r].Phrase)
		}
	}
	if c[4].Phrase != 0x23 || c[4].Transpose != 5 || c[5].Phrase != -1 {
		t.Fatalf("rows 4-5: %+v %+v", c[4], c[5])
	}
	out = call(t, cs, "m8_set_chain", map[string]any{"chain": "05", "rows": []map[string]any{{"row": "3-1", "phrase": "22"}}})
	if !strings.Contains(out, "runs backwards") {
		t.Fatalf("backwards range: %s", out)
	}
}

// m8_clone copies a chain, deep with its phrases, or a phrase, into a new
// number in place (bug 44).
func TestClone(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Chains[0][1].Phrase, m.Phrases[0][0].Note = 0, 0, 0, 48
		m.Chains[0][1].Transpose = 5
	})
	out := call(t, cs, "m8_clone", map[string]any{"song_row": "00", "track": 1})
	if !strings.Contains(out, `"chain": "01"`) || m8.Song[0][0] != 1 || m8.Chains[1] != m8.Chains[0] {
		t.Fatalf("clone chain: %s\n%s", out, m8.Text())
	}
	out = call(t, cs, "m8_clone", map[string]any{"song_row": "00", "track": 1, "deep": true})
	c := m8.Song[0][0]
	if !strings.HasPrefix(out, "ok") || c != 2 || m8.Chains[2][0].Phrase != 1 || m8.Chains[2][1].Phrase != 1 ||
		m8.Chains[2][1].Transpose != 5 || m8.Phrases[1][0].Note != 48 {
		t.Fatalf("deep clone: %s\nchain %X %+v", out, c, m8.Chains[c][:2])
	}
	out = call(t, cs, "m8_clone", map[string]any{"song_row": "00", "track": 1, "chain_row": "1"})
	if !strings.Contains(out, `"phrase": "02"`) || m8.Chains[2][1].Phrase != 2 || m8.Chains[2][0].Phrase != 1 ||
		m8.Phrases[2][0].Note != 48 {
		t.Fatalf("clone phrase: %s\n%+v", out, m8.Chains[2][:2])
	}
	if !strings.Contains(out, `"cell":"chain 02 row 1 phrase","before":"01","after":"02"`) {
		t.Fatalf("receipt: %s", out)
	}
}

// m8_groove writes a groove exactly, and m8_read reads it (bug 49).
func TestGroove(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	out := call(t, cs, "m8_groove", map[string]any{"number": "03", "ticks": []string{"08", "04", "08", "04"}})
	if !strings.HasPrefix(out, "ok") {
		t.Fatalf("groove: %s", out)
	}
	if g := m8.Grooves[3]; g[0] != 8 || g[1] != 4 || g[2] != 8 || g[3] != 4 || g[4] != -1 {
		t.Fatalf("groove 03: %v", g[:5])
	}
	out = call(t, cs, "m8_groove", map[string]any{"number": "03", "ticks": []string{"06", "00"}})
	if g := m8.Grooves[3]; !strings.HasPrefix(out, "ok") || g[0] != 6 || g[1] != 0 || g[2] != -1 || g[3] != -1 {
		t.Fatalf("shorter groove: %s %v", out, g[:5])
	}
	out = call(t, cs, "m8_read", map[string]any{"what": "groove", "number": "03", "refresh": true})
	if !strings.Contains(out, `"ticks": "06"`) || !strings.Contains(out, `"1": {`) || strings.Contains(out, `"2": {`) {
		t.Fatalf("read groove: %s", out)
	}
}

// m8_claim claims the M8 and gives it back, and m8_state says which.
func TestClaimTool(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	if out := call(t, cs, "m8_claim", map[string]any{"claimed": true}); !strings.HasPrefix(out, "ok") {
		t.Fatalf("claim: %s", out)
	}
	if out := call(t, cs, "m8_state", map[string]any{}); !strings.Contains(out, `"claimed": true`) {
		t.Fatalf("state after the claim: %s", out)
	}
	call(t, cs, "m8_claim", map[string]any{"claimed": false})
	if out := call(t, cs, "m8_state", map[string]any{}); !strings.Contains(out, `"claimed": false`) {
		t.Fatalf("state after giving it back: %s", out)
	}
}

// A deep clone whose EDIT the M8 drops comes out shallow: m8_clone clones
// the phrases it shares with the original, so writing them leaves the
// original alone.
func TestShallowDeepClone(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Chains[0][1].Phrase, m.Phrases[0][0].Note = 0, 0, 0, 48
		m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Edit: 1}
	})
	out := call(t, cs, "m8_clone", map[string]any{"song_row": "00", "track": 1, "deep": true})
	c := m8.Song[0][0]
	p := m8.Chains[c][0].Phrase
	if !strings.HasPrefix(out, "ok") || c == 0 || p <= 0 || m8.Chains[c][1].Phrase != p || m8.Phrases[p][0].Note != 48 ||
		m8.Chains[0][0].Phrase != 0 || !strings.Contains(out, `"phrases_cloned_again"`) {
		t.Fatalf("deep clone: %s\nchain %X %+v", out, c, m8.Chains[c][:2])
	}
}

// m8_set_table answers what the table does, at the tempo omm8 last saw.
func TestSetTableExplains(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 50
	})
	call(t, cs, "m8_project", map[string]any{})
	out := call(t, cs, "m8_set_table", map[string]any{"table": "80", "rows": []any{
		map[string]any{"row": "0", "fx1": "PVB00", "fx2": "RNL25", "fx3": "CHA80"},
		map[string]any{"row": "1", "fx1": "HOP00", "fx2": "HOP00", "fx3": "HOP00"},
		map[string]any{"row": "F", "fx1": "TIC60", "fx2": "TIC60", "fx3": "TIC60"},
	}})
	for _, want := range []string{
		`"table": "80"`,
		"TIC60 on row F: a row every 96 ticks (4 beats, 2.00 s at 120 BPM)",
		"FX1, FX2, FX3 play row 0 again and again: 1 row",
		"row F is never played (a TIC there still sets the speed)",
		"row 0: PVB00 RNL25 plays CHA80 = about 50% of the time",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// table "auto" skips the tables a TBX omm8 has seen plays, and those
// that are not empty.
func TestSetTableAuto(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	fxIndex := func(name string) int {
		return slices.IndexFunc(profile.Fallback().Firmware.FX, func(c profile.FXCommand) bool { return c.Name == name })
	}
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0] = 0x00
		m.Chains[0][0].Phrase = 0x00
		m.Phrases[0][0].Note = 50
		m.Phrases[0][0].FX[0] = vm8.FX{Command: fxIndex("TBX"), Value: 0x80}
		m.Tables[0x81][3].Transpose = 0x0C
	})
	call(t, cs, "m8_read", map[string]any{"what": "phrase", "song_row": "00", "track": 1})
	vibrato := []any{map[string]any{"row": "0", "fx1": "PVB44"}}
	out := call(t, cs, "m8_set_table", map[string]any{"table": "auto", "rows": vibrato})
	for _, want := range []string{`"table": "82"`, `"picked": "table 82 is empty, and no TBX or TBL omm8 has seen plays it"`, `"does"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	out = call(t, cs, "m8_set_table", map[string]any{"table": "auto", "rows": vibrato})
	if !strings.Contains(out, `"table": "83"`) {
		t.Errorf("table 82 is no longer empty, so 83:\n%s", out)
	}
	var got int
	m8.Do(func(m *vm8.M8) { got = m.Tables[0x83][0].FX[0].Value })
	if got != 0x44 {
		t.Errorf("table 83 row 0: PVB%02X, want PVB44", got)
	}
}

// Arguments the reading tools, m8_goto, m8_scale and m8_groove can tell
// are wrong are refused before the turn: no press, no screen in the answer.
func TestArgumentsRefusedBeforeTheTurn(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"m8_read", map[string]any{"what": "groove", "number": "20"}, "number must be 00-1F"},
		{"m8_read", map[string]any{"what": "sing"}, "what must be song, chain, phrase, table, groove or instrument, got 'sing'"},
		{"m8_read", map[string]any{"what": "phrase", "song_row": "00", "track": 9}, "track must be 1-8"},
		{"m8_read", map[string]any{"what": "phrase", "song_row": "00", "track": 1, "chain_row": "G"}, "chain_row must be hex"},
		{"m8_scale", map[string]any{"number": "10"}, "number must be 00-0F"},
		{"m8_groove", map[string]any{"number": "20", "ticks": []any{"06"}}, "number must be 00-1F"},
		{"m8_goto", map[string]any{"view": "chain", "song_row": "00", "track": 0}, "track must be 1-8"},
		{"m8_docs", map[string]any{"topic": "nope"}, "unknown topic 'nope'"},
	} {
		presses := m8.Presses()
		if got := call(t, cs, c.tool, c.args); !strings.HasPrefix(got, "FAILED: "+c.want) || strings.Contains(got, "cursor:") {
			t.Errorf("%s %v: %s", c.tool, c.args, got)
		}
		if m8.Presses() != presses {
			t.Errorf("%s %v: pressed", c.tool, c.args)
		}
	}
}

// m8_goto view=song moves the song cursor, even to an empty cell: that
// creates nothing.
func TestGotoSongEmptyCell(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_goto", map[string]any{"view": "song", "song_row": "05", "track": 3, "force": true})
	if !strings.HasPrefix(out, "ok") || !strings.Contains(out, "cursor: row 11 col 10-11 '--'") {
		t.Fatalf("goto: %s", out)
	}
	if m8.Song[5][2] != -1 {
		t.Fatalf("a chain was created: %02X", m8.Song[5][2])
	}
}

// --tools names are comma-separated: a space says so.
func TestCheckToolsSpaces(t *testing.T) {
	if err := CheckTools([]string{"m8_screen m8_press"}); err == nil || !strings.Contains(err.Error(), "comma-separated") {
		t.Errorf("%v", err)
	}
}

// A phrase written below an empty chain row never plays: the M8 ends the
// chain there. The answer says so, and stops saying it once the rows are
// filled.
func TestChainGap(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_write_phrase", map[string]any{
		"track": 1, "song_row": "00", "chain_row": "2", "steps": []map[string]any{{"row": "0", "note": "C-4"}},
	})
	if !strings.HasPrefix(out, "ok\nwarning: chain 00 has nothing at row 00-01: ") || !strings.Contains(out, "plays 0 rows") ||
		!strings.Contains(out, "phrase at row 02 never plays") {
		t.Fatalf("gap: %s", out)
	}
	if m8.Chains[0][2].Phrase < 0 || m8.Chains[0][0].Phrase >= 0 {
		t.Fatalf("chain 00: %s", m8.Text())
	}
	for _, row := range []string{"0", "1"} {
		out = call(t, cs, "m8_write_phrase", map[string]any{
			"track": 1, "song_row": "00", "chain_row": row, "steps": []map[string]any{{"row": "0", "note": "OFF"}},
		})
	}
	if strings.Contains(out, "warning") || !strings.HasPrefix(out, "ok\nwritten: ") {
		t.Fatalf("filled: %s", out)
	}
}

// A song that stops during a write, not by m8_stop, is noted in the
// answer: a cue left waiting, the user's PLAY.
func TestStoppedDuringWrite(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48
		m.PlayRows = map[int]int{1: 0}
	})
	call(t, cs, "m8_screen", nil)
	eventually(t, "omm8 sees the song play", func() bool {
		plays, known := s.model.UI().Plays(nil)
		return plays && known
	})
	m8.Do(func(m *vm8.M8) {
		m.AfterPress = func(m *vm8.M8) { m.PlayRows, m.AfterPress = nil, nil }
	})
	out := call(t, cs, "m8_set_song", map[string]any{"cells": []map[string]any{{"row": "01", "track": 1, "chain": "00"}}})
	if !strings.HasPrefix(out, "ok\nnote: the song played when this began, and the song view shows it stopped now") {
		t.Fatalf("stopped: %s", out)
	}
	call(t, cs, "m8_play", map[string]any{"song_row": "00"})
	if out := call(t, cs, "m8_stop", nil); strings.Contains(out, "note:") {
		t.Fatalf("m8_stop: %s", out)
	}
}

// m8_write_chain writes a chain's phrases in one call, and warns as
// m8_write_phrase of an empty row above them.
func TestWriteChain(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	out := call(t, cs, "m8_write_chain", map[string]any{"track": 1, "song_row": "00", "phrases": []map[string]any{
		{"chain_row": "0", "steps": []map[string]any{{"row": "0", "note": "C-4"}}},
		{"chain_row": "1", "steps": []map[string]any{{"row": "0", "note": "E-4"}}},
	}})
	if !strings.HasPrefix(out, "ok\nwritten: ") || m8.Chains[0][1].Phrase < 0 || m8.Phrases[m8.Chains[0][1].Phrase][0].Note != 52 {
		t.Fatalf("write: %s\n%s", out, m8.Text())
	}
	out = call(t, cs, "m8_write_chain", map[string]any{"track": 2, "song_row": "00", "phrases": []map[string]any{
		{"chain_row": "1", "steps": []map[string]any{{"row": "0", "note": "C-4"}}},
		{"chain_row": "2", "steps": []map[string]any{{"row": "0", "note": "C-4"}}},
	}})
	if !strings.HasPrefix(out, "ok\nwarning: chain 01 has nothing at row 00: ") || !strings.Contains(out, "phrase at row 02 never plays") {
		t.Fatalf("gap: %s", out)
	}
	if out := call(t, cs, "m8_write_chain", map[string]any{"track": 3, "song_row": "00", "phrases": []map[string]any{
		{"chain_row": "0", "steps": []map[string]any{}}, {"chain_row": "0", "steps": []map[string]any{}},
	}}); !strings.HasPrefix(out, "FAILED: chain row 0 given twice") {
		t.Fatalf("twice: %s", out)
	}
}
