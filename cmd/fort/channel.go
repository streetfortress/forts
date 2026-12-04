package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// channelFindings is the gate over the estate's nixpkgs channel
// (docs/reference/release.md, "The channel"; forts#322). The estate pins
// nixpkgs and forts follows it, and a release promises the set of
// channels it is tested on (cmd/fort/channels). The lock is what the
// hosts build against, so the lock is what is read: nixos/flake.lock,
// the same file `fort --version` reads. An estate that has no lock yet
// has nothing here. Every finding is a warning — such an estate still
// evaluates — and names the lines to write.
func channelFindings(root string) []finding {
	p, err := readPin(filepath.Join(root, "nixos", "flake.lock"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []finding{{"warning", "nixos/flake.lock", err.Error()}}
	}
	if !p.hasNixpkgs {
		return nil
	}
	tested := make([]string, 0, 2)
	for _, c := range channels() {
		ref, _ := nixpkgsRef(c)
		tested = append(tested, ref)
	}
	def, _ := nixpkgsRef(defaultChannel())
	pinLines := fmt.Sprintf("nixpkgs.url = \"github:NixOS/nixpkgs/%s\"; forts.inputs.nixpkgs.follows = \"nixpkgs\"; then nix flake lock ./nixos", def)
	const where = "(docs/reference/release.md, \"The channel\")"
	switch {
	case p.nixpkgsFollowsForts:
		// The pre-v0.1.0 shape: the estate's channel moves with the
		// framework's test pin, which is not a promise.
		return []finding{{"warning", "nixos/flake.nix", "nixpkgs follows forts/nixpkgs — the estate's channel then moves with the framework's development pin, which is not a promise " + where + ". Pin it: " + pinLines}}
	case p.nixpkgs == "":
		return []finding{{"warning", "nixos/flake.nix", "nixpkgs.url names no branch — the lock tracks the default branch of nixpkgs, which no release is tested on " + where + ". Name a channel: " + pinLines}}
	}
	var out []finding
	supported := false
	for _, t := range tested {
		if t == p.nixpkgs {
			supported = true
		}
	}
	if supported {
		out = append(out, finding{"info", "nixpkgs", p.nixpkgs + " — the estate's pin; this release is tested on it"})
	} else {
		out = append(out, finding{"warning", "nixos/flake.nix", fmt.Sprintf("nixpkgs is %s — this release is tested on %s %s; a module may read an option that channel does not have, and the release note names no floor for it", p.nixpkgs, strings.Join(tested, " and "), where)})
	}
	if p.fortsOwnNixpkgs {
		out = append(out, finding{"warning", "nixos/flake.nix", "forts carries a nixpkgs of its own beside the estate's — two nixpkgs serve one estate, and the modules evaluate against the one the hosts do not build with. Add forts.inputs.nixpkgs.follows = \"nixpkgs\"; then nix flake lock ./nixos"})
	}
	return out
}
