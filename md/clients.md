# Connecting an agent

omm8 is a standard MCP server on stdio: `omm8 serve` ([install it](../README.md#install) first). The examples below use the absolute path of the binary, such as `/home/you/.local/bin/omm8`: `command -v omm8` prints yours. Agents don't always start servers with your shell's PATH, so the absolute path is the safe choice.

Only one program can hold the M8's serial port. Run one agent at a time, and no `omm8 bridge` next to it; quit m8c first, or give it omm8's pseudo-terminal (`--pty LINK`, see [cli.md](cli.md#m8c)). Add `--ui 127.0.0.1:8008` to the server's arguments to watch the agent in the web UI.

## Claude Code

```sh
claude mcp add m8 --scope user -- /home/you/.local/bin/omm8 serve --ui 127.0.0.1:8008
```

Then `/mcp` in a session shows it connected.

## Goose

Add an extension to `~/.config/goose/config.yaml`:

```yaml
extensions:
  m8:
    type: stdio
    name: m8
    enabled: true
    cmd: /home/you/.local/bin/omm8
    args: [serve, --ui, 127.0.0.1:8008]
    envs: {}
    timeout: 300
```

Or for one session only:

```sh
goose session --with-extension "/home/you/.local/bin/omm8 serve"
```

([Goose configuration files](https://goose-docs.ai/docs/guides/config-files/))

## Oh My Pi (omp)

Add the server to `~/.omp/agent/mcp.json` (all projects) or `.omp/mcp.json` (one project), then `/mcp reload`:

```json
{
  "mcpServers": {
    "m8": {
      "command": "/home/you/.local/bin/omm8",
      "args": ["serve", "--ui", "127.0.0.1:8008"]
    }
  }
}
```

([OMP MCP docs](https://omp.sh/docs/mcp))

## Skills

omm8 comes with four skills ([README](../README.md#compose-with-the-agent)): `m8-compose` (a song with you, one change at a time), `m8-autopilot` (a whole song on its own while you play along), `m8-perform` (live MIDI moves over a playing song) and `m8-conductor` (a song that directs itself as it plays). The binary carries them: `omm8 skills install DIR` writes one folder per skill into `DIR`, where your agent finds them.

| Agent       | Where it reads skills                                                                         |
| ----------- | --------------------------------------------------------------------------------------------- |
| Claude Code | `~/.claude/skills` (every project) or `.claude/skills` in your music folder                   |
| Oh My Pi    | `.agents/skills` in your music folder (it reads `.claude/skills` too: install one of the two) |
| Goose       | `.agents/skills` in your music folder, through its Summon extension                           |

Then ask for a song ("let's compose something in A minor", or "make a song on your own while I play guitar"). An agent that reads no skills can be given one as instructions: `omm8 skills show m8-compose` prints it, and `omm8 skills show m8-compose references/m8.md` the tools and facts every skill reads. The others read files of `m8-compose`, so installing one of them installs `m8-compose` too.

For a lean session on a local model, `omm8 prompt` turns the skills into a system prompt and `serve --tools` keeps only the tools of a role ([cli.md](cli.md#roles-lean-prompts-and-tool-sets)).

The skills are yours to change. A new omm8 brings new versions: `omm8 skills install` writes the files that changed, leaves alone those you edited (it says `kept`), and `--force` replaces them. Files you add to a skill's folder are never touched.

## Server options

Options go after `serve`; one that is true or false takes its value after `=`, as `--audio=false`. A settings file can set most of them ([cli.md](cli.md#settings-file)):

- `--port /dev/ttyACM0` picks the serial port; it is found by USB ID otherwise.
- `--ui 127.0.0.1:8008` also serves the web UI, to watch the agent work.
- `--pty LINK` gives m8c a pseudo-terminal that behaves like the M8.
- `--audio` records the M8's audio in the background: `m8_state` sums up the last seconds, and `m8_listen` with `recent` answers at once.
- `--clock` reads the M8's MIDI clock in the background (SYNC OUT on): the tempo and the song position in `m8_state`. No other program can read the M8's MIDI meanwhile.
- `--tools perform,conduct` gives the agent only the tools of these roles, or the tools named; `OMM8_TOOLS` in the agent's server config does the same ([cli.md](cli.md#roles-lean-prompts-and-tool-sets)).
- `--manual F` reads a copy of the M8 manual for `m8_manual`, when omm8 can't download it.
- `--record F` records the session, for bug reports and tests.
- `--unverified` lets omm8 write on an M8 it has not been measured on (another model, a firmware past 6.6.5, another font): watch its first writes ([README](../README.md#firmware)).

The character grid comes from the M8 itself: it reports its model and font when omm8 connects.

The server's instructions tell the agent how to work. A good first prompt is: _"Call m8_state, then read the song and tell me what is in it."_
