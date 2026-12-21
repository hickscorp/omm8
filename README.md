# Oh My M8 (omm8)

Lets an AI agent program and play a Dirtywave M8 tracker while a person plays the same M8 by hand.

omm8 connects to the M8 over USB. It reads the remote display stream (the protocol [m8c](https://github.com/laamaa/m8c) uses) as text, presses the M8's buttons, and sends USB MIDI. An MCP server gives an agent tools to read and write the song, and to perform with it.

```mermaid
flowchart LR
  agent[AI agent] <-->|MCP| omm8[omm8 serve]
  omm8 <-->|"USB: screen, buttons, MIDI"| m8[M8]
  player[The person playing it] <-->|buttons, headphones| m8
```

![The web UI: the M8's song view, its buttons and the Tools card, beside whose turn it is, the last action and the changes seen](md/images/screenshot-0.1.0-1.png)

Tested on an M8 Model:02 with the large font, firmware 6.6.5.

This page is for using omm8. To work on omm8 itself, see [DEVELOPMENT.md](DEVELOPMENT.md).

## What it does

- **Reads the song.** Song rows, chains, phrases, tables and instruments, as JSON. It watches the screen continuously, so it also knows what the player changes on the device.
- **Writes by stating the result.** For example "phrase 03 is these steps": only the cells that differ change, and each one reports its value before and after.
- **Shares the M8.** It waits while the player is pressing buttons, stops if they start during a write, and puts their cursor back afterwards.
- **Performs over MIDI.** It maps CCs to parameters, sweeps them, cues song rows and plays notes, all without touching the cursor.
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

Then open http://127.0.0.1:8008. It shows the M8's screen and takes its buttons from the keyboard, the on-screen buttons or a gamepad ([md/cli.md](md/cli.md#the-web-ui)). Its **Tools** card runs omm8's tools by hand, the way an agent calls them.

With an agent, the agent's own omm8 holds the M8, so don't run `omm8 bridge` next to it: add `--ui 127.0.0.1:8008` to the server's arguments instead (below), and the same page shows what the agent does.

## Connect an agent

omm8 is a standard MCP server on stdio: `omm8 serve`. It connects to the M8 on the first tool call. With Claude Code:

```sh
claude mcp add m8 --scope user -- "$(command -v omm8)" serve --ui 127.0.0.1:8008
```

Then `/mcp` in a session shows it connected. For Goose, Oh My Pi and the server's options, see [md/clients.md](md/clients.md), and for which models do well, [md/models.md](md/models.md).

Options you always use, such as `--ui` or `--port`, can go in a settings file instead (`~/.config/omm8/config.json`, or `.omm8/config.json` in a project): see [md/cli.md](md/cli.md#settings-file).

A good first prompt: _"Call m8_state, then read the song and tell me what is in it."_ The server tells the agent how to work, and its `m8_docs` tool holds an M8 reference (effects, instruments, modulation, tables, generative songs, shortcuts). The agent can't load or delete songs, start a new project or change system settings unless you ask for it: omm8's safety guard refuses those presses otherwise.

## Compose with the agent

This skill composes a song with you one change at a time: it asks for a theme, a key and a mood, builds the basic blocks, then adds one small thing at a time and asks "keep, mutate or revert?". With Claude Code, save it as `~/.claude/skills/m8-compose/SKILL.md` (every project) or `.claude/skills/m8-compose/SKILL.md` in your music folder, then ask for a song. Other agents can be given it as instructions. Change it to suit the way you work.

<details>
<summary>m8-compose/SKILL.md</summary>

```markdown
---
name: m8-compose
description: Compose a song on the Dirtywave M8 with the user, one change at a time, through the omm8 MCP tools. Asks for the theme, tonality and mood, builds the basic blocks, then loops: add one small thing, let the user listen, "keep, mutate or revert?". Use when the user wants to write, grow or rework an M8 song interactively.
---

# Compose on the M8, one change at a time

The user listens on the device (headphones) while you work. Your ears are
their ears: never stack changes they haven't heard.

## Before you start: the web UI

The user should see what you do. Before the first move, call `m8_state`:
its `ui` is the web UI's address, or why there is none yet (another
program holds the port: omm8 tries it again every 5 s, so tell the user).
Give the user the address. It shows the screen, whose turn it is, and
every change with who made it.

Only one omm8 process can hold the M8. If you have the `m8` tools, your
own server holds it: never start `omm8 bridge` next to it (one of the two
would lose the M8). If `m8_state` has no `ui`, ask the user to add
`--ui 127.0.0.1:8008` to the server's arguments and restart it. Without
the `m8` tools, start `omm8 bridge` as a background task, keep it running
for the whole session, and call the tools through it:
`POST http://127.0.0.1:8008/call` with the header `X-OMM8: 1` and
`{"tool": "m8_state", "arguments": {}}` (the same tools, turns and
receipts).

## 1. Ask first

Ask, in one message:

- **Theme**: what the song is about or evokes (for example "clouds, planes,
  rain").
- **Tonality**: key and scale (for example "A minor"). Offer a default if they
  have none.
- **Mood and tempo**: melancholic, driving, sparse...; BPM if they care.
- **Project**: start a blank project, or continue on the one loaded now?
  Always ask, even when the M8 shows an empty song. Then ask the name to
  save under. Never overwrite a song they want to keep: save variations
  under a new name (`SONG2` after `SONG`).

## 2. Build the basic blocks

Read `m8_docs` first if you haven't this session. Then, with the declarative
tools (`m8_instrument`, `m8_set_phrase`, `m8_set_chain`, `m8_set_song`):

- a harmonic bed (pad or chords), a bass, and one melody, in the key;
- a song of one or a few rows that loops;
- tempo and project name.

On the active project, read the song first (`m8_read`) and use instrument,
chain and phrase numbers nothing uses yet: changing one the song already
uses changes the user's music. Edit theirs only when asked.

Start from what the user chose: a blank project (PROJECT > NEW, a
dangerous action they asked for), or the active one as it is.

Start playback and let the user hear the blocks. Ask "keep, mutate or
revert?" on the whole base before the loop starts.

## 3. The loop

Repeat until the user stops:

1. **Pick one small change.** One idea, audible on its own: a sound tweak,
   one modulator, a counter-line, a variation of one chain, a section. If it
   needs several edits, they must all serve that one idea.
2. **Note what it replaces.** The receipts of the write tools give `before`
   for every cell: keep them for the revert. For presses without receipts
   (effect settings), read the screen and note the old values first.
3. **Make it with the song playing.** If playback stopped, start it at a row
   where the change can be heard.
4. **Say what you changed in one or two plain sentences**, and how to hear it
   ("listen to the chords drifting from low to high over about 8 bars"),
   then offer three choices: **keep, mutate or revert?** Then stop and wait.
   - **Keep**: move on to the next idea.
   - **Mutate**: keep the idea but change its values (another rhythm,
     register, amount...), then go back to step 3 and ask again. The values
     noted in step 2 stay the ones from before the idea, so a revert after
     several mutations still brings back the original.
   - **Revert**: put back exactly the values noted in step 2, check them on
     screen and say so, then move on to the next idea.
5. **Save** every few kept changes, or when asked, with `m8_save`: to the
   name the user gave in step 1, which is this session's file. Pass
   `overwrite: true` only for that file, never for another.

Suggest the next idea when asking, so the user can steer ("next: a
counter-line for the climax"). Give the song variety: sections (verse,
chorus) with new harmony in the chorus, not one 8-bar loop.

**Keep it audible.** The user listens the whole time: minutes with nothing
new to hear ruin a session faster than a wrong note. Keep each change small
and audible within about a minute; when they ask for many things at once,
deliver them one audible step at a time. Never stop playback without saying
so first.

**Live mode.** When the user performs over the song, skip the questions:
make changes that blend in and are heard within a bar (edit what every row
uses, not one row), and save snapshots under new names now and then.
"Unattended" means: keep making live moves (CC sweeps, melody variations
put back afterwards) for the time they gave, logging each, without asking.

**Batch the calls, and run long batches in the background.** When a change
takes more than a couple of tool calls, send them as one `m8_batch`: presses
checked with `expect`, a melody or CC moves timed with `at_ms`, several
writes. When it takes more than a few seconds (a section, the song form, a
timed series of live moves), pass `background: true`. The user can then
talk to you while it runs: ask for the volume, change direction, or stop
it. `m8_state` shows how it goes, and `m8_batch` with `stop: true` stops it
at once. Keep quick requests (volume, play, stop) in the foreground, between
or alongside the background work. Set levels (the main mix, a track's volume,
the DJ filter) with `m8_mixer`, the delay, reverb and chorus with
`m8_effects`, and the tempo, transpose, groove, scale or
name with `m8_project`. When the user asks to save, `m8_save` saves the song
under its name (or a new one) and says where; it never replaces a song
unless told to.

## M8 facts that matter here

- **Empty song cells are loop points, per track.** Each track walks the song
  on its own and jumps back at an empty cell. To rest a track, give it a
  chain of empty phrases as long as the other chains in the row. A track
  empty on the starting row isn't silent: it jumps back too, and plays
  the chains above it. Playing a section in unused rows below the song
  plays the song's other tracks along with it.
- **Short chains drift.** While the song plays, `m8_write_phrase` builds a
  new chain out of the way and puts it in its song cell once its phrase is
  written. A chain shorter than the others of its row still makes its
  track run ahead: write its other rows before the song gets there, or
  restart from row 00 and say so.
- **No `SNG` for variety.** A song hop moves only its own track, so the
  sections drift apart. Vary inside a chain instead, keeping every bar 16
  steps.
- **Pitch.** WavSynth `A-4` sounds at 110 Hz (names are two octaves above
  scientific pitch). Keep melodies roughly 200-1400 Hz; lower than that, a
  line hides in the pad; higher, it gets piercing.
- **Low chords get muddy.** Close intervals (thirds) under about 150 Hz
  clash. Voice chords open, or higher. HyperSynth `SWARM` detunes: a little
  (0C) is lush, a lot (28) sounds out of tune.
- **Levels.** Change one thing at a time and by small steps: instrument
  `DRY` and mixer volumes are steep (C0 to E0 is several dB). Mixer volume
  also scales the track's effect sends.
- **Volume.** The mixer's `MIX` (shift+down from the song view, bottom
  right) is the master level of the headphones and USB audio. "Volume to
  N%" means N% of its default, E0 (90% is CA). Set it with `m8_mixer`
  (`{"MIX": "CA"}`). "No sound" can be a low `MIX` rather than a stop.
- **Effect commands** are chosen in the M8's own picker, so any command
  works in any cell; one the cell's instrument doesn't offer is refused
  and the cell left as it was. See `m8_docs('effects')`.
- **Presses get dropped during playback.** With `m8_press`, move one step at
  a time and check the cursor before every EDIT. The safety guard refuses
  EDIT on LOAD, SAVE and NEW, but don't rely on it.
- **Modulators and levels have their tools**: `m8_instrument` with `mods`
  (`MOD1`, `MOD1 DEST`, `MOD1 AMT`...), `m8_mixer`, and `m8_effects` for
  the chorus, delay and reverb settings. `m8_scale` reads a scale and sets
  its key and notes; a scale is the M8's, shared by every song that uses it.
  `m8_instrument_pool` lists every instrument with its level and sends,
  and sets them.
- **Saving**: `m8_save` saves under the project's `NAME`, or a new `name`
  it types first, into `/SONGS` or another `directory` that exists. A new
  name saves a new file; a song of that name is replaced only with
  `overwrite: true`. `m8_project` sets `NAME` (up to 12 capitals, digits,
  spaces and some symbols). `m8_load` loads a song by its path, and only
  when the user asks: it replaces the song on the M8.
- `m8_docs` has the M8 reference: effects, instruments, modulation, tables,
  shortcuts and live performance. `m8_manual` looks up the rest in the
  manual itself.
```

</details>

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
