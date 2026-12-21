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
omm8 serve --http :8765 --token-file ~/.config/omm8/token --audio --ui :8008
```

- **One server, many sessions.** `getServer` returns the same `Server` for
  every request, so all sessions share the one model, observer and `turns`.
  Turns already serialize every action on the cursor, and tool calls already
  know their MCP session (`sessionKey`, used by the UI's own client), so a
  second agent waits or gets BUSY like the player's hands.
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
  `--token-file`. Requests carry `Authorization: Bearer TOKEN`, checked in
  constant time with the SDK's `auth.RequireBearerToken`. `omm8 token` writes
  a random 256-bit token to the file (mode 0600) and prints it once.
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

## 3. Clients and tools

- `omm8 call --url URL --token-file F TOOL JSON` calls a remote server, and
  `tools/dev/m8call.sh` follows.
- [clients.md](clients.md) gains a "remote M8" section for Claude Code
  (`claude mcp add --transport http m8 URL --header "Authorization: Bearer …"`),
  OMP and Goose. Check each against its current HTTP and header syntax before
  writing it.

## 4. The appliance

- The `arm64` binary is already in `make dist`; check it on a real Pi with
  `make device`.
- A systemd user unit (`omm8 serve --http … --audio --ui …`) in the README's
  install section, with the udev rule and `loginctl enable-linger` so it runs
  without a login.
- Measure on a Pi Zero 2 W: screen decoding, the observer's gap at 120 BPM
  ([protocol-notes.md](protocol-notes.md)), and audio recording, which may be
  the heaviest part. If the Zero is too slow, recommend a Pi 4 or 5.
- Discovery (mDNS `_omm8._tcp`) would make the URL `http://m8.local:8765`.
  It's nice to have, after the rest works.

## Order

1. `--http` on loopback, with tests through a real `mcp.Client` over
   `httptest` (several sessions, turns between them, BUSY).
2. Tokens, `omm8 token`, refusal without one off loopback, refusal of
   dangerous actions for remote sessions; the UI's login.
3. `omm8 call --url`, the client docs, the changelog.
4. The Pi: build, `make device` on it, measurements, the systemd unit and the
   README section.

## Open questions

- Should a session say who it is (a name the player sees in the UI and in
  receipts), so the player knows which agent moved their cursor?
- Do read-only tokens make sense, for an agent that only watches and
  listens?
- Can audio be shared by more than one listening agent, or does `m8_listen`
  need to take turns too?
