# The dev container

How to start it is in [DEVELOPMENT.md](../DEVELOPMENT.md#the-dev-container); this page is what it holds, what it mounts and why, and how to run it without VS Code or with Docker.

[.devcontainer/](../.devcontainer/) has everything to build and test omm8: Debian, the Go and Node of `.tool-versions` through ASDF, gopls, goimports, dlv, shellcheck, the tools `tools/fetch.sh` uses, ffmpeg and the PipeWire client tools. Prettier and cSpell, pinned in `lint/`, are installed by the first `make md`. Open the folder in VS Code with the Dev Containers extension and rootless Podman (or Docker). `post-create` installs the toolchain and runs `make build`; `bin/` is first on the PATH.

The container sees the host's `/dev` at `/run/host/dev`, and at each start `post-start` links the M8's serial port (`/dev/ttyACM0` to `3`) and MIDI (`/dev/snd`) into its own `/dev`. The container's user is the host user, so it opens what the udev rule ([DEVELOPMENT.md](../DEVELOPMENT.md#the-dev-container)) gives the host user, and an M8 plugged in later works without a restart. tycmd also gets the USB devices, the bootloader's HID nodes and the host's udev database (read-only). The host's PipeWire is reached through its PulseAudio socket (`$XDG_RUNTIME_DIR/pulse`), for recording the M8's audio. VS Code forwards the web UI's port, 8008, while something in the container listens on it, and not otherwise: an omm8 on the host can then serve its own UI there.

Per-machine mounts (shell and tool settings) go in `.devcontainer/compose.local.yml`, which is gitignored. VS Code creates it empty on the first start; copy into it the lines of `compose.local.example.yml` you want. Every source listed there must exist on the host, or the container won't start, and all of them are optional.

## What the setup assumes

The dev container was made for one machine, and some of it won't carry over:

- **A Linux host.** The M8 reaches the container through the host's `/dev`. Docker Desktop and Podman machines on macOS or Windows run containers in a VM that doesn't see the M8, so there the container builds and tests omm8 but can't drive the M8. omm8 itself talks to the M8 only on Linux (ALSA for MIDI).
- **The udev rule on the host**, so that the logged-in user opens the M8's serial port and MIDI without root.
- **PipeWire (or PulseAudio) on the host**, with its socket in `$XDG_RUNTIME_DIR/pulse`, which `compose.yml` mounts.
- **Rootless Podman.** `compose.yml` maps the host user onto the image's `dev` user with `userns_mode: keep-id:uid=1000,gid=1000`, which only Podman knows. Any host uid works: Podman maps it onto 1000.
- **SELinux hosts** need no relabelling: the container runs with `label=disable`.
- **Port 8008** free on the host while the web UI runs in the container.

## Docker instead of Podman

Docker refuses `keep-id`. Override it in `compose.local.yml` (this setup is untested with Docker):

```yaml
services:
  dev:
    userns_mode: host
```

Then the container's `dev` user is uid 1000 on the host too. If your uid isn't 1000, files the container creates belong to someone else, and the M8's device nodes may refuse it: run `id -u` first.

## Without VS Code

The same container with plain Podman, from the repository's root:

```sh
podman build -t localhost/omm8:devcontainer --build-arg WORKSPACE_FOLDER=/workspaces/omm8 .devcontainer
podman run -d --init --name omm8_dev --userns keep-id:uid=1000,gid=1000 --security-opt label=disable \
  -v "$PWD:/workspaces/omm8" -v /dev:/run/host/dev:rslave -v /run/udev:/run/udev:ro \
  -v "$XDG_RUNTIME_DIR/pulse:/run/host/pulse" -e PULSE_SERVER=unix:/run/host/pulse/native \
  -v omm8-asdf:/home/dev/.asdf -v omm8-cache:/home/dev/.cache \
  -p 127.0.0.1:8008:8008 localhost/omm8:devcontainer sleep infinity
podman exec omm8_dev .devcontainer/post-create   # once: Go, the tools, make build
podman exec omm8_dev .devcontainer/post-start    # after each start: links the M8 into /dev
podman exec -it omm8_dev bash
```

`--init`, like `init: true` in `compose.yml`, runs an init as PID 1 in front of `sleep infinity`: it reaps the processes left behind, whose zombies would otherwise fill the container's process limit in about a day. A container made before it needs to be made again (in VS Code: _Rebuild Container_).

Inside a plain container, the web UI must listen on every interface to be reached through `-p`: `bin/omm8 bridge --listen 0.0.0.0:8008` (the `-p` above still publishes it on the host's loopback only). Listening on 0.0.0.0 turns off the UI's check of the `Host` header, which on a loopback address refuses any host but `localhost` and loopback addresses: a web page open in the host's browser could then reach the UI through DNS rebinding, press buttons and load a song. Run it so only while you use it. Remove it with `podman rm -f omm8_dev` (the two volumes keep Go and the caches for next time).
