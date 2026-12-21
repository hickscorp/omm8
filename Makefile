GO      ?= go
# git describe gives the last release tag (vX.Y.Z), commits since it and the commit; omm8 turns it
# into a semantic version (see cmd/omm8/version.go). Override with VERSION=1.2.3 if needed.
VERSION ?= $(shell git describe --tags --long --dirty --always --match "v[0-9]*" 2>/dev/null)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Static binary: no libc dependency, runs on any Linux distribution.
export CGO_ENABLED := 0

# The repository's Go: not lint/node_modules (an npm package ships Go) nor captures/ (scratch).
PKGS := ./cmd/... ./internal/... ./skills/... ./tools/...
GODIRS := cmd internal skills tools

.PHONY: build dist test race lint md device golden clean

# bin/omm8 may be running as an MCP server at this very moment: build next to it, then rename over
# it, so a running server is never half-written.
build:
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/.omm8.tmp ./cmd/omm8
	mv -f bin/.omm8.tmp bin/omm8

# The release's files, in build/dist: omm8-linux-<arch> for each of DIST_ARCHS, and their
# SHA256SUMS. CI publishes them for each v* tag.
DIST_ARCHS ?= amd64 arm64
dist:
	rm -rf build/dist
	mkdir -p build/dist
	for arch in $(DIST_ARCHS); do \
		GOOS=linux GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o build/dist/omm8-linux-$$arch ./cmd/omm8 || exit 1; \
	done
	cd build/dist && sha256sum omm8-linux-* > SHA256SUMS

# Offline: the virtual M8, the recordings and their golden files. No M8 needed.
test:
	$(GO) test $(PKGS)

# The race detector needs cgo (and so a C compiler): only the test binaries are built with it,
# never bin/omm8.
race:
	CGO_ENABLED=1 $(GO) test -race $(PKGS)

lint:
	$(GO) vet $(PKGS)
	@test -z "$$(gofmt -l $(GODIRS))" || { echo "Not gofmt-ed:" >&2; gofmt -l $(GODIRS) >&2; exit 1; }

# The Markdown: Prettier formats it, cSpell checks its spelling (words in cspell.json). Both are
# pinned in lint/package-lock.json, and installed again into lint/node_modules when it changes.
MD = git ls-files -z '*.md' | xargs -0
md: lint/node_modules/.package-lock.json
	$(MD) lint/node_modules/.bin/prettier --write --log-level warn --
	$(MD) lint/node_modules/.bin/cspell lint --no-progress --no-summary --show-suggestions --

lint/node_modules/.package-lock.json: lint/package.json lint/package-lock.json
	npm ci --prefix lint --omit=dev --no-audit --no-fund --no-update-notifier --loglevel=error

# The editor on a real M8: writes a phrase in a free song row at the end of track 1, reads it, then empties it all,
# also when a step fails. It skips when that cell is in use. The song is as before, but not the M8's insert defaults
# (the last note and volume entered, the next new chain) nor its cursors in the chain, phrase and table views.
# OMM8_DEVICE=/dev/ttyACM0 picks a port.
device:
	OMM8_DEVICE=$${OMM8_DEVICE:-auto} $(GO) test -count=1 -run '^TestDevice$$' -v ./internal/turns/

# Rewrites testdata/recordings/*/*.golden.json from the recordings, after a deliberate change to
# how the screen is read: check `make test`'s failures first.
golden:
	$(GO) test ./internal/golden -update

clean:
	rm -rf build bin/omm8 bin/.omm8.tmp
