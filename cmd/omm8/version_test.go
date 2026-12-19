package main

import "testing"

// TestSemver checks that every way omm8 can be built reports a semantic version that sorts where
// the build belongs.
func TestSemver(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		// From the Makefile's git describe.
		{"v1.0.0-0-ge58a10e", "1.0.0"},
		{"v1.0.0-0-ge58a10e-dirty", "1.0.0+ge58a10e.dirty"},
		{"v1.0.0-3-ge58a10e", "1.0.1-dev.3+ge58a10e"},
		{"v1.0.0-3-ge58a10e-dirty", "1.0.1-dev.3+ge58a10e.dirty"},
		{"v1.2.9-12-gabcdef0", "1.2.10-dev.12+gabcdef0"},
		{"v2.0.0-rc.1-0-gabcdef0", "2.0.0-rc.1"},
		{"v2.0.0-rc.1-2-gabcdef0", "2.0.0-rc.1.dev.2+gabcdef0"},
		{"e58a10e", "0.0.0-dev+ge58a10e"},
		{"e58a10e-dirty", "0.0.0-dev+ge58a10e.dirty"},
		// Given as such: VERSION=… or the Go build info.
		{"1.4.2", "1.4.2"},
		{"v1.4.2", "1.4.2"},
		{"v1.0.1-0.20261207104700-e58a10e3ab12", "1.0.1-0.20261207104700-e58a10e3ab12"},
		{"v1.0.1-0.20261207104700-e58a10e3ab12+dirty", "1.0.1-0.20261207104700-e58a10e3ab12+dirty"},
		// Unknown.
		{"", "0.0.0-dev"},
		{"dev", "0.0.0-dev"},
		{"(devel)", "0.0.0-dev"},
		{"v1.0", "0.0.0-dev"},
		{"v01.0.0-0-gabcdef0", "0.0.0-dev"},
	} {
		if got := semver(tc.raw); got != tc.want {
			t.Errorf("semver(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// TestAppVersionIsSemver checks the version of the test binary itself, which has no -ldflags.
func TestAppVersionIsSemver(t *testing.T) {
	if v := appVersion(); !semverRe.MatchString(v) {
		t.Errorf("appVersion() = %q, not a semantic version", v)
	}
}
