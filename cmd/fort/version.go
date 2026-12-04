package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// buildRev is the commit this binary was built from: the flake stamps
// it (-X main.buildRev=<shortRev>) because a flake build sees the rev
// and never the tag — `self` carries no tag. A `go run` or `go build`
// outside nix leaves it "dev".
var buildRev = "dev"

// version — `fort --version`. The tag lives in one place only, the
// estate's lock (docs/release.md): forts.url names it (?ref=refs/tags/
// v0.0.1) and nixos/flake.lock records it next to the rev it resolved
// to. So the binary prints its own rev, and when it runs inside an
// estate it reads that lock and joins the two: the tag the estate
// pins, and whether this binary is that pin's build. Outside an estate,
// or on an estate that pins a branch, there is no tag to print and the
// line says which.
func version(w io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintf(w, "⛫ fort %s\n", buildRev) // a checkout of nothing: the build is the answer
		return nil
	}
	pin, err := readPin(filepath.Join(root, "nixos", "flake.lock"))
	if err != nil {
		fmt.Fprintf(w, "⛫ fort %s\n", buildRev)
		if os.IsNotExist(err) {
			return nil // not an estate (or not yet locked)
		}
		return fmt.Errorf("nixos/flake.lock: %w", err)
	}
	if buildRev == "dev" {
		// An unstamped build cannot be compared with the lock.
		fmt.Fprintf(w, "⛫ fort %s (this binary)\n  the estate pins %s\n", buildRev, pin)
		return nil
	}
	if !strings.HasPrefix(pin.rev, buildRev) {
		// The binary and the lock disagree: say both, and which is which.
		fmt.Fprintf(w, "⛫ fort %s (this binary)\n", buildRev)
		fmt.Fprintf(w, "  the estate pins %s\n", pin)
		fmt.Fprintf(w, "  this binary is not the pin's build — a checkout, --override-input, or a profile installed from another lock\n")
		return nil
	}
	// One line, as `go version` gives one: the tag and the commit it is.
	fmt.Fprintf(w, "⛫ fort %s\n", pin)
	return nil
}

// releaseTag matches the name of a release tag.
var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// pin is what the estate's lock says about its forts input, and about
// the nixpkgs the estate's hosts build against (docs/release.md, "The
// channel"): the estate pins a channel and forts follows it, or — an
// estate from before v0.1.0 — nixpkgs follows forts.
type pin struct {
	tag string // "v0.0.1" when forts.url names refs/tags/…; "" otherwise
	ref string // the original ref as written, tag or branch; "" when none
	rev string // the locked commit
	// nixpkgs is the branch the estate's nixpkgs input names
	// (nixos-26.11); "" when the estate names none, or follows forts.
	nixpkgs string
	// nixpkgsFollowsForts: the root's nixpkgs input is ["forts","nixpkgs"],
	// the shape the template rendered before v0.1.0.
	nixpkgsFollowsForts bool
	// fortsOwnNixpkgs: the forts node carries a nixpkgs node of its own
	// beside the estate's — the estate pinned nixpkgs and did not point
	// forts at it, so two nixpkgs serve one estate.
	fortsOwnNixpkgs bool
	// hasNixpkgs: the root names a nixpkgs input at all (a lock that
	// predates the input, or a hand-written one, may not).
	hasNixpkgs bool
}

func (p pin) String() string {
	short := p.rev
	if len(short) > 7 {
		short = short[:7]
	}
	var s string
	switch {
	case p.tag != "":
		s = fmt.Sprintf("%s at %s", p.tag, short)
	case p.ref != "":
		s = fmt.Sprintf("%s at %s — a branch, not a release (docs/release.md)", p.ref, short)
	default:
		s = fmt.Sprintf("%s — forts.url names no ref (docs/release.md)", short)
	}
	// The channel beside the pin (#323): the one fact the tag no longer
	// carries, read from the same lock.
	switch {
	case p.nixpkgs != "":
		s += " · " + p.nixpkgs
	case p.nixpkgsFollowsForts:
		s += " · nixpkgs follows forts"
	}
	return s
}

// readPin reads the forts node of a flake.lock. The lock's shape is
// nix's: nodes.<name>.{original,locked}, with the input names resolved
// through the root node — the estate template names the input `forts`,
// and that is what the root node's inputs map says.
func readPin(lockPath string) (pin, error) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return pin{}, err
	}
	var lock struct {
		Root  string              `json:"root"`
		Nodes map[string]lockNode `json:"nodes"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return pin{}, err
	}
	root, ok := lock.Nodes[lock.Root]
	if !ok {
		return pin{}, fmt.Errorf("no root node %q", lock.Root)
	}
	raw, ok := root.Inputs["forts"]
	if !ok {
		return pin{}, fmt.Errorf("the root node has no input named forts")
	}
	var name string
	if err := json.Unmarshal(raw, &name); err != nil {
		// A follows entry is a path (["forts","nixpkgs"]); the forts
		// input itself is never one. Treat anything else as absent.
		return pin{}, fmt.Errorf("the forts input is not a node name")
	}
	node, ok := lock.Nodes[name]
	if !ok {
		return pin{}, fmt.Errorf("no node %q for the forts input", name)
	}
	p := pin{ref: node.Original.Ref, rev: node.Locked.Rev}
	switch {
	case strings.HasPrefix(p.ref, "refs/tags/"):
		p.tag = strings.TrimPrefix(p.ref, "refs/tags/")
	case releaseTag.MatchString(p.ref):
		// A github: url (github:owner/forts/v0.0.11) records the ref
		// bare, with no refs/tags/ prefix, so a tag and a branch look
		// alike. The release tags are vMAJOR.MINOR.PATCH (docs/release.md).
		p.tag = p.ref
	}
	// The estate's nixpkgs: a node of the root's own (the estate pins a
	// channel), or a follows path into forts (the pre-v0.1.0 shape).
	if raw, ok := root.Inputs["nixpkgs"]; ok {
		p.hasNixpkgs = true
		var own string
		var follows []string
		switch {
		case json.Unmarshal(raw, &own) == nil:
			if n, ok := lock.Nodes[own]; ok {
				p.nixpkgs = strings.TrimPrefix(n.Original.Ref, "refs/heads/")
			}
		case json.Unmarshal(raw, &follows) == nil && len(follows) > 0 && follows[0] == "forts":
			p.nixpkgsFollowsForts = true
		}
	}
	// And whether forts follows it back: a forts node whose nixpkgs is a
	// node of its own, while the estate pins one, is two nixpkgs.
	if raw, ok := node.Inputs["nixpkgs"]; ok && !p.nixpkgsFollowsForts && p.hasNixpkgs {
		var own string
		if json.Unmarshal(raw, &own) == nil {
			p.fortsOwnNixpkgs = true
		}
	}
	return p, nil
}

// lockNode is one node of a flake.lock, the fields the verbs read.
type lockNode struct {
	Inputs   map[string]json.RawMessage `json:"inputs"`
	Original struct {
		Ref string `json:"ref"`
	} `json:"original"`
	Locked struct {
		Rev string `json:"rev"`
	} `json:"locked"`
}
