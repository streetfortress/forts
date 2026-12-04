package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lock of an estate that pins its channel and points forts at it
// (the v0.1.0 template): the root owns nixpkgs, forts follows it.
const lockOnChannel = `{
  "nodes": {
    "forts": {
      "inputs": { "nixpkgs": ["nixpkgs"], "sops-nix": "sops-nix" },
      "locked": { "owner": "streetfortress", "repo": "forts", "rev": "c3043cc7e92e93d07c81ddd848d964aa0f395d1c", "type": "github" },
      "original": { "owner": "streetfortress", "ref": "v0.1.0", "repo": "forts", "type": "github" }
    },
    "nixpkgs": {
      "locked": { "owner": "NixOS", "repo": "nixpkgs", "rev": "ddb397f", "type": "github" },
      "original": { "owner": "NixOS", "ref": "nixos-26.11", "repo": "nixpkgs", "type": "github" }
    },
    "sops-nix": { "inputs": { "nixpkgs": ["forts", "nixpkgs"] }, "locked": { "rev": "0" }, "original": {} },
    "root": { "inputs": { "forts": "forts", "nixpkgs": "nixpkgs", "sops-nix": ["forts", "sops-nix"] } }
  },
  "root": "root",
  "version": 7
}`

// The same estate on a channel no release is tested on, and the same
// estate that pinned nixpkgs but left forts with a nixpkgs of its own.
var (
	lockOnOldChannel = strings.Replace(lockOnChannel, `"ref": "nixos-26.11"`, `"ref": "nixos-25.05"`, 1)
	lockTwoNixpkgs   = strings.Replace(strings.Replace(lockOnChannel, `"nixpkgs": ["nixpkgs"], "sops-nix": "sops-nix"`, `"nixpkgs": "nixpkgs_2", "sops-nix": "sops-nix"`, 1),
		`"sops-nix": { "inputs"`, `"nixpkgs_2": { "locked": { "rev": "1" }, "original": { "owner": "NixOS", "ref": "nixos-26.11", "repo": "nixpkgs", "type": "github" } },
    "sops-nix": { "inputs"`, 1)
)

func estateWithLock(t *testing.T, lock string) string {
	t.Helper()
	root := t.TempDir()
	if lock == "" {
		return root
	}
	if err := os.MkdirAll(filepath.Join(root, "nixos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nixos", "flake.lock"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// The channel rules (forts#322): the estate's pin is an info line when the
// release is tested on it and a warning when not; an estate that still
// follows forts/nixpkgs, or names no branch, or carries two nixpkgs, is
// told the lines to write; no lock, no findings.
func TestChannelFindings(t *testing.T) {
	if fs := channelFindings(estateWithLock(t, "")); len(fs) != 0 {
		t.Errorf("no lock: %+v", fs)
	}
	if fs := channelFindings(estateWithLock(t, lockOnGithubTag)); len(fs) != 0 {
		t.Errorf("a lock with no nixpkgs input: %+v", fs)
	}
	fs := channelFindings(estateWithLock(t, lockOnChannel))
	if len(fs) != 1 || fs[0].level != "info" || fs[0].dir != "nixpkgs" || !strings.HasPrefix(fs[0].msg, "nixos-26.11") {
		t.Errorf("a supported channel: %+v", fs)
	}
	fs = channelFindings(estateWithLock(t, lockOnOldChannel))
	if len(fs) != 1 || fs[0].level != "warning" || !strings.Contains(fs[0].msg, "nixpkgs is nixos-25.05") || !strings.Contains(fs[0].msg, "nixos-26.11 and nixos-unstable") {
		t.Errorf("an unsupported channel: %+v", fs)
	}
	fs = channelFindings(estateWithLock(t, lockOnTag)) // the pre-v0.1.0 shape
	if len(fs) != 1 || fs[0].level != "warning" || fs[0].dir != "nixos/flake.nix" || !strings.Contains(fs[0].msg, "follows forts/nixpkgs") || !strings.Contains(fs[0].msg, `forts.inputs.nixpkgs.follows = "nixpkgs"`) {
		t.Errorf("follows forts: %+v", fs)
	}
	fs = channelFindings(estateWithLock(t, lockTwoNixpkgs))
	if len(fs) != 2 || fs[0].level != "info" || fs[1].level != "warning" || !strings.Contains(fs[1].msg, "two nixpkgs") {
		t.Errorf("two nixpkgs: %+v", fs)
	}
	fs = channelFindings(estateWithLock(t, strings.Replace(lockOnChannel, `"ref": "nixos-26.11", `, "", 1)))
	if len(fs) != 1 || fs[0].level != "warning" || !strings.Contains(fs[0].msg, "names no branch") {
		t.Errorf("no branch: %+v", fs)
	}
}
