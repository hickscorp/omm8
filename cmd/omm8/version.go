package main

import (
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
)

// semverRe is the regular expression of semver.org (2.0.0), for a version without a leading "v".
var semverRe = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?` +
	`(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

// describeRe matches what the Makefile gets from `git describe --tags --long --dirty`: the last
// release tag, the number of commits since it, the abbreviated commit, and whether the tree had
// changes. For example: v1.2.0-3-g1a2b3c4-dirty.
var describeRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?-(\d+)-g([0-9a-f]+)(-dirty)?$`)

// commitRe matches what `git describe --always --dirty` gives when there is no release tag yet:
// the abbreviated commit alone.
var commitRe = regexp.MustCompile(`^([0-9a-f]{4,})(-dirty)?$`)

// appVersion returns the version omm8 reports: always a semantic version, without a leading "v", so
// that scripts can compare it.
func appVersion() string {
	raw := version
	if raw == "" || raw == "dev" {
		// Not built by the Makefile. Builds in a git checkout still record a
		// version (a pseudo-version) in the binary.
		if info, ok := debug.ReadBuildInfo(); ok {
			raw = info.Main.Version
		}
	}
	return semver(raw)
}

// semver turns a version as built into a semantic version that sorts where the build belongs:
//
//	v1.2.0-0-g1a2b3c4        → 1.2.0                         (the release itself)
//	v1.2.0-3-g1a2b3c4        → 1.2.1-dev.3+g1a2b3c4          (after 1.2.0, before 1.2.1)
//	v1.3.0-rc.1-2-g1a2b3c4   → 1.3.0-rc.1.dev.2+g1a2b3c4     (after rc.1, before 1.3.0)
//	v1.2.0-0-g1a2b3c4-dirty  → 1.2.0+g1a2b3c4.dirty          (uncommitted changes)
//	1a2b3c4                  → 0.0.0-dev+g1a2b3c4            (no release tag yet)
//	"", "dev", "(devel)"     → 0.0.0-dev                     (version unknown)
//
// A version that is already semantic (v1.2.0, or a Go pseudo-version) is kept, without its "v".
func semver(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := describeRe.FindStringSubmatch(raw); m != nil {
		major, minor, patch, pre, commits, sha, dirty := m[1], m[2], m[3], m[4], m[5], m[6], m[7] != ""
		build := ""
		if commits != "0" || dirty {
			build = "+g" + sha
			if dirty {
				build += ".dirty"
			}
		}
		var v string
		switch {
		case commits == "0":
			v = major + "." + minor + "." + patch + pre
		case pre != "":
			// Still before the release the pre-release leads to.
			v = major + "." + minor + "." + patch + pre + ".dev." + commits
		default:
			// After the release: the next patch is the closest version it can sort before.
			p, _ := strconv.Atoi(patch)
			v = major + "." + minor + "." + strconv.Itoa(p+1) + "-dev." + commits
		}
		if v += build; semverRe.MatchString(v) {
			return v
		}
	}
	if m := commitRe.FindStringSubmatch(raw); m != nil {
		v := "0.0.0-dev+g" + m[1]
		if m[2] != "" {
			v += ".dirty"
		}
		return v
	}
	if v := strings.TrimPrefix(raw, "v"); semverRe.MatchString(v) {
		return v
	}
	return "0.0.0-dev"
}
