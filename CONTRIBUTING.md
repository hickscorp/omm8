# Contributing to omm8

Issues and pull requests are welcome on GitHub.

The GitHub repository is a mirror: omm8 is developed in another repository, which pushes to GitHub. A pull request isn't merged with GitHub's button. It is fetched, tested and merged by hand there, and reaches GitHub with the next push. If its commits are kept as they are, GitHub shows it as merged. If they had to change (a rebase, or squashing them), the pull request is closed with a link to the commit that holds your change. Either way, your commits keep you as their author.

Before you open one:

- Read [DEVELOPMENT.md](DEVELOPMENT.md): everything builds and runs in the dev container.
- Run `make build lint test`, and `make race` if the change touches goroutines. After editing Markdown, run `make md`.
- A change that agents, players or scripts would notice adds a line under _Unreleased_ in [CHANGELOG.md](CHANGELOG.md), in the same commit.
- Keep to the design in [AGENTS.md](AGENTS.md): the player and the agent share one M8, and anything specific to an M8 model or firmware lives in `internal/profile`.
- Write plain commit messages that say what the change does.

Testing on a real M8 is welcome but not required: say in the pull request whether you did, and on which firmware.

omm8 is under the [PolyForm Noncommercial License 1.0.0](LICENSE): free for any noncommercial use. By opening a pull request, you agree that your contribution is under the same license.
