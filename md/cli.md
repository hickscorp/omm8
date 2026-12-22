# Command line

The command is `omm8` ([install it](../README.md#install)). It has `detect`, `screen`, `press`, `replay`, `serve`, `bridge`, `call`, `manual`, `skills`, `prompt`, `config` and `version`.

```sh
omm8 detect                        # find the M8
omm8 screen                        # print the screen as text
omm8 press --each "shift+right edit down*4"   # press chords, print the screen after each
omm8 replay [--steps] [-v] F       # rebuild screens from a recording, with statistics
omm8 serve [--ui ADDR] [--pty LINK] [--audio] [--clock] [--tools T] [--manual F] [--record F] [--unverified]   # MCP server on stdio; web UI; m8c's device; the M8's audio and clock; a role's tools
omm8 bridge [--listen ADDR] [--pty LINK] [--audio] [--clock] [--manual F]   # the same without an agent (UI on 127.0.0.1:8008)
omm8 call TOOL JSON [TOOL JSON]...  # MCP tool calls through a real client (also `-`, `--fifo F`)
omm8 manual [--manual F] [--page N] [WORDS...]  # look in the M8 manual, as m8_manual does (below)
omm8 skills [show NAME [FILE] | install DIR]   # the agent skills omm8 comes with (below)
omm8 prompt ROLE...                # a system prompt for roles, from the skills (below)
omm8 config                        # the settings files and what they set (below)
omm8 version                       # the version, such as "omm8 0.3.0"
```

omm8 was measured on one M8: a Model:02 with firmware 6.2 to 6.6.5 and the large font. On another model, firmware or font it reads the screen with guesses, which every screen it returns lists, and refuses EDIT, so that a misread layout can't write in the wrong place. `--unverified` (on `serve`, `bridge` and `press`) allows EDIT there anyway.

`serve` holds the M8 while its client runs, and no other omm8 can open it meanwhile. It ends with its client: when the client closes the session, when the program that started it ends, or on Ctrl+C. It waits at most 5 s for a tool call still running, and 5 s more to let go of the M8.

`serve --audio` records the M8's USB audio in the background, through PipeWire or PulseAudio, and keeps the last minute measured: `m8_state` then sums up the last 10 s under `audio` (levels, clipping, silences), and `m8_listen` with `recent` answers from it at once ([mcp-tools.md](mcp-tools.md)). Without it, `m8_listen` records only while it is called. The web UI's **Live** card then shows the levels, left and right, as they play.

`serve --clock` (and `bridge --clock`) reads the M8's MIDI out in the background: its clock, start, stop and song position. `m8_state` then has `clock` (the tempo in BPM, `beat_ms`, `bar_ms`, whether the song plays and where, as bar.beat.step from where playback started), and the web UI's **Live** card shows them with a light on each beat. The M8 sends them only with PROJECT > MIDI SETTINGS > SYNC OUT on `CLOCK` or more (`CLK+TRANSP+SPP` gives the position too): a setting saved in the song, which you turn on; until then `clock` says how. While omm8 reads it, no other program can read the M8's MIDI: leave `--clock` off when a DAW syncs to the M8. `bridge` takes `--audio` too.

`manual` looks something up in Dirtywave's M8 manual, as the `m8_manual` tool does: `omm8 manual live quantize` prints the sections with those words, `--page 22` a page whole, and no words the contents. The first use downloads the edition omm8 pins (about 4 MB) and keeps its text in your cache directory (`~/.cache/omm8` on Linux); later uses read that. Without internet, download the manual from dirtywave.com and give its path with `--manual F` (on `manual`, `serve` and `bridge`, or `"manual"` in your settings file): a PDF, or its text with a form feed between pages.

Options shared by the commands that open the M8 (`screen`, `press`, `serve`, `bridge`):

- `--port /dev/ttyACM0` picks the serial port; it is found by USB ID otherwise.
- `--record F` records the session (not on `screen`), for bug reports.

`press` also takes `--each` (the screen after every chord) and `--force` (EDIT on dangerous items and prompts, as `allow_dangerous` does for agents). Options go before the chords or the file: `omm8 replay --steps F`. One that is true or false takes its value after `=` (`--audio=false`): `--audio false` would turn it on, so the commands that take no arguments (`screen`, `serve`, `bridge`, `detect`, `config`) refuse what is left after their options. `omm8 COMMAND -h` lists a command's options. `bridge --listen ''` serves no web UI, only `--pty`.

## Settings file

A settings file gives the options of `screen`, `press`, `serve`, `bridge` and `manual` their defaults, so the same ones needn't be typed, or given to every agent, each time. omm8 reads two, and a later one wins:

1. Yours: `~/.config/omm8/config.json` (on macOS `~/Library/Application Support/omm8/config.json`).
2. The project's: `.omm8/config.json` in the directory omm8 runs in. For `serve` that is the folder the agent was started in.

An option given on the command line wins over both. A key at the top sets an option for every command that has it; a command's name holds options for that command only, and wins over the top:

```json
{
  "port": "/dev/ttyACM0",
  "serve": { "ui": "127.0.0.1:8008", "audio": true },
  "bridge": { "listen": "127.0.0.1:8008" }
}
```

| Key      | Option     | Commands                              |
| -------- | ---------- | ------------------------------------- |
| `port`   | `--port`   | `screen`, `press`, `serve`, `bridge`  |
| `pty`    | `--pty`    | `serve`, `bridge`                     |
| `ui`     | `--ui`     | `serve`                               |
| `audio`  | `--audio`  | `serve`, `bridge` (`true` or `false`) |
| `clock`  | `--clock`  | `serve`, `bridge` (`true` or `false`) |
| `listen` | `--listen` | `bridge`                              |
| `manual` | `--manual` | `serve`, `bridge`, `manual`           |
| `tools`  | `--tools`  | `serve`                               |

The options that lift the safety guard (`--force`, `--unverified`) and those of one run (`--record`, `--each`) can't be set there: give them on the command line. A key omm8 doesn't know, or a value of the wrong type, stops the command with the file's name, rather than being ignored. `omm8 config` prints both files and the options they set, command by command, with where each comes from.

A project's file belongs to whatever folder the agent starts in, so it may not choose the manual (`manual`, given to the agent as the M8's own), nor open the web UI beyond this machine (`ui` or `listen` on an address other than `127.0.0.1`, `[::1]` or `localhost`): those stop the command, and go in your file or on the command line. omm8 says on stderr each option a project's file sets.

### Table recipes

`m8_table_recipe` writes named table patterns. omm8 has `vibrato`, `transpose`, `drift`, `gate` and `octave`; a settings file adds more under `recipes`, or replaces one of omm8's by its name (the project's file wins over yours). A recipe has a description, settings with a type and a default (none makes it required), and rows whose cells name settings in braces:

```json
{
  "recipes": {
    "shimmer": {
      "description": "A fast, shallow vibrato, new half the time",
      "settings": {
        "depth": {
          "type": "digit",
          "default": "3",
          "help": "how far the depth may go, 0-F"
        },
        "chance": { "type": "percent", "default": "50" }
      },
      "rows": [
        {
          "row": "0",
          "fx1": "PVB80",
          "fx2": "RNL0{depth}",
          "fx3": "CHA{chance}"
        },
        { "row": "1", "fx1": "HOP00", "fx2": "HOP00", "fx3": "HOP00" },
        { "row": "F", "fx1": "TIC18", "fx2": "TIC18", "fx3": "TIC18" }
      ]
    }
  }
}
```

| Type        | Takes                        | Writes                    |
| ----------- | ---------------------------- | ------------------------- |
| `digit`     | one hex digit, `0`-`F`       | itself                    |
| `hex`       | two hex digits, `00`-`FF`    | itself                    |
| `volume`    | a hex volume, `00`-`7F`      | itself                    |
| `percent`   | a chance, `0`-`100`          | a `CHA` value (`100`: FF) |
| `semitones` | `-128` to `127`              | a transpose (`-12`: F4)   |
| `ticks`     | `0`-`255`, in decimal        | a `TIC` value (`96`: 60)  |
| `fx`        | a command and value, `LF302` | itself                    |

A recipe is checked when the file is read: a setting that isn't one, a default of the wrong type, or a row that doesn't come out as a table row stops the command with the file's name. `omm8 config` lists the recipes and where each comes from, and `m8_table_recipe` without a recipe lists them with their settings.

## Skills

`skills` gives the agent skills omm8 carries, so that a release binary is enough to install them ([clients.md](clients.md#skills)):

```sh
omm8 skills                                  # list them: name, when an agent uses it, files
omm8 skills show m8-compose                  # print its SKILL.md
omm8 skills show m8-autopilot references/producer.md   # print another of its files
omm8 skills install ~/.claude/skills         # write them all, one folder each
omm8 skills install .agents/skills m8-compose          # only some (and those they refer to)
omm8 skills install --force ~/.claude/skills # also replace the files you edited
```

`install` prints what it did with each file: `written` (it wasn't there), `unchanged`, `updated` (as an earlier omm8 installed it, now this one's), `kept` (edited since omm8 wrote it, or there before: it stays) or `replaced` (edited, with `--force`). Each skill's folder gets a `.omm8-skill` file, the checksums of what omm8 wrote, so that it tells an older version from your edit. It never deletes a file.

## Roles: lean prompts and tool sets

Each skill plays a role: `compose` (m8-compose), `autopilot` (m8-autopilot), `perform` (m8-perform) and `conduct` (m8-conductor). Two commands serve agents that need a lean session, such as local models ([models.md](models.md#open-weight-for-goose-or-omp-with-a-local-or-self-hosted-model)):

```sh
omm8 prompt perform conduct        # a system prompt for these roles
omm8 serve --tools perform,conduct # the MCP server, with only the tools of these roles
OMM8_TOOLS=perform,conduct omp ... # the same, for a server the agent starts from its own config
```

`prompt` prints a short preamble (act rather than deliberate; while the song plays, queue the next bars of moves ahead), then each role's skill, then the files they read, inlined once. For an agent that takes a system prompt at startup (`omp --system-prompt "$(omm8 prompt perform conduct)"`), it replaces the skills; it is made from the same text, so it follows each omm8 release.

`--tools` gives the agent only the tools its roles use: those their skills name, and `m8_state`, `m8_read`, `m8_play`, `m8_stop`, `m8_batch`, `m8_docs` and `m8_claim`. Fewer tools are fewer tokens on every turn a model doesn't cache: `perform` is about a third of every tool's description, `perform,conduct` about half. `compose` and `autopilot` write the song and keep every tool. Tool names work too (`--tools perform,m8_listen`). Without `--tools`, `serve` reads `OMM8_TOOLS`, and without either, a settings file's `tools`: the command line wins, then the environment, then the files. `--tools=` (empty) gives every tool whatever the environment says: a client that starts its servers from a long-lived process (omp's daemon) can pass a lean session's `OMM8_TOOLS` on to a later one, so give the lean and the full server their tools in their arguments. `m8_batch` runs only the tools the agent has, and the web UI keeps all of them. A lean server tells its agent that it offers only some tools: its instructions say so, and an answer naming a tool it lacks (`write a phrase first (m8_write_phrase ...)`, or a batch step) says that tool isn't in this session, so the agent tells the user rather than looking for it. `prompt` drops the rows of its tool table that name a tool a lean server doesn't have.

## The web UI

`omm8 bridge` (or `omm8 serve --ui 127.0.0.1:8008` next to an agent) shows the M8's screen in the browser, takes the player's buttons, and shows omm8's side: whose turn it is, the last action with its receipts, and the changes seen, with who made them.

| M8 button | Keyboard   | Gamepad (standard mapping) |
| --------- | ---------- | -------------------------- |
| Arrows    | arrow keys | d-pad                      |
| SHIFT     | Shift      | Select                     |
| PLAY      | Space      | Start                      |
| OPTION    | Z          | B                          |
| EDIT      | X          | A                          |

The conductor card shows the last timeline `m8_conductor` wrote: a strip of its bars, then its events bar by bar with their times, and whether its track plays. Its editor writes one by hand, with `m8_conductor`, as an agent would: events at a bar or a time (m:ss), a track, a song row and an unused groove. Writing at the song row and track of the conductor omm8 last wrote rewrites it.

The buttons under the screen work with a mouse or a touch screen. Presses made in the UI are the player's: omm8 sees them as they happen, rather than guessing from the screen, and takes turns with them like presses on the device. They skip the safety guard, as the device's own buttons do.

The **Tools** card under the screen runs omm8's MCP tools ([mcp-tools.md](mcp-tools.md)) the way an agent calls them: through an MCP client connected to the same server, so a call takes turns with the player, returns receipts and meets the safety guard like an agent's. Pick a tool, fill in the form built from its input schema (arrays such as a phrase's `steps` are JSON), and Run, or Ctrl+Enter. "Arguments as JSON" shows and edits the whole call. Each tool's last arguments are kept in the browser, but for `allow_dangerous` and `force`, which hold for one run, and `#tool=m8_read` in the address opens a tool. Keys typed in the form stay in it: they don't press the M8's buttons.

On a loopback address (the default), the UI answers only requests that name a loopback host, and button presses need the UI's own header, so other web pages can't press buttons. Listening on another address (`--listen 0.0.0.0:8008`, to play from a phone) lets anyone on that network press the M8's buttons. `/#shot` loads the screen and the tools before the page finishes loading, for headless screenshots (`firefox --headless --screenshot`).

## m8c

Only one program can hold the M8's serial port. With `--pty LINK` (for example `--pty ~/m8c-tty`), omm8 keeps the port and creates a pseudo-terminal that behaves like the M8, linked from `LINK` once it has the M8, so a second omm8 leaves the first's link alone. m8c opened on that device gets the M8's display stream, and its buttons and keyjazz reach the M8 through omm8, as the player's presses. omm8 answers m8c's handshake itself, so m8c quitting doesn't end omm8's session.

m8c has to be told to open that device rather than search for the M8 by its USB ID. This was checked with a stand-in for m8c on the Model:02, not yet with m8c itself.

## Chords

A chord is one button or several joined with `+` (`shift`, `edit`, `option`, `play`, `up`, `down`, `left`, `right`), optionally followed by `*N` to repeat it (modifiers stay down in between, so `edit*2` is a double tap). A chord ending in `~` keeps its modifiers down for the chords after it, until one without `~`: `edit+down~ right` opens a picker that exists only while EDIT is held, moves right in it with EDIT still down, then lets go of everything.

Example output:

```
   0         1         2         3
   0123456789012345678901234567890123456789
 3  PHRASE 00
 5    N   V  I  FX1   FX2   FX3      T>120
 6 <0 C-4 64 00 ---00 ---00 ---00
 7  1 --- -- -- ---00 ---00 ---00    1 ---
...
20  E --- -- -- ---00 ---00 ---00    SCPIT
cursor: row 6 col 3-5 'C-4'
accent: r3c1 'PHRASE', r3c8 '00', r5c3 'N', r6c1 '0', r7c34 '1', r20c36 'P'
```

To report a bug, `omm8 press --each --record F` presses chords, prints the screen after each and records the session, and `omm8 call` calls the MCP tools through a real MCP client, as an agent does ([MCP calls](#mcp-calls)).

## MCP calls

`omm8 call` starts `omm8 serve` (or the command in `OMM8_SERVER`) and calls its tools through a real MCP client, in one session: one connection to the M8, and omm8's model of the song kept between calls. Each result is printed between `=== TOOL JSON (seconds)` and `=== end`.

```sh
omm8 call m8_state '{}' m8_read '{"what": "song"}'   # the calls given
omm8 call - < calls.txt                               # one "TOOL JSON" line at a time from stdin
mkfifo mcp.fifo                                       # the FIFO first: a redirect to a missing path makes a file
omm8 call --fifo mcp.fifo > out.txt &                 # from the FIFO, until a "quit" line
echo 'm8_screen {}' > mcp.fifo                        # one call through it; the answer goes to out.txt
```

The FIFO form keeps the session open between calls from other shells, so a prompt the M8 shows stays answerable. omm8 makes the FIFO when it is missing, but a writer that comes first makes a regular file there, which `--fifo` refuses.
