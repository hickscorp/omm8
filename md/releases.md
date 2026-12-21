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

1. Check: `make build lint test race md-check`, and `make device` with the M8 connected.
2. In [CHANGELOG.md](../CHANGELOG.md), move what is under _Unreleased_ to a new heading with the version and the date.
3. Commit and tag: `git tag -a v0.2.0 -m "omm8 0.2.0"`, then `make build`. `omm8 version` now says `omm8 0.2.0`.
4. Push the commit and the tag: `git push origin main v0.2.0`. Name the tag: `--follow-tags` skips lightweight tags.

CI ([`.forgejo/workflows/ci.yml`](../.forgejo/workflows/ci.yml)) does the rest. On every push it runs `make lint test race dist`, and `make md-check` once its Node is 22.18 or later, and keeps the binaries as the run's artifacts. On a `v*` tag it also checks that they report the tag's version, then publishes a release titled `omm8 0.2.0` with `omm8-linux-amd64`, `omm8-linux-arm64`, `SHA256SUMS` and `THIRD_PARTY_LICENSES`, and that version's section of the changelog as its notes. `THIRD_PARTY_LICENSES` holds the license files of the code linked into the binaries (Go's and each module's): their BSD, MIT and Apache licenses ask for them with every binary copy, so a release never goes without it. `make dist` writes it from `go list -deps`, and stops when a linked module has no license file. The release fails if the changelog has no section for it. A tag with a pre-release version (`v1.0.0-rc.1`) makes a pre-release. Then it publishes the same release on GitHub ([below](#the-github-mirror)).

CI runs in `golang` images, whose Go must match `.tool-versions`: a job step checks that they agree. To bump Go, change `.tool-versions`, `go.mod` and the image in `ci.yml` together.

## The GitHub mirror

Forgejo is where omm8 lives. A push mirror copies it to GitHub, the public repository, with `git push --mirror`. Each sync makes GitHub match Forgejo: a branch, tag or merge made only on GitHub is overwritten or deleted. So nothing is merged, tagged or released by hand on GitHub.

### Releases

After the Forgejo release, CI runs [`tools/github-release.sh`](../tools/github-release.sh), which publishes the same files and notes on GitHub. It waits up to 10 minutes for the push mirror to bring the tag, and checks that GitHub's tag is on the same commit, so the release never creates a tag of its own. It creates a draft, uploads the files, then publishes it. A release already published is left alone; a draft left by a failed run is made again.

It needs, in the Forgejo repository's Actions settings:

- the variable `GH_REPO`: the GitHub repository, as `owner/omm8`;
- the secret `GH_RELEASE_TOKEN`: a fine-grained GitHub token for that repository only, with _Contents: read and write_. It expires: when it does, the step fails and releases stop reaching GitHub.

Without them the step says so and does nothing. The push mirror should have "Sync when commits are pushed" on, or the tag can arrive after the 10 minutes.

If the step fails (`did not reach GitHub`: sync the push mirror first), publish by hand from the dev container. Download the Forgejo release's four files into a directory, and its changelog section into a file (the `awk` of `ci.yml`). Then:

```sh
read -rs GH_TOKEN && export GH_TOKEN
GH_REPO=owner/omm8 tools/github-release.sh v0.2.0 DIR NOTES
```

Rerunning the CI job instead may fail at the Forgejo release, which already exists.

### Pull requests

Pull requests come in on GitHub ([CONTRIBUTING.md](../CONTRIBUTING.md) tells contributors how they are merged). They are merged here and pushed to Forgejo, never merged on GitHub. With a `github` remote for the GitHub repository:

1. `tools/dev/pr.sh 42` fetches pull request 42 into the branch `pr-42` and lists its commits and the files it changes. It runs nothing.
2. Read the whole diff before running it or pushing `pr-42` to Forgejo: Forgejo CI runs every pushed branch on our runner with the repository's secrets, the GitHub token among them. `pr.sh` flags changes to what CI, make and the dev container run.
3. Test it in the dev container (`make build lint test`, and the rest of [AGENTS.md](../AGENTS.md#commands) as the change needs), and check its changelog line.
4. Merge it on `main` and push to Forgejo. With its commits kept as they are (`git merge --ff-only pr-42`, or a merge commit), GitHub marks the pull request merged once the mirror syncs. After a rebase or squash, close it on GitHub with the hash of the commit.
