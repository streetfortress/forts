package main

import (
	"os"
	"strings"
	"testing"
)

// The channel set (docs/reference/release.md, "The channel"): the file
// names the current stable first and unstable after it, --nixpkgs
// spells either as the estate writes it, and a channel outside the set
// is refused with the set in the message.
func TestChannels(t *testing.T) {
	set := channels()
	if len(set) != 2 || set[0] != "26.11" || set[1] != "unstable" || defaultChannel() != "26.11" {
		t.Fatalf("channels: %v", set)
	}
	for in, want := range map[string]string{"26.11": "nixos-26.11", "nixos-26.11": "nixos-26.11", "unstable": "nixos-unstable", "nixos-unstable": "nixos-unstable"} {
		if got, err := nixpkgsRef(in); err != nil || got != want {
			t.Errorf("nixpkgsRef(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"25.05", "27.05", "master", ""} {
		if _, err := nixpkgsRef(in); err == nil || !strings.Contains(err.Error(), "26.11, unstable") {
			t.Errorf("nixpkgsRef(%q): want a refusal that names the set, got %v", in, err)
		}
	}
}

// flake.nix pins the first channel of the file: the two move together at
// a channel switch, and tests/eval-channels.sh checks the same in CI.
func TestChannelsMatchFlake(t *testing.T) {
	raw, err := os.ReadFile("../../flake.nix")
	if err != nil {
		t.Skip(err)
	}
	ref, _ := nixpkgsRef(defaultChannel())
	if !strings.Contains(string(raw), `nixpkgs.url = "github:NixOS/nixpkgs/`+ref+`";`) {
		t.Errorf("flake.nix does not pin %s, the first channel of cmd/fort/channels", ref)
	}
}

// The latest release off `git ls-remote --tags`: the floating tag names
// the commit, the vX.Y.Z tag at that commit is the answer, an annotated
// tag's peeled line is the commit that counts, and nothing else is.
func TestLatestRelease(t *testing.T) {
	const ls = "aaa\trefs/tags/v0.0.14\n" +
		"bbb\trefs/tags/v0.1.0\n" +
		"ccc\trefs/tags/latest\n" + // annotated: the tag object…
		"bbb\trefs/tags/latest^{}\n" + // …and the commit it names
		"zzz\trefs/tags/v26.11.0\n"
	if tag, err := latestRelease(ls); err != nil || tag != "v0.1.0" {
		t.Errorf("latestRelease = %q, %v; want v0.1.0", tag, err)
	}
	if tag, err := latestRelease("bbb\trefs/tags/v0.1.0\nbbb\trefs/tags/v0.1.1\nbbb\trefs/tags/latest\n"); err != nil || tag != "v0.1.1" {
		t.Errorf("two release tags at one commit: %q, %v; want the highest", tag, err)
	}
	if _, err := latestRelease("bbb\trefs/tags/v0.1.0\n"); err == nil || !strings.Contains(err.Error(), `no "latest" tag`) {
		t.Errorf("no latest tag: want a refusal that says so, got %v", err)
	}
	if _, err := latestRelease("ccc\trefs/tags/latest\nbbb\trefs/tags/v0.1.0\n"); err == nil || !strings.Contains(err.Error(), "no vX.Y.Z tag") {
		t.Errorf("latest at an untagged commit: want a refusal that says so, got %v", err)
	}
	if !semverLess("v0.9.9", "v0.10.0") || semverLess("v1.0.0", "v0.99.99") {
		t.Error("semverLess orders numerically")
	}
}
