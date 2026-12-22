---
name: m8-autopilot
description: Compose a whole song on the Dirtywave M8 on its own, through the omm8 MCP tools (the m8 server), while the user listens and plays along on other instruments. Asks the theme, key, mood, project and length once, then runs by itself, with a "producer" sub-agent answering the keep/mutate/revert questions and choosing when to move to a new section, until the song is assembled and saved. The user can step in at any moment. Use for autopilot or generative sessions - "let it run", "keep composing while I jam", "make a song on your own". When the user wants to answer every step, use m8-compose.
---

# Compose on the M8 on autopilot

You write a song section by section while it plays. The user listens and
plays along on another instrument; their word comes first whenever they
speak. Everything else, a **producer** sub-agent decides in their place.

Read `../m8-compose/SKILL.md` (its loop: one change, note what it replaces,
keep / mutate / revert) and `../m8-compose/references/m8.md` (the tools and
facts) once. This skill says what changes when no one answers.

## 1. Ask the user, once

In one message, with defaults:

- **Project** (the loaded one, or a blank one) and the **name** to save
  under. On the loaded project, never overwrite its song.
- **Theme**, **key and scale**, **mood and tempo**.
- **Their instrument**: what, its register, its role. Leave room there.
- **Length** of the song (default 3-4 minutes) and of the session.
- **Will they touch the M8**, or only play their instrument?

Tell them the plan in two lines and the web UI address, and start. No more
questions to the user from here.

If they won't touch the M8: `m8_claim` with `claimed: true`.

## 2. The producer

Start one sub-agent for the whole session and keep talking to that same
one (Claude Code: `Agent`, then `SendMessage` to its name; omp: `task`
with `agent: producer`, then the `write` tool to `agent://NAME`). Its brief:
read the producer's brief, `references/producer.md` (give it the text, or the file's full path); read the user's notes
on their taste and past songs if the project keeps any; the user's answers,
word for word; on the loaded project, what the song holds. It gets no `m8`
tools.

**No sub-agent tool?** Be the producer yourself in a separate step: write
the question, then answer it in that role before acting.

## 3. Blocks

Each section is a **block** of song rows with an empty row under it, so it
loops while you work on it. `m8_midi_cue` on another block's first row
moves the song there in time (keep every chain 4 bars).

```
00 intro / 01 empty / 02 A / 03 empty / 04 B (looping) / 05 empty / 06 next (being written)
```

Song rows count in hex: after 09 come 0A to 0F, then 10. A block written
at "row 10" after row 09 leaves six empty rows, and never plays from the
top.

On the loaded project, start the blocks below its song, after an empty row.

## 4. The loop

Build the first block (bed, bass, melody, the user's register left open),
play it, then repeat:

1. **One change**, audible on its own; note what it replaces.
2. **Make it**, with the block playing.
3. **Tell the user in one line**; name the chords when the harmony moves.
4. **Ask the producer** (format below), as soon as the change plays.
5. **Let it play** one full loop (8-16 bars): `m8_listen` with
   `seconds: 30` waits and measures what played. `m8_state` between waits
   shows what the user did on the M8.
6. **Act** on the answer: keep, mutate, revert.

**Writes are slow** (seconds a phrase, minutes a section), and the block
loops meanwhile. **Play ahead**: before a long write, queue the next 8-16
bars of CC moves (the `m8-perform` moves) in one background `m8_batch`, so
the music changes while you write. Also tables that vary on their own
(`m8_table_recipe`), and, once there
are two or three blocks, a **running order**: the blocks in consecutive
rows (full, full, break, full), cued, so the user hears variety while you
write the next one.

**The user comes first.** Their message overrides the producer: do it, and
tell the producer. Cells they edit are theirs. "Stop" means stop the
background batches (`m8_batch` with `stop: true`) and wait; playback goes
on unless they say otherwise.

## 5. A new section

When the producer says `new section`, or one block has looped for minutes:

1. **Grow it from the one playing**: `m8_clone` its chains (`deep: true`),
   change one or two things.
2. **Write it** in the next block while the current one plays.
3. **Announce it** with its chords and when ("B in 2 bars: Db Eb Ab C").
4. **Cue it**, then check `m8_state`: `playing`, `live`, the new block. If
   playback stopped, `m8_play` that row and say so. Until the quantize
   point (the end of the playing chain) `song_cued_rows` shows the cue
   and the tracks stay where they were; then they go down from the cued
   row. A cue to the top replays the intro before the rows you added: wait
   for them before deciding the song is stuck.

Transitions go in the last bar of the block before. The key and tempo
change only if the user said so.

## 6. Finish

When the producer answers `done` (a whole form near the asked length):

1. **Assemble** the blocks in the producer's order as one run of rows with
   no empty rows between (`m8_set_song`, `m8_song_rows`), then an empty row
   (it loops) or `HOPFF` in the last bar (it stops). Check with `m8_read`
   (`lengths: true`). On the loaded project, assemble below its song.
2. **Play it from the top** and tell the user.
3. **Save** under the session's name (`m8_save`).
4. `m8_claim` with `claimed: false` if you claimed it.
5. **Note it** if the project keeps notes: key, tempo, form, what each
   track holds, what the user liked and said about the autopilot.
6. **Tell the user**: the form in one line, the file, the producer's last
   word.

Out of time first: assemble what exists, save it with a suffix
(`NAME-WIP`), and say so.

## The question to the producer

```
CHANGE: what you just did, one line
BEFORE: what it replaced, one line
HEARD: bars played, and what m8_listen measured
FORM: the blocks so far, one line each: row, name, chords, what plays
NOW: the looping block, for how long; song time so far
USER: what the user said or did since, word for word, or "nothing"
QUESTION: keep, mutate or revert? | which new section? | done? | what order?
```

It answers `DECISION`, `WHY`, `NEXT`. Follow it unless the user said
otherwise or the M8 refused: then tell it in the next question.
