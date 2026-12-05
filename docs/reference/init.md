# fort estate init — create an estate

```
fort estate init [estate.toml] [--forts <flake url>] [--nixpkgs <channel>] [--name <estate>] [--repo <git url>] [--admin <age1…> …] [--operator-key <"ssh-ed25519 … <device>"> …] [--known-hosts <line>] [--acme-email <mailbox>] [--mesh <cidr>] [--interface <name>] [--zone <name>] [--hub <role>=<fort>@<estate git url> … [--forge-name <name>]]
```

`init` renders, into the root of a git checkout, the files every other
verb assumes are there. It is the first verb an estate runs and the only
one that runs with no `estate.toml`. Like [`scaffold`](scaffold.md) it is a
pure render: no secrets, no network, nothing overwritten — a re-run keeps
every file that exists.

**Write `estate.toml` first.** The file is an input. Write it, then run
`fort estate init` in the checkout. With no file
argument, init reads the `estate.toml` at the root of the checkout when
it exists. The
verb reads the name, `[source]`, `[mesh]`, `[acme]`, the hubs and the
operator keys from the file. A flag beside the file overrides the value
of the file. `--forts` and `--nixpkgs` are not keys of `estate.toml`, so
they stay flags; both have a default (below).

**The bootstrap command.** The CLI comes from the framework's own flake,
and the floating tag `latest` names its newest release:

```sh
nix run github:streetfortress/forts/latest#fort -- estate init
```

The estate that command writes pins the release by its fixed tag, never
`latest` ([release.md](release.md), "The bump").

**The admin recipient.** With no `--admin`, init reads the first age key
of the file that sops reads: `$SOPS_AGE_KEY_FILE`, else
`~/.config/sops/age/keys.txt`. It prints the recipient it took. `--admin`
overrides the file. When there is no key file, `--admin` is required.

When the file is the `estate.toml` at the root of the checkout, init
keeps it as written and renders the rest around it. A file from another
place is a seed: init renders a new `estate.toml` from it.

## What it renders

The report that init prints lists the paths only, to fit a narrow terminal. The notes below are for this page. The files carry no commentary: [rendered-tree.md](rendered-tree.md) holds the reasons behind their shapes, and the lines the verbs read as anchors.

```
● estate.toml                     the estate: name and the operator keys (if given), then [source], [mesh] and
                                  [acme] (as given), then the hubs by role (if any)
● README.md                       the layout and the first fort
● AGENTS.md                       the agent's brief: the reference docs of the pinned tag, the verbs, the invariants, and
                                  "done" as `fort check --all --eval` green (forts#217)
● justfile                        the estate's own verbs, which are not the CLI: fetch-kubeconfig (one fort's
                                  read-only ops kubeconfig) and updatekeys (re-encrypt every sops file)
● .sops.yaml                      the flux rules: provisioning/, the shared infrastructure rule,
                                  the `# fort-managed` marker fort mint appends cluster recipients under
● nixos/.sops.yaml                the per-host rules: the catch-all with the admins; mint adds a block per fort above it
● nixos/flake.nix                 the estate flake: sfi/forts as inputs.forts, nixpkgs at the estate's channel with
                                  forts following it, sops-nix following forts, hosts auto-discovered under hosts/,
                                  an image package per host, fort re-exported
● nixos/certs/README.md           where the lab CA goes
● mesh/peers.json                 empty; mint adds the first peer
● provisioning/README.md          what secrets.yaml holds
● provisioning/pulumi/Pulumi.yaml the project file: `runtime: go`, `binary: fort-pulumi`
● flux/infrastructure/            the shared flux layer: controllers (gateway-api, traefik, cert-manager) + configs
● .gitea/workflows/checks.yaml    the gate: `nix run ./nixos#fort -- check --all` + a nix eval of every host; a layer's step lands after (layers.md). A github-forge estate gets `.github/workflows/checks.yaml` instead, without the closure-cache steps
● nixos/hosts, nixos/secrets, flux/apps, flux/clusters, provisioning/pulumi/state   (.gitkeep)
```

## What it cannot write

The estate's own, named in the report:

- `nixos/certs/ca-root.pem` — the estate's CA root, when it runs a private CA. `estate.nix` trusts the first file on every host of the estate where the file exists; an estate with no CA provides neither.
- `provisioning/secrets.yaml` — the fleet secrets (`provisioning/README.md` lists the keys).

## No observability opinion (#270)

The tree init renders watches nothing, by design. The hosts run a
node exporter on the mesh (`modules/metrics.nix`), but no Prometheus
scrapes it, no rule fires on a flux failure, and no Alertmanager
pages: that whole edge stack — prometheus-operator, its CRDs,
kube-state-metrics, the edge Prometheus and Alertmanager, the
monitors, the rules, the mesh NodePorts — is a monitoring layer's to
add, with one verb (`fort layer add …#monitoring`, [layers](layers.md)).
The rationale for the edge shape (a fort that pages when the mesh and
every hub is down, forts#53) is real, and it is the layer's.

An estate rendered before #270 carries the stack in
`flux/infrastructure/` and owns it: init wrote the tree once, and
nothing in an upgrade removes or breaks it. Such an estate installs
the monitoring layer when it wants the layer's shape, and deletes its
own copy in that PR.

## estate.toml

The loose keys (`name`, `operator_keys`) come before the first table:
TOML reads a loose key after a table header as that table's key
(forts#161).

```toml
name = "second-estate"
operator_keys = [            # the devices that hold `ops` on every fort of this estate
  "ssh-ed25519 AAAAC3Nza… macbook-air",
]

[source]                     # where the estate's tree comes from (forts#161)
repo = "ssh://git@gitea.zen.lofi:30022/sfi/second-estate"   # flux's source, auto-rebuild's pull
known_hosts = "[forge.example]:22 ssh-ed25519 AAAA…"   # the forge's SSH host key: every clone a fort makes pins it (fort estate init --known-hosts)
# forge = "gitea"            # the forge's kind; absent, the host of repo derives it (github.com: github)
# auth = "ssh"               # the clone route; absent, the scheme of repo derives it: ssh:// is ssh, https:// is none

[mesh]                       # the estate's WireGuard mesh (mesh.md)
cidr = "10.2.0.0/24"   # the subnet; fort check keeps every mesh address in it, and its prefix is what the interfaces render
interface = "wg-second"   # the mesh interface's name on every host; absent: wg0
zone = "second-estate.mesh"   # every host on the mesh is <host>.<zone> (mesh.md); absent: <name>.mesh

[acme]
email = "ops@example"   # set, the shared layer carries an ACME ClusterIssuer; absent, no public issuer
# directory = "https://acme-v02.api.letsencrypt.org/directory"   # absent: Let's Encrypt. A private directory
                             # (a step-ca) goes with the estate's CA file (nixos/certs/ca-root.pem)

[state]                      # where pulumi keeps the stacks (provision.md); absent: the file backend
backend = "s3"               # committed under provisioning/pulumi/state. "s3": a bucket. "local": a
bucket = "estate-state/second-estate"   # directory outside the git tree. The bucket, with a prefix per estate
endpoint = "https://us-east-1.linodeobjects.com"   # the S3 API endpoint, with its scheme; absent: AWS S3
region = "us-east-1"         # the bucket's region ("auto" on R2)

[hubs.forge]                  # the roles another fort serves this estate (hub.md)
estate = "ssh://git@gitea.zen.lofi:30022/sfi/infra"   # the estate that holds the hub, by its git URL
fort = "sfi-fort-zenbook"
name = "gitea.zen.lofi"       # the forge's one name on every mesh

[hubs.monitoring]            # a layer's role (layers.md): the core renders nothing for it
estate = "ssh://git@gitea.zen.lofi:30022/sfi/infra"   # this estate's own repo URL for an in-estate hub
fort = "central"
```

`scaffold` renders the FluxInstance source and `sfi.auto-rebuild.repoUrl`
from `[source] repo`. Two clone routes exist, and the scheme of `repo`
picks one (forts#167):

- **ssh** — `ssh://git@<forge>:<port>/<owner>/<name>`. Flux and the
  rebuild loop clone with the deploy key `fort mint` registers on the
  forge, and both pin the forge's SSH host key (`known_hosts`). The
  forge's token (`gitea-token`, `github-token`) is what mint and destroy
  need.
- **none** — `https://<forge>/<owner>/<name>`, the anonymous route: a
  public repo. Flux's source-controller, nix's flake fetcher and the
  rebuild loop's `git ls-remote` clone it with no credential, and TLS
  trust comes from the system roots (the estate's own CA under
  `nixos/certs` is additive, so a lab estate on this route still
  works). No deploy key is minted or registered, no forge token is
  read, no host key is pinned, the FluxInstance names no `pullSecret`,
  and `nixos-pull --from <ip>` is refused — an address in the forge's
  place fails the certificate check. `tests/public-estate` is that
  estate.

`auth` names the route explicitly when you want it written down; the
scheme and the route must agree (an `ssh://` repo with `auth = "none"`
and an `https://` repo with `auth = "ssh"` are both refused), and
`auth = "token"` names a route that does not exist. The hubs are roles
([hub.md](hub.md)): `--hub
<role>=<fort>@<estate git url>` once per role (the fort comes first
because the URL carries an `@` of its own, and the forge's name is
`--forge-name gitea.zen.lofi`). The forge is the one role the core
renders for. Any other role is a name a layer or the estate serves: the
core writes the table and nothing else, and the layer's init renders
what the role asks of each fort ([layers](layers.md)). The
`[[serves.<role>]]` tables of a hub's estate are a hand edit after init.

The forge's kind derives from the host of `repo` — github.com is
`github`, every other host is `gitea` — and `forge` overrides it
(forts#1). The kind picks the deploy-key API `fort mint` and `fort
destroy` speak and the token they read from `provisioning/secrets.yaml`
(`gitea-token`, `github-token`); `fort check --all` names both. A hosted
forge with a public name is the whole declaration: no `[hubs.forge]`, no
mesh pin, no lab CA — `tests/github-estate` is that estate. A
fort-hosted forge is `[hubs.forge]` ([hub.md](hub.md)).

`--forts` is the framework's flake URL the estate pins, at a release
tag: `github:streetfortress/forts/v0.1.0`, or
`git+https://<forge>/<owner>/forts?ref=refs/tags/v0.1.0` on a private
forge. With no flag, init reads the newest release off
`github.com/streetfortress/forts` with one `git ls-remote` — the
floating tag `latest` names the commit, and the `vX.Y.Z` tag at that
commit is what init writes — and prints the URL it took. That lookup is
the one network call init makes; `--forts` is the way around it, and the
error names the flag when the lookup fails.

`--nixpkgs` is the NixOS channel the estate's hosts build against: a
stable release (`26.11`) or `unstable`. The estate pins it in
`nixos/flake.nix` and the framework follows it, so the estate's own
Renovate moves nixpkgs and a forts bump never does
([release.md](release.md), "The channel"). The default is the current
stable, and a channel the release is not tested on is refused by name,
with the supported set in the message. An estate moves channels later by
an edit to `nixpkgs.url` and a lock refresh, staging first; a move from
`unstable` to the current stable can carry k3s *down*, which Kubernetes
does not support, so an estate on unstable waits for the next stable.

`--known-hosts` is the forge's SSH host key as one
known_hosts line (`ssh-keyscan -p <port> <forge>` prints it); the
framework ships none (forts#139), so on the ssh route a fort of an
estate that names none does not evaluate, and `fort check --all` says
so. On the anonymous route the key is unread: init asks for none, and
the gate reports "no host key to pin" (and warns if one is named
anyway). `--acme-email` makes
the shared layer carry an ACME ClusterIssuer for the estate's public
names; without it, no public issuer is rendered. The issuer speaks to
`[acme] directory`, Let's Encrypt's production directory when the estate
names none.

`[state]` picks the pulumi state backend (forts#248;
[provision.md](provision.md#the-state-backend)). An estate with no
`[state]` table commits its state under `provisioning/pulumi/state`, as
before. `backend = "s3"` names an S3-compatible bucket (`bucket`,
`region`, and `endpoint` for a store other than AWS S3); its credentials
are `state-access-key-id` and `state-secret-access-key` in
`provisioning/secrets.yaml`. `backend = "local"` keeps a file backend
under the user's config dir, outside the tree. A `bucket`, `endpoint`
or `region` on another backend is refused: nothing reads it.

`[hubs.forge]` buys the forge pin. `modules/lab-dns.nix` pins the forge's
one name on every mesh (`forge.streetfortress.cloud`) to the address `fort` has in
`mesh/peers.json`, in `/etc/hosts` and in the cluster DNS, on every fort
of the estate (forts#26; [mesh.md](mesh.md)). The name must sit under a
domain (forts#172). The address is written in
that entry and nowhere else. An estate that names no forge host gets no
pin, and `fort check --all` says so.

Adding a hub role after init is a hand edit of `estate.toml` for the
core, and the layer's own verbs for what the role renders
([layers](layers.md)); `flux/infrastructure` is the estate's once
rendered, and `cluster-vars.yaml` is never overwritten by scaffold (it
appends the `ESTATE_NAME` line and nothing else; [scaffold.md](scaffold.md)).

## Moving to another forge

A forge move edits the keys init wrote: `[source] repo` and
`known_hosts` in `estate.toml`, the FluxInstance URL and
`sfi.auto-rebuild.repoUrl` on every host (what scaffold rendered from
`[source] repo`), `[hubs.forge]` when the hub changes, and the
framework inputs in `nixos/flake.nix` when the framework lives on the
forge that moves. One edit, but not always one commit: the framework
inputs are the one thing nix fetches over https at build time, and the
build runs with the trust of the *running* generation — a root added to
`nixos/certs/ca-root.pem` reaches the host's trust store only when the
generation built from that tree activates. Everything else in the move
is read over ssh with the deploy key (the host key `known_hosts` pins)
or is a file in the tree.

So when the new forge's certificate chains to a root that is not yet in
`nixos/certs/ca-root.pem`, the move is two commits:

1. **The trust, and everything ssh.** The new root into
   `nixos/certs/ca-root.pem`, plus `[source] repo`, `known_hosts`, the
   FluxInstance URL and the rebuild URL. The framework inputs stay on
   the old forge — nothing in this commit fetches from the new forge
   over https, so the host builds it with its old roots, and activation
   installs the new trust.
2. **The inputs.** The framework inputs in `nixos/flake.nix` to the new
   forge, and `nix flake lock ./nixos`.

A one-commit move fails on the running generation's roots: nix reports
`unable to get local issuer certificate` against the new forge, and the
auto-rebuild gate records the attempted tip and does not retry it — the
host sits on the old generation saying "main unchanged" until the next
commit arrives (sfi/staging#17). An estate whose trust file already
carries the new forge's root moves in one commit (sfi/estate-hub#69).

## The operators

`ops` is the operator account of every fort: the ops verbs
([ops.md](ops.md)) are pinned to it, and `ops/console.nix` opens the
console door for it.
**The framework ships no operator key** (forts#81). `operator_keys` is
the one place a key enters an estate — one line per device, in
`authorized_keys` form, with the device as the key's comment — and
`modules/estate.nix` reads the list into
`sfi.ops.account.authorizedKeys`, which `modules/ops/account.nix`
puts in the account's `authorized_keys` and nothing else adds to.

The list was the framework's until forts#81, and that was a defect: a
NixOS list option merges across modules, so an estate that named its own
devices *added* them to SFI's seven. SFI held the operator account of
every fort this framework built, an estate for another team included,
unless that estate wrote `lib.mkForce` — and nothing asked it to. The
list is the estate's now, and the estate that holds a fort is the team
that operates it.

- `fort estate init --operator-key "ssh-ed25519 AAAA… macbook-air"`, once per
  device, writes the list; a later device is a hand edit of this file.
- A key with no comment names no device. `fort check --all` warns:
  vetting trims the list by device.
- **An estate that names none has forts that do not evaluate.** The
  assertion in `ops/account.nix` refuses a host whose operator account
  no device can reach — the ops verbs would be present and
  unreachable. `fort check --all` reports the same gap against
  `estate.toml`, before the eval.
- One fort that must carry a different set sets
  `sfi.ops.account.authorizedKeys` in its own host file, which
  *replaces* the estate's list for that host. `check` names the line: a
  device added to the estate does not reach that fort.

Who may OPERATE is this list. Who may DISPATCH — the agent accounts of a
dev fort — is the estate's dev role, with a list of its own: two
questions, two lists.

## After init

1. `git add -A`, then `nix flake lock ./nixos` — pin the framework. Nix
   refuses a flake with untracked files. `--override-input forts
   path:../forts` develops against a local checkout.
2. Provide the three files above and create `provisioning/secrets.yaml`.
3. `forts/<host>.toml` ([manifest.md](manifest.md)), then `fort scaffold`,
   `fort mint`, a PR, `fort image`, `fort provision`.
