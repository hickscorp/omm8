# Versions and releases

omm8 follows [Semantic Versioning](https://semver.org). A release is a git tag `vX.Y.Z`, and what each one changes is in the [changelog](../CHANGELOG.md).

`omm8 version` prints `omm8` and the version, without the `v`. The version comes from `git describe` when `make build` runs. A build from a commit after a release reports a pre-release of the next patch, so builds sort in the order they were made:

| Built from                              | `omm8 version`                    |
| --------------------------------------- | --------------------------------- |
| the commit tagged `v0.1.0`              | `omm8 0.1.0`                      |
| 3 commits after `v0.1.0`                | `omm8 0.1.1-dev.3+g1a2b3c4`       |
| the same, with uncommitted changes      | `omm8 0.1.1-dev.3+g1a2b3c4.dirty` |
| a checkout without release tags         | `omm8 0.0.0-dev+g1a2b3c4`         |
| `go run`, or anything without the above | `omm8 0.0.0-dev`                  |

What a version promises covers what agents and scripts rely on:

- the MCP tools: their names, their arguments, and the shape of their answers (statuses such as `BUSY` and `STOPPED`, receipts, the JSON of reads);
- the commands and their flags, and their exit codes;
- the recording format (`OMM8REC1`).

A **major** release breaks one of those, such as removing a tool or an argument. A **minor** release adds to them, such as a new tool, argument or command, or support for another M8 model. A **patch** release fixes bugs. While the major version is 0, as now, a breaking change bumps the minor version instead (0.1.0 to 0.2.0), and anything else bumps the patch. The wording of answers, the web UI and the timings of taking turns can change in any release.

A change that agents, players or scripts would notice adds a line under _Unreleased_ in the changelog, in the same commit.

## Releasing

1. Check: `make build lint test race`, and `make device` with the M8 connected.
2. In [CHANGELOG.md](../CHANGELOG.md), move what is under _Unreleased_ to a new heading with the version and the date.
3. Commit and tag: `git tag -a v0.2.0 -m "omm8 0.2.0"`, then `make build`. `omm8 version` now says `omm8 0.2.0`.
4. Push the commit and the tag: `git push origin main v0.2.0`. Name the tag: `--follow-tags` skips lightweight tags.

CI ([`.forgejo/workflows/ci.yml`](../.forgejo/workflows/ci.yml)) does the rest. On every push it runs `make lint test race dist` and keeps the binaries as the run's artifacts. On a `v*` tag it also checks that they report the tag's version, then publishes a release titled `omm8 0.2.0` with `omm8-linux-amd64`, `omm8-linux-arm64` and `SHA256SUMS`, and that version's section of the changelog as its notes. The release fails if the changelog has no section for it. A tag with a pre-release version (`v1.0.0-rc.1`) makes a pre-release.

CI runs in `golang` images, whose Go must match `.tool-versions`: a job step checks that they agree. To bump Go, change `.tool-versions`, `go.mod` and the image in `ci.yml` together.
