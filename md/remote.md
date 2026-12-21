# Remote omm8

A design for reaching omm8 over the network, so the M8 can live on a small
always-on computer (a Raspberry Pi) and any agent in the house can play it.
Nothing here is built yet.

## Why

Today `omm8 serve` speaks MCP on stdin and stdout: the agent starts it, on
the computer the M8 is plugged into, and it ends when the agent leaves. The
M8 is a USB dongle of one laptop.

With a network transport, the M8 becomes an appliance: plugged into a Pi
that powers it, on the shelf, and any computer's agent (Claude Code, OMP,
Goose) connects to it by URL. Several agents and the player share it, which
is what [sharing-the-m8.md](sharing-the-m8.md) already assumes.

## Why a Pi, not a microcontroller

The M8 is a USB device with serial, MIDI and audio in one. A microcontroller
would have to be a USB host for all three, couldn't record the audio
`m8_listen` needs, and would mean rewriting omm8. omm8 is one static Go binary
without cgo: `GOOS=linux GOARCH=arm64` builds it for a Pi Zero 2 W, 3, 4 or 5,
where serial, MIDI and PipeWire work as on a desktop. The Pi only needs the
udev rule and a powered USB port.

So the work is in omm8, and it helps a desktop as much as a Pi.

## 1. MCP over HTTP

`omm8 serve --http ADDR` serves MCP with the SDK's Streamable HTTP handler
(`mcp.NewStreamableHTTPHandler`), stateful, at `/mcp`:

```sh
omm8 serve --http :8765 --tokens ~/.config/omm8/tokens --audio --ui :8008
```

- **One server, many sessions.** `getServer` returns the same `Server` for
  every request, so all sessions share the one model, observer and `turns`.
  Turns already serialize every action on the cursor, and tool calls already
  know their MCP session (`sessionKey`, used by the UI's own client), so a
  second agent waits or gets BUSY like the player's hands. Between agents
  that is only the start: names, roles and a turn are in
  [3](#3-several-agents).
- **Stateful sessions.** Prompts and progress need server-to-client messages,
  which stateless mode refuses.
- **It runs until stopped**, not until a client leaves. The device is still
  connected on demand (`Server.Conn`), so the M8 can be unplugged and plugged
  back in while it runs.
- **stdio stays the default.** `--http` is a second transport, not a
  replacement: local use is unchanged.
- The `m8_state` "ui" field gains the MCP address, so an agent can tell the
  player where to look.

## 2. Authentication

Off loopback, anyone on the network would hold the M8: load a song,
overwrite a saved one. So:

- **Loopback needs nothing.** `--http 127.0.0.1:8765` keeps the SDK's DNS
  rebinding protection and the cross-origin check
  (`http.NewCrossOriginProtection`), as the UI's `guard` does today.
- **Any other address needs a token.** `serve` refuses to start without
  `--tokens FILE`. Requests carry `Authorization: Bearer TOKEN`, checked with
  the SDK's `auth.RequireBearerToken`.
- **A token has a name and a role** ([3](#3-several-agents)).
  `omm8 token add NAME [--role watch|play|edit]` makes a random 256-bit
  token, prints it once and keeps only its SHA-256 in the file (mode 0600),
  one line per token: `NAME ROLE HASH`. `omm8 token list` and
  `omm8 token rm NAME` manage them; a running serve reads the file again
  when it changes, so revoking a token ends its sessions at once. The role
  defaults to `edit`.
- **The web UI takes the same token** when it isn't on loopback: a login
  page sets an HttpOnly cookie. The `X-OMM8` header check for presses stays.
- **No TLS in omm8 at first.** Plain HTTP with a bearer token is fine on a
  home network, and Tailscale or WireGuard covers the rest. A `--tls-cert`
  and `--tls-key` pair can come later if people ask. The docs recommend
  Tailscale for reaching the M8 from outside the house.
- **Dangerous actions over the network.** The guard already needs
  `allow_dangerous` per action. A remote agent's "the user asked" is weaker:
  the player may not be the person at that keyboard. Remote sessions are
  refused dangerous actions unless serve has `--remote-dangerous`.

## 3. Several agents

A jam has several agents on one M8: one writes phrases, another plays notes
over MIDI, a third only listens and comments. omm8 has to say who is there,
what each may do, and whose turn it is to move the cursor.

### Names

Every session has a name the player sees: the token's name, then the MCP
client's own (`clientInfo.name` from `initialize`), such as
`studio/claude-code`. A second session on the same token gets `#2`. On
loopback without a token the name is the client's alone.

The name appears in `m8_state`, the UI, every receipt ("by
studio/claude-code"), `m8_state`'s last action, and in `--record`
recordings, so the player always knows which agent moved their cursor.

### Roles

The token's role decides which tools a session gets. `tools/list` shows only
those, so an agent never tries what it can't do. These roles are about
access, and kept with the token. They are not the roles of `serve --tools`
and `omm8 prompt` (compose, autopilot, perform, conduct), which pick tools
for a way of working: a session would get the tools both allow.

| Role    | Tools                                                                                                                                                                                       |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `watch` | `m8_state`, `m8_screen`, `m8_redraw`, `m8_docs`, `m8_manual`, `m8_read` of what omm8 has seen (reading the rest visits screens with presses), and `m8_listen` without `start_playback`      |
| `play`  | `watch`, plus what never touches the cursor: `m8_midi_note`, `m8_midi_cc`, `m8_midi_cue` in live mode (outside it, a cue first enters live mode, a turn), and `m8_batch` of those           |
| `edit`  | everything: the writes, every read, `m8_press`, `m8_keyjazz`, `m8_goto`, `m8_play`, `m8_stop`, `m8_midi_map`, `m8_midi_mappings`, `m8_claim`, `m8_batch`, `m8_listen` with `start_playback` |

`play` is the jamming role: MIDI moves parameters and plays notes whatever
the M8 shows, so any number of `play` agents can play at once without
taking turns. `allow_dangerous` stays refused remotely unless serve has
`--remote-dangerous` ([2](#2-authentication)), whatever the role.

### Taking turns

Turns already serialize actions with the player's hands: an action waits
for the player to leave the buttons alone, or answers BUSY. Between agents
that isn't enough: two agents editing in turns, action by action, undo each
other's work. So when two or more `edit` sessions are connected, one of them
holds **the turn**:

- **It is flagged.** When a second `edit` session connects, `m8_state` lists
  the sessions with their roles and who holds the turn, the UI shows a
  badge, and each agent's next answer says so once: "2 agents can edit:
  studio/claude-code (holds the turn), laptop/goose".
- **Only the holder moves the cursor.** Another `edit` session's write
  answers `NOT YOUR TURN: studio/claude-code has it`, a status like BUSY,
  with nothing pressed. Its reads of what omm8 has seen, listens and MIDI go
  on as usual.
- **`m8_turn`** asks for the turn (`ask=true`), passes it (`give="NAME"`),
  lets it go (`release=true`), or says who has it and who waits (no
  arguments). The holder's next answers say who asked.
- **It passes on its own** when the holder disconnects, or when it made no
  write for `--turn-idle` (default 60 s) while someone waits.
- **The player decides over everyone.** The UI's sessions card gives the
  turn to any session, or to nobody, which pauses every agent's writes until
  the player gives it again. The player's hands still beat any holder, as
  they do today. `m8_claim` becomes per session: only the holder can claim,
  and a claim ends when the turn passes.
- **With one `edit` session** there is no turn and nothing changes.

### Listening together

Overlapping `m8_listen` calls already work: each opens its own audio stream,
and with `start_playback` the last listener stops the song. `recent=true`
reads the one background recording (`--audio`). So any number of agents
can listen, with no new design. Starting playback needs the `edit` role and
the turn, since it presses PLAY.

What to watch: each listen is one more PulseAudio stream. If that's too
heavy on a Pi Zero, listens tap the background recorder when `--audio`
runs, so the M8's audio is decoded once for every listener. Measure first.

## 4. Clients and tools

- `omm8 call --url URL --token T TOOL JSON` calls a remote server, and
  `tools/dev/m8call.sh` follows.
- [clients.md](clients.md) gains a "remote M8" section for Claude Code
  (`claude mcp add --transport http m8 URL --header "Authorization: Bearer …"`),
  OMP and Goose. Check each against its current HTTP and header syntax before
  writing it.

## 5. The appliance

- The `arm64` binary is already in `make dist`; check it on a real Pi with
  `make device`.
- A systemd user unit (`omm8 serve --http … --audio --ui …`) in the README's
  install section, with the udev rule and `loginctl enable-linger` so it runs
  without a login.
- Measure on a Pi Zero 2 W: screen decoding, whether the observer keeps up
  at 120 BPM ([architecture.md](architecture.md#known-gaps)), and audio recording, which may be
  the heaviest part. If the Zero is too slow, recommend a Pi 4 or 5.
- Discovery (mDNS `_omm8._tcp`) would make the URL `http://m8.local:8765`.
  It's nice to have, after the rest works.

## Order

1. `--http` on loopback, with tests through a real `mcp.Client` over
   `httptest` (several sessions, turns between them, BUSY).
2. Session names in `m8_state`, receipts, the UI and recordings. They are
   useful on stdio too (the UI's own client is already a second session).
3. Tokens with names and roles, `omm8 token`, refusal without one off
   loopback, tool lists by role, refusal of dangerous actions for remote
   sessions; the UI's login.
4. The turn between `edit` sessions: the flag, `m8_turn`, NOT YOUR TURN, the
   idle pass, the UI's sessions card, `m8_claim` per session. Tests with
   several clients on the virtual M8.
5. `omm8 call --url`, the client docs, the changelog.
6. The Pi: build, `make device` on it, measurements (several listeners
   among them), the systemd unit and the README section.

## Decided

- Sessions have names the player sees (from the token and the client).
- Read-only tokens: the `watch` role, with `play` for MIDI-only jamming.
- Several agents listen at once; it already works within one serve.
- Two `edit` agents are flagged and take turns through `m8_turn`; the player
  gives the turn from the UI.
