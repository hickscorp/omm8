# Which models to try

omm8 needs a model that is good at two things at once:

- **Tool use over long sessions.** That means calling tools in sequence, keeping track of hex numbers and of the song's structure (song → chain → phrase), and reading `BUSY`, `STOPPED` and receipts correctly instead of retrying blindly.
- **Harmony and arrangement.** That means chords as semitone offsets (an `ARP37` is a minor triad; tables hold transposes), voice leading across phrases, scales, rhythm on 16 steps, and building a track up over song rows.

omm8 checks every value on screen, so a model's slips get caught rather than written. A weaker model still costs time and makes musically poorer choices.

These suggestions come from general reputation, not from tests on omm8. Model lineups change quickly: check the current versions.

## Hosted

| Model                                  | Use it for                                                                                                                                   |
| -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| **Claude Opus 5.5**                    | Composing and arranging: whole sections, harmonic plans, sound design over many steps. The strongest at long tool sessions, and the slowest. |
| **Claude Sonnet 5.5**                  | The default for a session with a player: fast enough to react, good at both tool use and theory.                                             |
| **Claude Haiku 5.5**                   | Quick live moves where speed matters more than depth: CC sweeps, cues, small phrase variations.                                              |
| Other frontier models (OpenAI, Google) | Comparable tool use. Worth comparing on the same prompts.                                                                                    |

## Open-weight (for Goose or OMP with a local or self-hosted model)

Look for models trained for agentic tool calling:

- **Qwen3** (large or coder versions): strong, reliable tool calling.
- **gpt-oss-120b and gpt-oss-20b**: built for tool use. They use OpenAI's "harmony" chat format, which the serving stack must support. That is a different thing from musical harmony.
- **Kimi K2**, **GLM-4.5/4.6**, **DeepSeek V3**: large mixture-of-experts models, good at multi-step tool use.

Small local models (under about 30B) tend to lose track of hex values and of where they are in the song. They are fine for `m8_midi_*` moves, less so for writing phrases.

## Splitting the work

A practical setup uses two models: a strong one composes with the `m8_set_*` tools between songs or sections, and a fast one performs during the song with `m8_state` and the MIDI tools.

## How to compare models

Give each model the same tasks on a fresh project and look at the result on the M8, not only at the transcript. For example:

1. "Write a 4-chord progression in A minor on track 1, one chord per phrase, as arpeggios."
2. "Add a bass line on track 2 that follows the chords."
3. "Make instrument 00 brighter at every second phrase with a CC sweep."

`omm8 call` replays tool calls through a real MCP client, so failing cases can be kept and run again ([cli.md](cli.md#mcp-calls)).
