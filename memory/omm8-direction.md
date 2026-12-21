---
name: omm8-direction
description: omm8's design principles (shared M8, snapshots not events, declarative writes, MIDI for live moves, macros checked on screen, model profiles, one pure Go project)
metadata:
  type: project
---

- **The goal is live performance:** an agent that programs phrases and loops, changes notes and chords, tweaks sounds and uses tables, beside a person playing the same M8. Not offline song-file generation: editing song files was rejected as a workaround.
- **Snapshots, not events.** omm8 watches the screen into a snapshot model and never replays events, since events replayed in a wrong order would make the model drift.
- **Declarative writes.** Writes state the result, are idempotent, return before/after receipts, take turns on the single cursor (BUSY / STOPPED) and put the player's cursor back. Live moves go over USB MIDI (mapped CCs, song row cues), which never touch the cursor.
- **Macros over single presses.** Prefer high-level tools that check every step against the screen (write a phrase, set a parameter) to an agent pressing buttons, and keep latency low.
- **Other models stay easy to add** (Model:01, headless, clones): everything model-, firmware- or font-specific lives in `internal/profile`, as Go structs.
- **One pure Go project**, laid out the standard way, with no trace of an earlier version or a rebuild plan in the docs, changelog or code.
- **The player's way in** when omm8 holds the M8 is the bridge: a small web UI and m8c over a pty, both going through omm8.

**Why:** a shared live instrument only works if the agent never fights the player for the cursor and never trusts a model the screen contradicts.

**How to apply:** keep new features within the shared-M8 model ([md/sharing-the-m8.md](../md/sharing-the-m8.md)); what is left to do is in md/architecture.md, "Left to do", and md/backlog.md. See [[repo-audiences]] and AGENTS.md.
