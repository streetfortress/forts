package main

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// The canonical home of the framework, where `fort estate init` reads the
// latest release when no --forts is given: the public mirror, which is
// also the flake URL an estate pins (github:streetfortress/forts/vX.Y.Z).
// The forge is the source of truth; its ref-pusher carries main and the
// tags here (.github/workflows/release.yml says how).
const (
	canonicalFlake  = "github:streetfortress/forts"
	canonicalRemote = "https://github.com/streetfortress/forts.git"
	latestTag       = "latest"
)

// resolveLatest is the default of --forts: the flake URL of the newest
// release, read off the canonical remote with one `git ls-remote`. The
// floating tag `latest` names the release — `just tag` moves it — and the
// vX.Y.Z tag at the same commit is what init writes, because an estate
// pins a fixed tag and never the floating one (docs/reference/release.md,
// "The bump").
func resolveLatest() (string, error) {
	out, err := exec.Command("git", "ls-remote", "--tags", canonicalRemote).Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s: %w", canonicalRemote, err)
	}
	tag, err := latestRelease(string(out))
	if err != nil {
		return "", err
	}
	return canonicalFlake + "/" + tag, nil
}

// latestRelease reads `git ls-remote --tags` output and returns the release
// tag the floating tag `latest` points at. An annotated tag lists twice,
// the tag object and its peeled commit (`^{}`); the commit is what two
// tags share, so the peeled line wins when there is one. Two release tags
// at the same commit (a re-tag that never happens, docs/release.md) give
// the highest.
func latestRelease(lsRemote string) (string, error) {
	at := map[string]string{} // tag → commit
	for _, line := range strings.Split(lsRemote, "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		name, ok := strings.CutPrefix(ref, "refs/tags/")
		if !ok {
			continue
		}
		if peeled, ok := strings.CutSuffix(name, "^{}"); ok {
			at[peeled] = sha
			continue
		}
		if _, seen := at[name]; !seen {
			at[name] = sha
		}
	}
	latest, ok := at[latestTag]
	if !ok {
		return "", fmt.Errorf("%s names no %q tag — pass --forts <flake url>", canonicalRemote, latestTag)
	}
	var candidates []string
	for tag, sha := range at {
		if sha == latest && releaseTag.MatchString(tag) {
			candidates = append(candidates, tag)
		}
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("%s: %q is at %.7s, and no vX.Y.Z tag names that commit — pass --forts <flake url>", canonicalRemote, latestTag, latest)
	}
	sort.Slice(candidates, func(i, j int) bool { return semverLess(candidates[j], candidates[i]) })
	return candidates[0], nil
}

// semverLess orders two vX.Y.Z tags.
func semverLess(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < 3 && i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x < y
		}
	}
	return false
}
