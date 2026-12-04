package main

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
)

// channelsFile is the set of nixpkgs channels this release is tested on
// (docs/reference/release.md, "The channel"): one per line, the first the
// default. The estate pins nixpkgs itself and forts follows it, so this
// set is the promise a release makes about where its modules evaluate;
// `fort estate init --nixpkgs` reads it, and CI evaluates the fixture
// hosts against each entry (tests/eval-channels.sh reads the same file).
//
//go:embed channels
var channelsFile string

// channels lists the supported channels in the file's order.
func channels() []string {
	var out []string
	for _, line := range strings.Split(channelsFile, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// defaultChannel is the first channel of the file: the current NixOS
// stable, what an estate gets with no --nixpkgs.
func defaultChannel() string { return channels()[0] }

// stableChannel matches a NixOS stable release as a channel name.
var stableChannel = regexp.MustCompile(`^\d\d\.(05|11)$`)

// nixpkgsRef turns a channel name into the nixpkgs branch an estate's
// flake names: 26.11 → nixos-26.11, unstable → nixos-unstable. The
// branch spelling (nixos-26.11) is accepted too. A channel outside the
// supported set is refused by name, and the error names the set: an
// estate on a channel the release was not tested on gets no promise,
// and the place to say so is before the flake is written.
func nixpkgsRef(channel string) (string, error) {
	c := strings.TrimPrefix(channel, "nixos-")
	supported := false
	for _, s := range channels() {
		if s == c {
			supported = true
		}
	}
	if !supported {
		return "", fmt.Errorf("--nixpkgs %q: this release is tested on %s (docs/reference/release.md, \"The channel\")", channel, strings.Join(channels(), ", "))
	}
	if c != "unstable" && !stableChannel.MatchString(c) {
		return "", fmt.Errorf("--nixpkgs %q: want a NixOS release (26.11) or unstable", channel)
	}
	return "nixos-" + c, nil
}
