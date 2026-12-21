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

.PHONY: build dist notices test race lint md md-check device golden clean

# bin/omm8 may be running as an MCP server at this very moment: build next to it, then rename over
# it, so a running server is never half-written.
build:
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/.omm8.tmp ./cmd/omm8
	mv -f bin/.omm8.tmp bin/omm8

# The release's files, in build/dist: omm8-linux-<arch> for each of DIST_ARCHS, their SHA256SUMS,
# and THIRD_PARTY_LICENSES. CI publishes them for each v* tag.
DIST_ARCHS ?= amd64 arm64
dist:
	rm -rf build/dist
	mkdir -p build/dist
	for arch in $(DIST_ARCHS); do \
		GOOS=linux GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o build/dist/omm8-linux-$$arch ./cmd/omm8 || exit 1; \
	done
	$(MAKE) --no-print-directory notices
	cd build/dist && sha256sum omm8-linux-* > SHA256SUMS

# build/dist/THIRD_PARTY_LICENSES: the license files (and NOTICE, PATENTS) of the code linked into
# the binaries, Go's own and each module's, whose licenses (BSD-3, MIT, Apache-2.0) ask for them
# with every binary copy. A linked module without a license file stops it.
NOTICE_FILES := -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*'
notices:
	@mkdir -p build/dist
	@set -e; out=build/dist/THIRD_PARTY_LICENSES; \
	for arch in $(DIST_ARCHS); do \
		GOOS=linux GOARCH=$$arch $(GO) list -deps \
			-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/omm8; \
	done | sort -u > build/modules.txt; \
	{ \
		echo "omm8 is made with the following code. Their licenses ask for these notices with every copy of"; \
		echo "its binaries."; \
		echo; echo "== The Go standard library and runtime, $$($(GO) env GOVERSION)"; echo; \
		cat "$$($(GO) env GOROOT)/LICENSE" "$$($(GO) env GOROOT)/PATENTS"; \
		while read -r path version dir; do \
			files=$$(find "$$dir" -maxdepth 1 -type f \( $(NOTICE_FILES) \) | sort); \
			if [ -z "$$files" ]; then echo "$$path $$version has no license file in $$dir" >&2; exit 1; fi; \
			echo; echo "== $$path $$version"; \
			for f in $$files; do echo; cat "$$f"; done; \
		done < build/modules.txt; \
	} > $$out; \
	echo "$$out: Go and $$(wc -l < build/modules.txt) modules"

# Offline: the virtual M8, the recordings and their golden files. No M8 needed: OMM8_DEVICE is
# emptied, so an exported one doesn't turn TestDevice on (only make device runs it).
test:
	OMM8_DEVICE= $(GO) test $(PKGS)

# The race detector needs cgo (and so a C compiler): only the test binaries are built with it,
# never bin/omm8.
race:
	OMM8_DEVICE= CGO_ENABLED=1 $(GO) test -race $(PKGS)

# go vet, gofmt, staticcheck (a tool of go.mod, run by go tool, not linked into omm8), and
# shellcheck on the shell scripts: the repository's *.sh and the dev container's hooks.
SCRIPTS = $(shell git ls-files '*.sh') .devcontainer/post-create .devcontainer/post-start
lint:
	$(GO) vet $(PKGS)
	@test -z "$$(gofmt -l $(GODIRS))" || { echo "Not gofmt-ed:" >&2; gofmt -l $(GODIRS) >&2; exit 1; }
	$(GO) tool staticcheck $(PKGS)
	shellcheck $(SCRIPTS)

# The Markdown: Prettier formats it, cSpell checks its spelling (words in cspell.json). Both are
# pinned in lint/package-lock.json, and installed again into lint/node_modules when it changes.
# md-check changes nothing: it fails on Markdown that make md would format, or a word it doesn't know.
MD = git ls-files -z '*.md' | xargs -0
md: lint/node_modules/.package-lock.json
	$(MD) lint/node_modules/.bin/prettier --write --log-level warn --
	$(MD) lint/node_modules/.bin/cspell lint --no-progress --no-summary --show-suggestions --

md-check: lint/node_modules/.package-lock.json
	$(MD) lint/node_modules/.bin/prettier --check --log-level warn --
	$(MD) lint/node_modules/.bin/cspell lint --no-progress --no-summary --show-suggestions --

lint/node_modules/.package-lock.json: lint/package.json lint/package-lock.json
	npm ci --prefix lint --omit=dev --no-audit --no-fund --no-update-notifier --loglevel=error

# The editor on a real M8: writes a phrase in a free song row at the end of track 1, reads it, then empties it all,
# also when a step fails. It skips when that cell is in use. The song is as before, but not the M8's insert defaults
# (the last note and volume entered, the next new chain) nor its cursors in the chain, phrase and table views.
# OMM8_DEVICE=/dev/ttyACM0 picks a port. OMM8_RECORD=F records the session into F, a path from here
# (go test runs in internal/turns, so it is made absolute).
device:
	$(if $(OMM8_RECORD),mkdir -p $(dir $(abspath $(OMM8_RECORD))))
	OMM8_DEVICE=$${OMM8_DEVICE:-auto} $(if $(OMM8_RECORD),OMM8_RECORD=$(abspath $(OMM8_RECORD))) \
		$(GO) test -count=1 -run '^TestDevice$$' -v ./internal/turns/

# Rewrites testdata/recordings/*/*.golden.json from the recordings, after a deliberate change to
# how the screen is read: check `make test`'s failures first.
golden:
	$(GO) test ./internal/golden -update

clean:
	rm -rf build bin/omm8 bin/.omm8.tmp
