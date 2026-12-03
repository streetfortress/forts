# Releases — what a tag promises an estate

A release of sfi/forts is **the flake at a tag**: `v0.0.1` is one commit,
and that commit is the modules, the `fort` CLI, the init templates and
the lock they were tested with, together. There is no version anywhere
else — no file to bump, no per-component number (the rule is lockstep
artifact versioning: one repo, one product, one tag). An estate reaches
a release through its lock: `nixos/flake.nix` names the tag,

```nix
forts.url = "git+https://forge.example/sfi/forts?ref=refs/tags/v0.0.1";
nixpkgs.follows = "forts/nixpkgs";
sops-nix.follows = "forts/sops-nix";
```

and `nixos/flake.lock` records the commit it resolved to. Everything
below is about what an estate may rely on when that line moves from one
tag to the next, and what it has to do by hand.

The tags `v0.0.1`–`v0.0.14` (2026-10-14 to 2026-11-26) are pre-releases
on gitea so that a bump had a name while `main` pinned `nixos-unstable`.
There is no `v0.1`: the semver plan is abandoned (#220). A release line
is named after the NixOS stable release it pins — the model Clan
(clan.lol) uses — and the first line is **26.11**, cut as `v26.11.0`
in December 2026, after NixOS 26.11 shipped. For the time being the
framework follows the latest NixOS release and cuts a new line only
when the situation requires it.

## The contract

A release promises the interface an estate reaches through its lock.
Every change to one of these surfaces is named in the release note:

- **The modules:** the names under `nixosModules.*` and their options.
  `nixosModules.production` dissolving into `hardened` + `ops-deployer`
  (#154) is the shape of a contract change, and so is the rename of the
  operator account from `deployer` to `ops` (#253): the module is
  `ops-account`, the option is `sfi.ops.account.authorizedKeys`, the
  sops key is `ops-password-hash`, and the home directory moves from
  `/home/deployer` to `/home/ops`. Nothing persistent lives there.
- **The CLI:** the verbs, their flags, and the rules `fort check`
  enforces. A new rule is a contract change — it is what turns a gap
  into a finding (below).
- **The schemas:** `estate.toml`, `forts/<name>.toml`, and what a
  chart's `forts.contract.yaml` and an app dir's `forts.inventory.yaml` may say.
- **The channel:** the nixpkgs branch the framework pins (below).

Outside the promise: the rendered files. An estate owns them from the
commit `fort estate init` or `fort scaffold` wrote them (next section).

A tag is `v<line>.<patch>`: `v26.11.0` is the first release of the
26.11 line, `v26.11.1` the first patch on it. A **patch** changes no
surface above, and an estate may take it blind. A **line switch**
(`v26.11.x` → `v27.05.0`) is the only place a breaking change may land —
and it always moves the channel; the release note says what changed,
and the bump PR's gate says where (below).

## Two kinds of tag

**A patch tag: the lock moved, the contract did not.** Renovate on
sfi/forts bumps `flake.lock` — nixpkgs, sops-nix — CI passes (the module
outputs evaluate, an init estate evaluates against the checkout, the
host tests run), and a tag follows. Nothing in the modules, the CLI or the templates changed, and
the release note is the input diff. An estate's bump PR for a patch tag
carries no hand edit; its gate passing is the whole review, and an
estate may let Renovate merge it.

**A line switch: the channel moved, and a contract surface may have.**
A person cuts it, on NixOS's cadence (May and November). The release
note lists the hand edits, by surface, and what `fort check` will say
about each one before the edit is made — the two halves of "a
structural fix" below.

One maintainer supports **one line at a time**, plus the overlap window
NixOS itself keeps (about one month after a release, until the old
channel's end of life). In that window a critical fix for the old line
may get one more patch tag, cut from a short-lived branch off its last
tag; outside it there are no parallel lines, no backports, and the fix
is the bump.

Tags are immutable: a broken release gets the next number, never a
re-tag. Small and often: a tag's suspect surface is everything in it.

## The channel: nixpkgs follows forts

An estate's hosts build against the framework's nixpkgs — the template
sets `nixpkgs.follows = "forts/nixpkgs"`, so one nixpkgs serves the
modules and the hosts, and a fort builds against what the framework was
tested on. The consequence is the one to design for: **the OS lifecycle
of a fort is the forts pin.** An estate cannot take a package update
without a forts bump, and every forts bump carries one. The framework is
the distro channel for a fort, and that is a promise the framework has
to keep — the patch-tag cadence above is how. A security fix in nixpkgs
reaches an estate exactly as fast as the next patch tag.

The branch is the line's NixOS stable release: every tag of the 26.11
line pins `nixos-26.11`, and the line switch is the commit that moves
`flake.nix` to the next branch. (The `v0.0.x` pre-releases pinned
`nixos-unstable`.) The channel is a contract surface: only a line
switch moves it, and the release note names the move.

The first line is 26.11, not 26.05, on purpose. In October 2026 the
unstable pin already carried k3s 1.36 and nixos-26.05 carries 1.35 — a
switch would have downgraded k3s on live forts, and Kubernetes does not
support a minor-version downgrade. 26.05 also reaches end of life
2026-12-31. The first stable line is the first one the unstable pin can
roll into without a downgrade.

The escape hatch, for an estate that must move nixpkgs on its own clock:
drop the `follows` line and pin `nixpkgs.url` directly. The modules
evaluate against whatever nixpkgs the host has, so this works, with one
caveat the estate takes on: the framework tests against its own pin
only, and a module may use an option the estate's nixpkgs does not have
yet. `fort check` does not look at the lock's shape; the release note
is where a nixpkgs floor would be named.

## Templates are bootstrap only

`fort estate init` and `fort scaffold` render a file once. From that commit the
estate owns it: no verb rewrites it, `fort check` compares the tree
against the manifests and the contracts and never against the
templates, and a template change reaches the next estate, not an
existing one. `docs/README.md` says "you refine in place" for a reason.

So a template is a starting point and the version pins in one — the
chart versions under `flux/infrastructure/` — are stale the day the
estate's own Renovate first runs, which is the intended handoff (#126,
#112). There are no managed markers and no `fort migrate` (#90): a
file the framework rewrote would be a file the estate could not refine.

## A structural fix takes one of two paths

A release that needs something from a file the estate owns — a new key
in `estate.toml`, a renamed import in a host file, a manager in
`renovate.json` — reaches the estate one of two ways, and the release
note says which:

1. **The release note says "edit X by hand."** For a change `fort
   check` cannot see: a rename a host file must follow, a module that
   left for a layer.
2. **`fort check` gets a rule that names the gap.** The rule checks a
   property of the tree — "`estate.toml` names no `operator_keys`",
   "no `.pem` under `nixos/certs/` that `estate.nix` reads" — never a
   diff against a template, so it is satisfiable and clears when the
   estate fixes it, and the fix is in the message. The rule's level
   follows the consequence, not the origin: an **error** when the fort
   would not evaluate or would silently lose a property (the CA rename
   of #150, where a stale file name emptied the trust store and nothing
   said so); a **warning** for a recommendation the estate may decline.

The evidence pass for this is the first bump (sfi/staging#14, `v0.0.1`,
23 commits): five hand edits, three of them surfaced by `fort check
--all` with the fix in the message, one that failed only at nix eval
with the attribute's name, and one — the CA file — that failed silently.
That last one is the rule this page asks for and `fort check` does not
have yet.

## The bump: how an estate adopts a release

The estate's gate runs the CLI at the pin — `nix run ./nixos#fort --
check --all`, in the workflow `fort estate init` rendered — so a bump PR runs
the **new** release's `fort check` over the estate before anyone reads
it. The rules that release added fire first there. That is the whole
mechanism: the migration a release needs from an estate is what its
check says in the bump PR, plus whatever the release note lists under
path 1.

```
# in the estate
sed -i 's|refs/tags/v26.11.0|refs/tags/v26.11.1|' nixos/flake.nix
nix flake lock ./nixos          # the lock follows the ref: forts, and nixpkgs + sops-nix through it
git checkout -b forts-v26.11.1 && git commit -am 'Pin sfi/forts v26.11.1' && git push
# open the PR; read the gate; make the edits it names and the release note lists
```

Renovate can open that PR (#126): with a tag in `forts.url` the lock does
not move on `nix flake update`, so the bump is an edit to `flake.nix` —
a regex manager over the ref with the git-tags datasource — followed by
a lock refresh. The same PR carries the nixpkgs move, by construction.

`fort --version` says where an estate stands. The binary knows the
commit it was built from (the flake stamps it; a flake's `self` has no
tag to stamp), and the estate's lock knows the tag, so inside an estate
the verb joins the two:

```
$ fort --version
⛫ fort v0.0.1 at eef09bc
```

and, when the binary is not the pin's build, names the binary's rev and
the pin on separate lines — a checkout, an
`--override-input`, a profile installed from another estate's lock:

```
$ fort --version
⛫ fort 3668784 (this binary)
  the estate pins v0.0.10 at f5bc145
  this binary is not the pin's build — …
```

On
an estate whose `forts.url` names a branch it says so: a branch is not a
release, and such an estate has no release note to read.

## The rollout: the estate takes a tag at once

A merged bump PR is the rollout. Every fort of the estate runs the pull
loop (`sfi.auto-rebuild`, `modules/auto-rebuild.nix`): a minutely timer
reads main's tip, and when a commit touched a tree the host closure
reads — `nixos/`, `mesh/`, `flux/clusters/` — the fort evaluates its own
host and switches. A lock bump always does. So the whole estate is on
the new tag within minutes of the merge, and no fort is told to update:
each one reads main and gets there on its own. That is a feature, not a
gap. A fleet whose members drift apart is the incident the loop was
built against (a hub whose running peer set silently fell behind its
`peers.json`), and "which forts have taken the bump" has one answer:
all of them, or the alert names the one that did not.

The first line switch, `v26.11.0` on sfi/staging (2026-12-03), is the
shape of it: two forts, the merge at 23:36:42 UTC, the first gate fired
27 seconds later, and both forts had switched by 23:41:19. The three
and a half minutes in between were the fetch of eight weeks of nixpkgs,
not the switch. The timer's 15-second jitter spreads the forge's
ls-remotes; against a fetch that long it stages nothing.

What holds the blast radius is not ordering but the switch itself and
the way back:

- **A failed switch is not a rollout.** `nixos-rebuild switch` is
  atomic: a fort whose eval or activation fails stays on its old
  generation, the unit fails, and a monitoring hub's
  `NixosUpgradeFailed` alert fires once. The gate records the attempt,
  so a failing commit gets one try per fort, not a crash loop; the next
  merge, or `sudo nixos-pull`, retries.
- **The way back is a generation, chosen offline.** `sudo nixos-rollback
  <generation>` switches a fort to a prior generation and pins the loop
  there; the pin is a metric, and a forgotten one nags after six hours
  ([ops.md](../ops.md), "Rolling back a change in `nixos/`"). That is
  the hold the framework offers — a runtime lever on one fort, visible,
  deliberate — and it is the only one.
- **A kernel waits for a reboot.** The loop never reboots a fort. A tag
  that carries a new kernel is on disk and not running until someone
  reboots the fort, by hand or by re-provision; `uname -r` and the
  closure's kernel differ until then, on every fort alike.

**The staged rollout is between estates, not inside one.** A forts tag
reaches an estate through its bump PR, and nothing makes two estates
bump at once. The staging estate takes a tag first — its forts are
disposable, and the tag is on them within minutes — and a prod estate's
bump PR follows once staging has run it. Two estates is the sanity
check, and it costs nothing: it is what the staging estate is for. The
fort that hosts an estate's forge is the one a bad bump hurts most — a
hub that cannot serve main cannot serve its own fix, and the way back
is the console and `nixos-rollback` — and that fort sits in an estate
of its own, whose bump the staging estate has already rehearsed.

**Inside an estate there are no rings, no per-fort hold, no canary pin
— on purpose** (#221 weighed them). A per-fort lock on nixpkgs breaks
the contract above: one nixpkgs serves the estate. A standing per-fort
opt-out is the drift incident with a flag on it. Rings — a fort that
applies a tip only after it has been main's tip for a window — are the
one of the three that fits the loop: the gate runs per fort and keeps
state, so a delay ring is a timestamp in the gate and a `ring` key in
the fort's manifest, and no fort would need to ask another how it
fared. It is not built. The estates to date have one or two forts, and
a ring there stages nothing the staging estate has not already staged.
An estate that grows to where it wants one asks in that issue; the
shape is recorded here so that the ask is a small one.

## What this leaves out, on purpose

- **A fort version in the manifest** (#90, #135 point 5). The bump PR
  already shows the distance — Renovate's PR names the tags, the gate
  names the gaps — so a recorded version would be a second place for a
  fact the lock holds.
- **Managed markers and `fort migrate`** (#90). See "bootstrap only".
- **Rollout rings, a per-fort hold, a canary pin** (#221). See "The
  rollout": the staged rollout is between estates, and the hold is
  `nixos-rollback`'s pin.
- **A compatibility matrix.** Lockstep makes the tag the statement:
  the modules, the CLI and the templates at one tag were tested together,
  and that is all a tag claims.
