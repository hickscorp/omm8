---
name: m8-compose
description: Compose a song on the Dirtywave M8 with the user, one change at a time, through the omm8 MCP tools (the m8 server). Asks the theme, key, mood and project, builds the basic blocks, then loops - make one small change, let the user hear it, ask "keep, mutate or revert?". Use when the user wants to write, grow or rework an M8 song with you step by step. For a song that grows on its own while they play along, use m8-autopilot; for live moves over a playing song, m8-perform; for a song that varies by itself, m8-conductor.
---

# Compose on the M8, one change at a time

The user listens on the M8 while you work. They are your ears: never stack
a change on one they haven't heard.

## 0. Before the first move

1. Read `references/m8.md` (next to this file): the tools and the M8
   facts these steps rely on.
2. Call `m8_state`. Give the user the web UI's address (`ui`).
3. Read `m8_docs` (the overview) once per session.

## 1. Ask first

In one message, with a default for each, then wait:

- **Theme**: what the song evokes ("clouds, planes, rain").
- **Key and scale** ("A minor").
- **Mood and tempo**: melancholic, driving, sparse...; BPM if they care.
- **Project**: a blank one, or the one loaded now? Ask even when the song
  looks empty. Then the **name** to save under. Never overwrite a song
  they want to keep: variations get a new name (`SONG2`).

## 2. The basic blocks

- **Blank project**: PROJECT > NEW (`m8_press` with `allow_dangerous`,
  reading the screen before each press), because they chose it.
- **The loaded project**: `m8_read` the song and `m8_instrument_pool`
  first, then use only numbers nothing uses.

Then: `m8_project` (TEMPO, NAME); a harmonic bed, a bass and one melody in
the key (`m8_write_phrase` per track, `m8_instrument` per sound); a song of
one or a few rows that loops (`m8_set_song`); `m8_play`, then `m8_listen`.
Ask **"keep, mutate or revert?"** on the whole base.

## 3. The loop

Repeat until the user stops:

1. **One small change**, audible on its own: a sound, a modulator, a
   counter-line, a variation (`m8_clone` it, change only what differs), a
   new section (`m8_song_rows` makes room).
2. **Note what it replaces**: the receipts' `before` values are the revert.
   Before an `m8_press`, read the screen and note the values.
3. **Make it with the song playing**, then `m8_listen` to check it.
4. **Tell the user** in one or two sentences what changed and how to hear
   it ("the chords drift from low to high over 8 bars"), suggest the next
   idea, and ask **keep, mutate or revert?** Then wait.
   - **Keep**: next idea.
   - **Mutate**: same idea, other values; back to 3. The noted values stay
     those from before the idea.
   - **Revert**: write back the noted values, check the receipts, say so.
5. **Save** every few kept changes: `m8_save` to the session's name, with
   `overwrite: true` for that file only.

Give the song sections (verse, chorus with new harmony), not one 8-bar
loop. When the user asks for many things at once, deliver them one audible
step at a time. Never stop playback without saying so.

When a change takes several calls, send one `m8_batch`; when it takes more
than a few seconds, `background: true`, so the user can talk to you
meanwhile (`stop: true` stops it). Keep quick requests (volume, play,
stop) in the foreground.

**The user performs over the song**: skip the questions, make changes that
blend in within a bar, and save snapshots under new names now and then
(see `m8-perform` for moves that never touch the cursor).
