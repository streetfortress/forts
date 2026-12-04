#!/usr/bin/env bash
# The channel matrix (docs/reference/release.md, "The channel"): the fixture
# hosts evaluate against every nixpkgs channel cmd/fort/channels names. An
# estate pins its own nixpkgs and forts follows it, so the set in that file
# is the promise a release makes about where its modules evaluate, and
# this script is how the promise is kept. The first channel is the pin of
# flake.nix: the module-eval step covers it, and this script checks that
# the two agree. Every other channel is evaluated at its branch tip with
# --override-input nixpkgs — the tip, because that is what an estate on
# the channel locks today.
#
#   tests/eval-channels.sh
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
channels=()
while IFS= read -r line; do
  [[ -z "$line" || "$line" == \#* ]] && continue
  channels+=("$line")
done < "$repo/cmd/fort/channels"
ref() { if [[ $1 == unstable ]]; then echo nixos-unstable; else echo "nixos-$1"; fi; }

pinned=$(ref "${channels[0]}")
grep -q "nixpkgs.url = \"github:NixOS/nixpkgs/$pinned\";" "$repo/flake.nix" \
  || { echo "error: flake.nix does not pin $pinned, the first channel of cmd/fort/channels" >&2; exit 1; }

hosts=(plain-fort plain-cloud-fort linked-fort admin-fort admin-open-fort cloud-fort public-fort)
for ch in "${channels[@]:1}"; do
  r=$(ref "$ch")
  echo "== $r"
  for h in "${hosts[@]}"; do
    printf '%s: ' "$h"
    nix eval --raw "$repo#nixosConfigurations.$h.config.system.build.toplevel.drvPath" --override-input nixpkgs "github:NixOS/nixpkgs/$r"
    echo
  done
done
echo "ok: the fixture hosts evaluate against ${channels[*]}"
