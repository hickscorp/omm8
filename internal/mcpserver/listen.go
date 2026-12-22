package mcpserver

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/audio"
	"omm8/internal/editor"
	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/turns"
)

// Listening: the M8's audio, recorded and measured into a summary
// (md/listening.md). It presses nothing, unless asked to start playback.

// audioIn is a running recording (audio.Capture).
type audioIn interface {
	Name() string
	Started() time.Time
	Close() error
}

// hostInput is a recording that knows the input's volume and mute on the
// host (audio.Capture).
type hostInput interface {
	HostInput() (volume float64, muted, ok bool)
}

// hostInputNote says when the host's volume or mute of the M8's input
// skews what rec measures, or is "": the recording gets the samples after
// them, so levels read low and clipping goes unseen.
func hostInputNote(rec audioIn) string {
	h, ok := rec.(hostInput)
	if !ok {
		return ""
	}
	volume, muted, ok := h.HostInput()
	switch {
	case !ok || !muted && math.Abs(volume-1) < 0.005:
		return ""
	case muted || volume == 0:
		return "the M8's input is muted on this computer (PipeWire or PulseAudio): it reads as silence. Unmute it (pavucontrol, or pactl set-source-mute)"
	}
	// PipeWire and PulseAudio scale by the cube of the volume.
	return fmt.Sprintf("the M8's input is at %.0f%% on this computer (PipeWire or PulseAudio), not 100%%: every level reads %.1f dB off "+
		"and clipping can go unseen. Set it to 100%% (pavucontrol, or pactl set-source-volume)", volume*100, 60*math.Log10(volume))
}

// openAudioDevice records the M8's audio input.
func openAudioDevice(dev profile.Audio, write func([]float32)) (audioIn, error) {
	return audio.Open(dev, write)
}

const (
	listenWindow  = 100 * time.Millisecond // what a window measures
	listenMax     = 60                     // seconds a call can listen
	listenSpans   = 20                     // clipping or silent spans listed
	firstAudioDue = 3 * time.Second        // for the first samples to arrive
)

type listenIn struct {
	Seconds       *float64 `json:"seconds,omitempty" jsonschema:"How long to listen, 1-60 s, default 10"`
	StartPlayback bool     `json:"start_playback,omitempty" jsonschema:"Start the song if it isn't playing, and stop it afterwards"`
	SongRow       *string  `json:"song_row,omitempty" jsonschema:"With start_playback: the song row (hex) to start on, default 00"`
	Recent        bool     `json:"recent,omitempty" jsonschema:"Answer at once from the last seconds omm8 recorded in the background (serve --audio)"`
	SilenceDB     *float64 `json:"silence_db,omitempty" jsonschema:"Level below which a channel is silent, default -60 dBFS"`
	SilenceMinS   *float64 `json:"silence_min_s,omitempty" jsonschema:"How long a silence lasts at least, default 1 s"`
	Force         bool     `json:"force,omitempty" jsonschema:"With start_playback: don't wait for the user, only when they asked for this now"`
}

// addListenTools adds m8_listen.
func (s *Server) addListenTools(ts toolset) {
	tool(ts, "m8_listen", `Listen to what the M8 plays: record its USB audio for seconds (default
10, up to 60) and answer with a summary, never the samples. Presses
nothing, so it can run while the user plays.
- start_playback=true starts the song at song_row (default 00) if it
  isn't playing (a press, taking turns with the user), and stops it
  after listening (after the last m8_listen recording it). A song already
  playing is never restarted, and the view is left as it was. Otherwise
  it listens to whatever plays.
- peak_dbfs and rms_dbfs: [left, right]. mix: the mixer's MIX volume as
  last seen; the USB level follows it, so judge levels against it. A
  full mix peaks around -6 dBFS; under -18 the user barely hears it, and
  notes says "quiet".
- clipping: runs of samples at full scale (the mix distorts), with when
  and where in the song. silences: stretches below silence_db (default
  -60) for silence_min_s (default 1) at least, per channel: "R" alone is
  a dead right channel.
- stereo: balance_db (right over left) and correlation (1 the same on
  both sides, near 0 wide, negative cancels in mono).
- bands_dbfs: levels in named bands (sub < 60 Hz, bass, low_mid, mid,
  high_mid, presence, brilliance, air > 12 kHz); centroid_hz: brightness.
- timeline: one entry a second: at (the song position: "song row 04",
  "phrase 1A step 8", "stopped"; "playing, position not on screen (song
  row 04 seen 2.1 s before)" when the M8 played but the screen showed no
  position, as the track display, the clock (serve --clock) or
  start_playback told; "song row 04 (seen 2.1 s before)" when the view
  couldn't tell (the EQs), up to a minute before the call; notes say why
  none showed), rms, peak, bands (in the bands order),
  centroid_hz, loudest_hz. Positions come from the screen, a tenth of a
  second or so behind the audio.
- recent=true answers at once from the last seconds omm8 recorded in
  the background (only with omm8 serve --audio): what just happened.
- Needs PipeWire or PulseAudio on the computer omm8 runs on.`,
		func(ctx context.Context, in listenIn) (*mcp.CallToolResult, error) {
			return text(s.listen(ctx, in)), nil
		})
}

// position is the song position the screen showed at a time.
type position struct {
	at   time.Time
	text string // "" when the screen showed none
	why  string // why none: the view, a prompt
	// playing is, with no text, that the M8 played all the same: its track
	// display or its clock said so, or the m8_listen started it.
	playing bool
}

// listen records and measures the M8's audio, and answers.
func (s *Server) listen(ctx context.Context, in listenIn) string {
	secs := 10.0
	if in.Seconds != nil {
		secs = *in.Seconds
	}
	if secs < 1 || secs > listenMax || math.IsNaN(secs) {
		return fmt.Sprintf("FAILED: seconds must be 1-%d", listenMax)
	}
	opts := audio.Options{}
	if in.SilenceDB != nil {
		if *in.SilenceDB >= 0 || *in.SilenceDB < audio.Floor {
			return fmt.Sprintf("FAILED: silence_db must be below 0 and at least %g (dBFS)", audio.Floor)
		}
		opts.SilenceDB = *in.SilenceDB
	}
	if in.SilenceMinS != nil {
		if *in.SilenceMinS < 0.1 || *in.SilenceMinS > listenMax {
			return "FAILED: silence_min_s must be 0.1-60"
		}
		opts.SilenceMin = time.Duration(*in.SilenceMinS * float64(time.Second))
	}
	row := 0
	if in.StartPlayback {
		r, err := hexArg(or(in.SongRow, "00"), "song_row")
		if err != nil {
			return "FAILED: " + err.Error()
		}
		row = r
	} else if in.SongRow != nil {
		return "FAILED: song_row goes with start_playback"
	}
	if in.Recent {
		if in.StartPlayback {
			return "FAILED: recent answers from what was recorded: no start_playback"
		}
		ws, where, rate, err := s.hear.recent(time.Duration(secs * float64(time.Second)))
		if err != nil {
			return "FAILED: " + err.Error()
		}
		s.hear.mu.Lock()
		source, host := s.hear.source, s.hear.host
		s.hear.mu.Unlock()
		var notes []string
		if host != "" {
			notes = append(notes, host)
		}
		sum := audio.Summarize(ws, rate, opts)
		return "ok\n" + compactJSON(listenReport(sum, where, s.mix(), source, "recorded in the background: the last seconds", notes))
	}

	var notes []string
	// The positions come from the screen: connect, so the observer runs.
	if c := s.Current(); c == nil || c.Err() != nil {
		if _, err := s.Connect(ctx); err != nil {
			notes = append(notes, "no song positions: omm8 can't read the M8's screen ("+err.Error()+")")
		}
	}
	dev := s.profile().Hardware.Audio
	limit := int(secs * float64(dev.Rate))
	an := audio.NewAnalyzer(dev.Rate, dev.Channels, listenWindow)
	// Frames count once armed: at once, or just before PLAY.
	var armed atomic.Bool
	got, skipped := 0, 0
	full := make(chan struct{})
	rec, err := s.openAudio(dev, func(p []float32) {
		frames := len(p) / max(dev.Channels, 1)
		if !armed.Load() {
			skipped += frames
			return
		}
		if got >= limit {
			return
		}
		n := min(frames, limit-got)
		an.Write(p[:n*dev.Channels])
		if got += n; got >= limit {
			close(full)
		}
	})
	if err != nil {
		return "FAILED: " + err.Error()
	}
	defer rec.Close()
	if n := hostInputNote(rec); n != "" {
		notes = append(notes, n)
	}

	// Watch the screen's positions while listening.
	// The last position seen before stands, with its age, until the screen
	// shows one.
	var mu sync.Mutex
	var seen []position
	if p, ok := s.lastPosition(time.Now()); ok {
		seen = append(seen, p)
	}
	watch, stopWatch := context.WithCancel(ctx)
	var watched sync.WaitGroup
	watched.Go(func() {
		s.watchPositions(watch, func(p position) {
			s.listening.saw(p)
			mu.Lock()
			seen = append(seen, p)
			mu.Unlock()
		})
	})
	defer func() { stopWatch(); watched.Wait() }()

	playback := "not started: listened to what played"
	started := false
	var pressed, plays time.Time // PLAY pressed, and seen playing
	s.listening.join()
	if in.StartPlayback {
		// Decided in the turn, from the screen: a song the user started
		// meanwhile is never restarted.
		res := s.turns.Do(ctx, force(in.Force), func(ed *editor.Editor) (any, error) {
			var err error
			started, _, err = ed.Start(row, func() { pressed = time.Now(); armed.Store(true) })
			plays = time.Now()
			return nil, err
		})
		switch {
		case res.Status != turns.OK:
			if s.listening.leave(started) {
				s.stopPlayback(ctx, in.Force)
			}
			return res.Text() // BUSY, STOPPED or FAILED: nothing recorded
		case started:
			playback = fmt.Sprintf("started at song row %02X", row)
		default:
			playback = "already playing: not started again"
		}
	}
	armed.Store(true)

	due := time.NewTimer(time.Duration(secs*float64(time.Second)) + firstAudioDue)
	defer due.Stop()
	select {
	case <-full:
	case <-due.C:
	case <-ctx.Done():
	}
	closeErr := rec.Close()
	stopWatch()
	watched.Wait()
	// The playback an m8_listen started stops when the last listening call
	// ends, so that none stops what another is recording.
	if s.listening.leave(started) {
		if res := s.stopPlayback(ctx, in.Force); res.Status != turns.OK {
			playback += ", but stopping it failed: " + res.Text()
		} else if started {
			playback += ", then stopped"
		} else {
			playback += "; stopped the playback another m8_listen started"
		}
	} else if started {
		playback = fmt.Sprintf("started at song row %02X, left playing for another m8_listen, which stops it", row)
	}
	if err := ctx.Err(); err != nil {
		return "FAILED: " + err.Error()
	}
	if got == 0 {
		if closeErr != nil {
			return "FAILED: no audio arrived from " + rec.Name() + ": " + closeErr.Error()
		}
		return "FAILED: no audio arrived from " + rec.Name()
	}
	if got < limit {
		notes = append(notes, fmt.Sprintf("the audio stopped after %.1f s", float64(got)/float64(dev.Rate)))
	}
	if closeErr != nil {
		notes = append(notes, "recording: "+closeErr.Error())
	}

	sum := audio.Summarize(an.Windows(true), dev.Rate, opts)
	mu.Lock()
	seen = slices.Clone(seen)
	mu.Unlock()
	// The model's screens and the clock's changes come by separate ways.
	byTime := func(a, b position) int { return a.at.Compare(b.at) }
	slices.SortStableFunc(seen, byTime)
	start := rec.Started().Add(time.Duration(float64(skipped) / float64(dev.Rate) * float64(time.Second)))
	if started {
		seen = startedAt(seen, row, start, pressed, plays)
	}
	where := positions{seen: seen, start: start}
	return "ok\n" + compactJSON(listenReport(sum, where, s.mix(), rec.Name(), playback, notes))
}

// startedAt are the positions seen during a recording, from start, whose
// m8_listen started the song at song row row: it pressed PLAY at pressed
// (the recording counts from then, start is the audio's guess of it), and
// saw the song play by plays. Song row row stands from the recording's
// start; a "stopped" seen until plays is a screen from before PLAY; and
// where the screen shows no position, the song plays until a stop is seen.
func startedAt(seen []position, row int, start, pressed, plays time.Time) []position {
	out := []position{{at: start, text: fmt.Sprintf("song row %02X", row)}}
	if pressed.Before(start) {
		out[0].at = pressed
	}
	stopped := false
	for _, p := range seen {
		switch {
		case p.at.Before(pressed):
			continue
		case p.text == "stopped" && !p.at.After(plays):
			continue
		case p.text == "stopped":
			stopped = true
		case p.text == "" && !stopped:
			p.playing = true
		}
		out = append(out, p)
	}
	return out
}

// mix is the mixer's MIX volume as last seen, or nil.
func (s *Server) mix() any {
	if e, ok := s.model.Get(model.MixerKey("MIX")); ok {
		return e.Value
	}
	return nil
}

// clockSays is whether the M8's MIDI clock says the song plays, when it
// can tell (known).
type clockSays struct{ known, plays bool }

// clockPlays is what the M8's MIDI clock says of playback at now: known
// only with serve --clock, the clock ticking and a start or stop seen
// (SYNC OUT on CLK+TRANSP+SPP).
func (s *Server) clockPlays(now time.Time) clockSays {
	c, _ := s.liveClock(now)
	if c == nil || !c.Ticking || !s.clk.clock.State(now).Transport {
		return clockSays{}
	}
	return clockSays{known: true, plays: c.Running}
}

// songPosition is where the screen shows playback: "song row 04", "song
// rows 1:04 2:05", "phrase 1A step 8", "stopped"; or "" and why not, and
// playing when the M8 plays all the same, as its track display or its
// clock says. blind are the views that leave the track display blank:
// there, and under a prompt, only the clock tells whether the song plays,
// never the screen.
func songPosition(ui model.UI, blind []string, clock clockSays) (text, why string, playing bool) {
	shows := ui.Prompt == nil && !slices.Contains(blind, ui.Kind) // the track display
	playing = shows && (len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0)
	if clock.known {
		playing = clock.plays
	}
	switch {
	case ui.Prompt != nil && clock.known && !playing:
		return "stopped", "", false
	case ui.Prompt != nil:
		return "", "a prompt covered the screen", playing
	case (ui.Kind == "song" || ui.Kind == "live") && len(ui.SongPlayRows) > 0:
		// One row for all only when every playing track shows it: a track
		// playing off the screen's rows shows no marker, only its note in
		// the track display.
		rows := map[int]bool{}
		for _, r := range ui.SongPlayRows {
			rows[r] = true
		}
		var off []string
		for _, t := range slices.Sorted(maps.Keys(ui.Sounding())) {
			if _, ok := ui.SongPlayRows[t]; !ok {
				off = append(off, fmt.Sprint(t))
			}
		}
		if len(rows) == 1 && len(off) == 0 {
			for r := range rows {
				return fmt.Sprintf("song row %02X", r), "", true
			}
		}
		var parts []string
		for _, t := range slices.Sorted(maps.Keys(ui.SongPlayRows)) {
			parts = append(parts, fmt.Sprintf("%d:%02X", t, ui.SongPlayRows[t]))
		}
		text := "song rows " + strings.Join(parts, " ")
		if len(off) > 0 {
			text += ", track " + strings.Join(off, " ") + " off screen"
		}
		return text, "", true
	case ui.PlayRow != nil && ui.Number != nil && map[string]bool{"phrase": true, "chain": true, "table": true}[ui.Kind]:
		unit := map[string]string{"phrase": "step", "chain": "row", "table": "row"}[ui.Kind]
		return fmt.Sprintf("%s %02X %s %X", ui.Kind, *ui.Number, unit, *ui.PlayRow), "", true
	case !playing && (shows || clock.known):
		return "stopped", "", false
	case (ui.Kind == "song" || ui.Kind == "live") && ui.CursorRow != nil && playing:
		// Notes play, but no marker shows: the rows playing are scrolled off.
		return "", fmt.Sprintf("the rows playing were off the %s view's screen (its cursor on row %02X)", ui.Kind, *ui.CursorRow), true
	case ui.Kind == "":
		return "", "the screen wasn't read", playing
	case !shows:
		return "", "the " + ui.Kind + " view shows neither the song position nor the track display", playing
	}
	return "", "the " + ui.Kind + " view shows no song position", playing
}

// positions are the screen's positions during a recording.
type positions struct {
	seen  []position
	start time.Time // the recording's first frame
}

// at is the position at offset into the recording: what the screen showed
// then, else the last position it showed with how long before, else nil.
func (p positions) at(offset time.Duration) any {
	t := p.start.Add(offset)
	cur := -1
	for i, ps := range p.seen {
		if ps.at.After(t) {
			break
		}
		cur = i
	}
	if cur < 0 {
		return nil
	}
	if p.seen[cur].text != "" {
		return p.seen[cur].text
	}
	for i := cur; i >= 0; i-- {
		ps := p.seen[i]
		switch {
		case ps.text == "":
			continue
		case p.seen[cur].playing && ps.text == "stopped": // playback started since
			return playingUnseen
		case p.seen[cur].playing:
			return fmt.Sprintf("%s (%s seen %.1f s before)", playingUnseen, ps.text, t.Sub(ps.at).Seconds())
		}
		return fmt.Sprintf("%s (seen %.1f s before)", ps.text, t.Sub(ps.at).Seconds())
	}
	if p.seen[cur].playing {
		return playingUnseen
	}
	return nil
}

// playingUnseen is a position when the M8 plays but the screen doesn't
// show where.
const playingUnseen = "playing, position not on screen"

// blind is why the screen showed no position, at some point.
func (p positions) blind() []string {
	var out []string
	for _, ps := range p.seen {
		if ps.text == "" && !slices.Contains(out, ps.why) {
			out = append(out, ps.why)
		}
	}
	return out
}

// quietPeak is the peak, in dBFS, under which m8_listen says the mix is
// quiet: a pad alone that peaked at -23 dBFS was taken for healthy by a
// model, and the user heard nothing.
const quietPeak = -18.0

// listenReport is m8_listen's answer.
func listenReport(s audio.Summary, where positions, mix any, source, playback string, notes []string) map[string]any {
	db := func(v float64) float64 { return math.Round(v*10) / 10 }
	secs := func(d time.Duration) float64 { return math.Round(d.Seconds()*10) / 10 }
	hz := func(v float64) float64 { return math.Round(v) }
	var clips []map[string]any
	for _, sp := range s.Clips {
		clips = append(clips, map[string]any{"from_s": secs(sp.Start), "to_s": secs(sp.End), "channels": sp.Channels,
			"runs": sp.Runs, "samples": sp.Samples, "at": where.at(sp.Start)})
	}
	var silences []map[string]any
	for _, sp := range s.Silences {
		silences = append(silences, map[string]any{"from_s": secs(sp.Start), "to_s": secs(sp.End), "channels": sp.Channels,
			"from": where.at(sp.Start), "to": where.at(sp.End)})
	}
	if len(clips) > listenSpans {
		notes = append(notes, fmt.Sprintf("%d clipping spans: the first %d listed", len(clips), listenSpans))
		clips = clips[:listenSpans]
	}
	if len(silences) > listenSpans {
		notes = append(notes, fmt.Sprintf("%d silences: the first %d listed", len(silences), listenSpans))
		silences = silences[:listenSpans]
	}
	bands := map[string]float64{}
	var order []string
	for i, b := range audio.Bands {
		bands[b.Name] = db(s.Bands[i])
		order = append(order, b.Name)
	}
	var timeline []map[string]any
	for _, sg := range s.Segments {
		levels := make([]float64, len(sg.Bands))
		for i, v := range sg.Bands {
			levels[i] = db(v)
		}
		timeline = append(timeline, map[string]any{"s": secs(sg.Start), "at": where.at(sg.Start), "rms": db(sg.RMS),
			"peak": db(sg.Peak), "bands": levels, "centroid_hz": hz(sg.Centroid), "loudest_hz": hz(sg.Loudest)})
	}
	var corr any
	if !math.IsNaN(s.Correlation) {
		corr = math.Round(s.Correlation*100) / 100
	}
	for _, why := range where.blind() {
		notes = append(notes, "no song position while "+why)
	}
	switch peak := max(s.Peak[0], s.Peak[1]); {
	case peak <= audio.Floor:
		notes = append(notes, "digital silence throughout: is the song playing, and the mixer's MIX up?")
	case peak < quietPeak:
		notes = append(notes, fmt.Sprintf("quiet: it peaks at %.1f dBFS, which the user barely hears; a full mix peaks around -6 dBFS. "+
			"Raise what plays: the phrases' volume column, the instruments' DRY, an envelope on VOLUME that doesn't open (its AMT, a long ATK), "+
			"the mixer's track levels and MIX", peak))
	}
	if mix == nil {
		notes = append(notes, "the mixer's MIX not seen yet: m8_mixer reads it")
	}
	report := map[string]any{
		"source":      source,
		"seconds":     secs(s.Duration),
		"playback":    playback,
		"mix":         mix,
		"peak_dbfs":   []float64{db(s.Peak[0]), db(s.Peak[1])},
		"rms_dbfs":    []float64{db(s.RMS[0]), db(s.RMS[1])},
		"clipping":    clips,
		"silences":    silences,
		"stereo":      map[string]any{"balance_db": db(s.Balance), "correlation": corr},
		"bands":       order,
		"bands_dbfs":  bands,
		"centroid_hz": hz(s.Centroid),
		"timeline":    timeline,
	}
	if len(notes) > 0 {
		report["notes"] = notes
	}
	return report
}

// watchPositions gives add each screen the model records, and each change
// of what the MIDI clock says of playback, with its song position, until
// ctx ends.
func (s *Server) watchPositions(ctx context.Context, add func(position)) {
	var last time.Time
	var lastClock clockSays
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		now := time.Now()
		ui, clock := s.model.UI(), s.clockPlays(now)
		if !ui.Seen.Equal(last) || clock != lastClock {
			at := ui.Seen
			if ui.Seen.Equal(last) || at.IsZero() { // the clock changed
				at = now
			}
			last, lastClock = ui.Seen, clock
			text, why, playing := songPosition(ui, s.profile().Firmware.Layout.NoTrackDisplay, clock)
			add(position{at: at, text: text, why: why, playing: playing})
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// listeners count the m8_listen calls recording, and whether one of them
// started the playback, which the last to end then stops.
type listeners struct {
	mu   sync.Mutex
	n    int
	stop bool
	last position // the last song position a call saw
}

// saw records a position a call saw, when it is one.
func (l *listeners) saw(p position) {
	if p.text == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if p.at.After(l.last.at) {
		l.last = p
	}
}

// lastPositionAge bounds how old a position seen before a recording may
// be to stand for its first seconds.
const lastPositionAge = time.Minute

// lastPosition is the last song position seen before now, by an m8_listen
// or the background recording, within lastPositionAge; ok is false when
// there is none.
func (s *Server) lastPosition(now time.Time) (p position, ok bool) {
	s.listening.mu.Lock()
	p = s.listening.last
	s.listening.mu.Unlock()
	s.hear.mu.Lock()
	for i := len(s.hear.seen) - 1; i >= 0; i-- {
		if h := s.hear.seen[i]; h.text != "" {
			if h.at.After(p.at) {
				p = h
			}
			break
		}
	}
	s.hear.mu.Unlock()
	return p, p.text != "" && now.Sub(p.at) < lastPositionAge
}

func (l *listeners) join() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
}

// leave ends a call, which started playback or not, and answers whether it
// must stop the playback now: it is the last, and a call started it.
func (l *listeners) leave(started bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n--
	l.stop = l.stop || started
	if l.n > 0 || !l.stop {
		return false
	}
	l.stop = false
	return true
}

// stopPlayback stops the song, even when the request was cancelled.
func (s *Server) stopPlayback(ctx context.Context, force bool) turns.Result {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	return s.turns.Do(ctx, turns.Options{Force: force}, func(ed *editor.Editor) (any, error) {
		_, err := ed.Stop()
		return nil, err
	})
}
