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

## The compose skill

The [README](../README.md#compose-with-the-agent) has a skill that composes a song with you one change at a time, to save in your own folders.

## Server options

Options go after `serve` ([cli.md](cli.md)):

- `--port /dev/ttyACM0` picks the serial port; it is found by USB ID otherwise.
- `--ui 127.0.0.1:8008` also serves the web UI, to watch the agent work.
- `--pty LINK` gives m8c a pseudo-terminal that behaves like the M8.
- `--record F` records the session, for bug reports and tests.
- `--unverified` lets omm8 write on an M8 it has not been measured on (another model, a firmware past 6.6.5, another font): watch its first writes ([README](../README.md#firmware)).

The character grid comes from the M8 itself: it reports its model and font when omm8 connects.

The server's instructions tell the agent how to work. A good first prompt is: _"Call m8_state, then read the song and tell me what is in it."_
