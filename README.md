# Oh My M8 (omm8)

Lets an AI agent program and play a Dirtywave M8 tracker while a person plays the same M8 by hand.

omm8 connects to the M8 over USB. It reads the remote display stream (the protocol [m8c](https://github.com/laamaa/m8c) uses) as text, presses the M8's buttons, and sends USB MIDI. An MCP server gives an agent tools to read and write the song, and to perform with it.

```mermaid
flowchart LR
  agent[AI agent] <-->|MCP| omm8[omm8 serve]
  omm8 <-->|"USB: screen, buttons, MIDI"| m8[M8]
  player[The person playing it] <-->|buttons, headphones| m8
```

[![omm8 composing on its own: Claude Code with the m8-autopilot skill on the left, omm8's web UI on the right](md/images/demo.gif)](https://github.com/hickscorp/omm8/releases/download/v0.4.0/omm8-demo.mp4)

An agent composing a song on the M8 on its own, sped up. The [full video](https://github.com/hickscorp/omm8/releases/download/v0.4.0/omm8-demo.mp4) has the M8's sound.

Tested on an M8 Model:02 with the large font, firmware 6.6.5.

This page is for using omm8. To work on omm8 itself, see [DEVELOPMENT.md](DEVELOPMENT.md).

## What it does

- **Reads the song.** Song rows, chains, phrases, tables and instruments, as JSON. It watches the screen continuously, so it also knows what the player changes on the device.
- **Writes by stating the result.** For example "phrase 03 is these steps": only the cells that differ change, and each one reports its value before and after.
- **Shares the M8.** It waits while the player is pressing buttons, stops if they start during a write, and puts their cursor back afterwards when they used the M8 in the last two minutes.
- **Performs over MIDI.** It maps CCs to parameters, sweeps them, cues song rows and plays notes. CC moves, notes and cues in live mode never touch the cursor; mapping, and entering live mode for a first cue, take a turn like a write.
- **Shows its side.** A small web UI shows the M8's screen, whose turn it is, what the agent wrote and what the player changed, and takes the player's buttons. m8c can share the M8 with omm8 through a pseudo-terminal (so far checked with a stand-in for m8c, not m8c itself).

## Install

omm8 is a single binary for Linux, with no dependencies. From the [latest release](https://github.com/hickscorp/omm8/releases/latest), download `SHA256SUMS` and the binary for your machine: `omm8-linux-amd64` (most PCs) or `omm8-linux-arm64` (such as a Raspberry Pi). Then:

```sh
sha256sum --check --ignore-missing SHA256SUMS
install -m 0755 omm8-linux-amd64 ~/.local/bin/omm8   # or anywhere on your PATH
omm8 version
```

### Let your user open the M8

The M8's serial port (`/dev/ttyACM*`) belongs to the `dialout` group. Either install a udev rule, which gives the logged-in user access and keeps ModemManager away from the M8:

```sh
sudo tee /etc/udev/rules.d/70-dirtywave-m8.rules > /dev/null << 'EOF'
SUBSYSTEMS=="usb", ATTRS{idVendor}=="16c0", ATTRS{idProduct}=="048a", ENV{ID_MM_DEVICE_IGNORE}="1"
SUBSYSTEM=="tty", ATTRS{idVendor}=="16c0", ATTRS{idProduct}=="048a", TAG+="uaccess"
EOF
sudo udevadm control --reload && sudo udevadm trigger
```

Or join the group, then log out and back in: `sudo usermod -aG dialout $USER`.

### Check that omm8 sees the M8

Plug the M8 in over USB, then:

```sh
omm8 detect   # lists USB serial devices, marking the M8
omm8 screen   # prints the M8's screen as text
```

Only one program can hold the M8's port at a time: quit m8c first, or share the M8 with it through omm8 ([md/cli.md](md/cli.md#m8c)).

## The web UI

```sh
omm8 bridge
```

Then open http://127.0.0.1:8008. It shows the M8's screen and takes its buttons from the keyboard, the on-screen buttons or a gamepad ([md/cli.md](md/cli.md#the-web-ui)). Its **Tools** card runs omm8's tools by hand, the way an agent calls them. With `--audio` and `--clock`, its **Live** card shows the M8's levels, and its tempo and position from its MIDI clock (SYNC OUT on, [md/cli.md](md/cli.md)).

With an agent, the agent's own omm8 holds the M8, so don't run `omm8 bridge` next to it: add `--ui 127.0.0.1:8008` to the server's arguments instead (below), and the same page shows what the agent does.

![The web UI: the M8's phrase view and its buttons, the Tools card, and beside them the Live levels, whose turn it is, the last action and the changes seen](md/images/web-ui.png)

## Connect an agent

omm8 is a standard MCP server on stdio: `omm8 serve`. It connects to the M8 on the first tool call. With Claude Code:

```sh
claude mcp add m8 --scope user -- "$(command -v omm8)" serve --ui 127.0.0.1:8008
```

Then `/mcp` in a session shows it connected. For Goose, Oh My Pi and the server's options, see [md/clients.md](md/clients.md), and for which models do well, [md/models.md](md/models.md).

Options you always use, such as `--ui` or `--port`, can go in a settings file instead (`~/.config/omm8/config.json`, or `.omm8/config.json` in a project): see [md/cli.md](md/cli.md#settings-file).

A good first prompt: _"Call m8_state, then read the song and tell me what is in it."_ The server tells the agent how to work, and its `m8_docs` tool holds an M8 reference (effects, instruments, modulation, tables, generative songs, shortcuts). The agent can't load or delete songs, start a new project or change system settings unless you ask for it: omm8's safety guard refuses those presses otherwise.

## Compose with the agent

omm8 comes with skills, instructions an agent follows for a whole session, one for each way of working with it ([skills/](skills/)):

| Skill          | The agent...                                                                                                                                        |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `m8-compose`   | composes a song with you one change at a time: theme, key and mood first, then one small thing at a time, and "keep, mutate or revert?"             |
| `m8-autopilot` | composes a whole song on its own while you play along on another instrument; a second agent, the "producer", answers its questions for you          |
| `m8-perform`   | performs over a playing song through MIDI (filter rides, delay throws, cues to other sections), its CC moves never moving the cursor while you edit |
| `m8-conductor` | makes a song direct itself as it plays: a conductor track that fades it in and out and transposes it on a timeline, and tables that vary by chance  |

![Claude Code with the m8-autopilot skill, mid-song: it tells each change as it makes it, while the M8 plays the song in live mode](md/images/agent-composing.png)

Install them into the folder your agent reads skills from, then ask for what you want ("let's compose something in A minor", "make a song on your own while I play guitar"):

```sh
omm8 skills install ~/.claude/skills     # Claude Code, every project
omm8 skills install .claude/skills       # Claude Code, this project only
omm8 skills install .agents/skills       # Oh My Pi or Goose, in your music folder
```

`omm8 skills` lists them, and `omm8 skills show m8-compose` prints one, to give an agent without skills as instructions. For a local model, `omm8 prompt perform conduct` makes a system prompt of the roles you want, and `omm8 serve --tools perform,conduct` gives the agent only their tools ([md/models.md](md/models.md)). Change them to suit the way you work: a new omm8 brings new versions, and `omm8 skills install` keeps the files you edited (`--force` replaces them). See [md/clients.md](md/clients.md#skills).

## Firmware

Since 6.6, the M8 updates itself from its SD card: copy the Model02 `.bin` from Dirtywave's firmware release to the card, then go to PROJECT > SYSTEM SETTINGS > FIRMWARE UPDATE. omm8 was measured on a Model:02 with firmware 6.2 to 6.6.5 and the large font. It checks the M8's model, firmware and font when it connects. On anything else it still reads, from guesses (screen positions, timings, the names of dangerous items), and every screen it returns starts with them. It writes nothing there (it refuses EDIT) unless started with `--unverified` (`omm8 serve --unverified`): then watch its first writes.

## Documentation

| Page                                         | Contents                                                                        |
| -------------------------------------------- | ------------------------------------------------------------------------------- |
| [md/clients.md](md/clients.md)               | Connecting Claude Code, Goose and Oh My Pi, and the server's options.           |
| [md/mcp-tools.md](md/mcp-tools.md)           | Every MCP tool.                                                                 |
| [md/sharing-the-m8.md](md/sharing-the-m8.md) | How the agent and the player share one M8: model, receipts, taking turns, MIDI. |
| [md/models.md](md/models.md)                 | Which models to try.                                                            |
| [md/cli.md](md/cli.md)                       | The `omm8` command, the web UI and m8c.                                         |
| [CHANGELOG.md](CHANGELOG.md)                 | What each release changed.                                                      |
| [DEVELOPMENT.md](DEVELOPMENT.md)             | Working on omm8.                                                                |

## License

omm8 is free for any noncommercial use (personal, hobby, research, teaching, a charity) under the [PolyForm Noncommercial License 1.0.0](LICENSE): use it, change it and share it, with the license. Commercial use needs the author's permission. The libraries built into omm8 keep their own licenses, which come with each release in `THIRD_PARTY_LICENSES`.
