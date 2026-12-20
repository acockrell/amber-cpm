package ui

import "testing"

func TestShortenVersion(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		// Go pseudo-version → short SHA. Both forms (with "." or "-"
		// separator before the timestamp) are recognised.
		{"v0.1.1-0.20260608003454-05e216fef937", "05e216f"},       // form: post-tag
		{"v0.0.0-20260101000000-abcdef012345", "abcdef0"},         // form: no prior tag
		{"v1.2.3-beta1.0.20260101000000-fedcba987654", "fedcba9"}, // form: prerelease
		// Real semver tags pass through.
		{"v1.0.0", "v1.0.0"},
		{"v0.2.0-beta1", "v0.2.0-beta1"},
		// Replace sentinels handled by the caller, not here.
		{"local", "local"},
		{"unknown", "unknown"},
	}
	for _, c := range cases {
		if got := shortenVersion(c.in); got != c.want {
			t.Errorf("shortenVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
