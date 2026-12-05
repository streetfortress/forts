# The rendered tree — why the files init, scaffold and add write are shaped as they are

`fort estate init`, `fort scaffold` and `fort add` render configuration,
not prose: the files carry no commentary, and the estate owns them from
the first commit. This page
holds the reasons behind the shapes, so a reader of a bare file can find
the why here. What each file *is* and where it sits is the render list in
[init.md](init.md), "What it renders"; the keys of `estate.toml` are
there too.

## Lines the verbs read

A few lines in the rendered files are anchors, not decoration. The verbs
find their place by them, so an edit that removes one breaks the verb.

| File | Anchor | Who reads it |
| --- | --- | --- |
| `.sops.yaml` | `# fort-managed: one recipient per cluster`, at the foot of the shared `flux/infrastructure` rule | `fort mint` adds a `# cluster: <host>` recipient line under every such marker, `fort dismantle` removes it, and both run `sops updatekeys` on the files the marked rules cover. A layer that commits a fleet-wide sops file brings a marked rule of its own ([layers.md](layers.md), 6). |
| `.sops.yaml`, `nixos/.sops.yaml` | `# BEGIN fort sops rule: <host>` … `# END fort sops rule: <host>` | Written by `fort mint`, removed by `fort dismantle`. The admin set of a new host is the intersection of the recipients every existing block shares, so adding or removing an admin is a hand edit of every rule, and new hosts follow. |
| `nixos/flake.nix` | the `inputs = {` set and the `layers = sys: {` set | `fort layer add` appends a layer's input and its `fort-<role>` export inside them; `fort layer remove` drops the lines. A flake without the `layers` set refuses `fort layer add`. |
| `.gitea/workflows/checks.yaml`, `.github/workflows/checks.yaml` | the step named `The gate (fort check --all --eval)` | `fort layer add` places the layer's own gate step right after it. |
| `flux/infrastructure/controllers/gateway-api/kustomization.yaml` | `# Current version: vX.Y.Z` | The framework's renovate config reads this line to propose a Gateway API bump; `TestGatewayAPIBundlePin` keeps it equal to the bundle-version stamp in `crds.yaml`. The estate never edits it: a bump arrives with the framework. |

`estate.toml` keeps its loose keys (`name`, `operator_keys`) above the
first table: TOML reads a loose key after a `[table]` header as that
table's key (forts#161). The commented-out tables are the optional ones,
shown so their shape is at hand; uncomment what the estate uses.

## The gate

The workflow runs `nix run ./nixos#fort -- check --all --eval` on every
push: tree ↔ manifests, kustomize builds, strict envsubst, the mesh and
the links, then a module-system eval of every host that has a manifest.
The CLI is the one the estate pins, so the gate and the operator run the
same binary.

Two red-X states are deliberate: a staged-but-unseeded app tree (a sops
file the kustomization lists but `fort seed` has not written fails
kustomize), and a staged-but-unprovisioned host (a missing mesh peer fails
nix eval). Such a PR goes green when `fort seed` and `fort mint` land the
◆ files.

**The closure cache (Forgejo/Gitea rendering only, forts#75).** act_runner
starts a fresh job container per run, so nothing in `/nix` survives. The
workflow keeps one `actions/cache` entry that holds a Nix *binary cache*
directory — narinfo and nar files, ordinary files a tar can carry — never
the store itself. `NIX_CONFIG` names that directory as a substituter at
priority 10 (cache.nixos.org is 40), with `trusted=true` so the unsigned
narinfo that `nix copy` writes is accepted; the entry is private to the
repository. The cache key is the hash of `nixos/flake.lock`; a moved pin
restores the previous entry (`restore-keys`) and fetches the delta. The
`mkdir` step exists because nix refuses a `file://` substituter whose
directory is absent. The refill step runs only on a miss, rewrites the
directory from the store, and skips `.drv` paths: they were 4526 of 5428
paths in the first entry for 9 MB of 625 MB, and the copy, the tar and the
restore each pay per path. GitHub's runners reach cache.nixos.org
directly, so the `.github` rendering has none of this.

## The sops configs

Two configs hold the rules. `nixos/.sops.yaml` covers `nixos/secrets/*.yaml`:
the catch-all rule with the admins, and above it one `BEGIN/END` block per
fort, encrypted to the admins and the fort's own age identity (derived
from its ssh host key). The root `.sops.yaml` covers everything else:
`provisioning/`, and `flux/infrastructure/` with `encrypted_regex`
limited to `data` and `stringData` so a Secret's metadata stays readable
by kustomize. `fort mint` adds a path-scoped rule per cluster, so a
cluster's key decrypts only its own secrets.

`just updatekeys` applies a rule change to the files: an edit to a rule
changes nothing on disk until `sops updatekeys` runs. It finds every file
by its `sops:` metadata block, not by name, and skips a directory that
carries a `.sops.yaml` of its own, with a note — that file's recipient is
another cluster's (the identity requests of an s3 hub), so nobody here can
decrypt it and the fort that owns the recipient mints it again. Run
updatekeys with a key that decrypts every file *today*, never with the key
you are adding.

## The estate flake

Hosts are self-describing: `nixos/hosts/<name>/default.nix` (rendered by
`fort scaffold`) imports the framework modules it is made of, its
`secrets.nix` and a runtime module, and the flake discovers every
directory under `hosts/`, so a new host needs no edit to the flake. The
estate pins `nixpkgs` and the framework follows it, so one nixpkgs serves
the modules and the hosts ([release.md](release.md), "The channel");
`sops-nix` follows the framework's pin. `nix flake update forts` moves the
framework; `--override-input forts path:../forts` develops against a
checkout. One image package per host, `./nixos#<host>-qcow`, `-linode` or
`-baremetal`, is chosen by the host's own `sfi.platform`; `fort image`
builds it. The `layers` set exports a `fort-<role>` binary per installed
layer at the layer's own pin, so `just fort <role> <verb>` and the gate
run the same binary ([layers.md](layers.md)).

## The justfile

`just fort <verb>` evaluates the estate flake for every `fort*` package
and runs the CLI from there, so the CLI always matches `nixos/flake.lock`.
`just fetch-kubeconfig <host>` copies `/var/lib/sfi/kubeconfig-ro` from a
fort to `~/.kube/<host>.config`: the read-only ops identity below, with
the mesh address as the server URL so the same bytes work on the host and
over the VPN. The file is keyed by host, and so is every name inside it:
kubectl merges the files on `KUBECONFIG` by key name and the first file
wins, so one fort's token must never answer for another. The address, the
account and the host key come from `mesh/ssh_config` and
`mesh/known_hosts`, which `fort ssh-config` renders ([ssh-config.md](ssh-config.md)).

## Pulumi.yaml

One project, `forts`, with micro-stacks: the stack name is the manifest's
host. The project name is baked into every resource URN, so it was settled
before any real state existed and a rename is state surgery. The program
is the framework's `fort-pulumi`, built beside `fort`; `fort provision`
puts its own directory on `PATH` before it execs pulumi, so the pair match.
`Pulumi.<host>.yaml` beside it is a stack's config and `state/` the
committed `file://` backend unless `estate.toml` names a `[state]` backend
([provision.md](provision.md), "The state backend"). The stock CLI is the
escape hatch: `pulumi preview -s <host> --diff` from that directory, with
`PULUMI_BACKEND_URL=file://$PWD/state`.

## The host file

`fort scaffold` renders `nixos/hosts/<host>/default.nix` once, from the
manifest, and never overwrites it: the manifest seeds the host, and the
estate refines it there ([scaffold.md](scaffold.md)). Three shapes share
one body; the provider table picks the runtime import and the cluster
table picks the role imports.

**The runtime import** declares `sfi.platform`, which is how the flake
knows which image to build: `runtime-linode` (upstream's
`linode-config.nix`: root filesystem, GRUB with the LISH serial console,
eth0 DHCP, swap on `/dev/sdb`; `<host>-linode`), `runtime-qemu` (virtio
guest profile, root by label, grub on `/dev/vda`, serial console;
`<host>-qcow`) or `runtime-baremetal` (all-hardware initrd, root and ESP
by label, systemd-boot on the ESP's fallback path; `<host>-baremetal`,
written to the disk from a live ISO, [baremetal.md](baremetal.md)). No
hand-written `hardware.nix`: the image boots the machine, not a
description of it.

**The role imports.** Every fort imports `hardened` (SSH answers on the
mesh address only, no personal account, no home stack, no wheel; the one
login is `ops`), `ops-account` (the operator account with the ops verbs;
its keys are the estate's `operator_keys`, not the framework's), `shell`
and `ops-console` (the operator defaults, [scaffold.md](scaffold.md)),
`wireguard` (the mesh member) and `auto-rebuild` (the pull loop: a
minutely gate on `main` that rebuilds when the closure inputs changed;
`sudo nixos-pull` runs it now). A cluster fort adds `k3s-server` and
`flux-bootstrap`, the day-0 flux whose keys `fort mint` seeds into the
host's sops file: `flux-sops-age-key`, and `flux-git-deploy-key` on the
ssh route (the anonymous route clones a public repo over https and needs
none). A plain fort has no role module, so its import list *is* its role
(forts#60): `estate`, `wireguard`, `metrics` (node-exporter on 9100) and
`lab-dns` (the forge's name pin, and the LAN zone's forward on a lab
fort; a cloud fort pins the name and forwards nothing). A host with a
`[links.<name>]` table imports `links` and carries one `sfi.links.<name>`
block per table ([links.md](links.md)); `fort link add` appends both to
an existing file.

**The lines.** `sfi.estate.root = ../../..` is the estate this host is
declared in: the framework's modules read `mesh/peers.json`, the flux
tree, `nixos/.sops.yaml` and the CA file under it. `sfi.ops.admin.enable
= false` is the break-glass, off (forts#195): `true` gives `ops` `sudo -i`
(and cluster-admin kubectl on a cluster fort) behind the admin-key
challenge ([ops.md](ops.md), "Escalating to Admin"). The console door is
`sfi.ops.console.enable`: the getty reads `ops-password-hash` from the
host's sops file and sshd still refuses the password; `fort
console-password <host> --show` reads the passphrase, `--rotate` replaces
it. `sfi.auto-rebuild.repoUrl` is the estate's own `[source] repo`: what
the gate watches and the rebuild clones. `sfi.k3s.auditLog.enable`
renders when the manifest sets `[cluster] audit_logging` (forts#626): the
API server writes an audit log under `/var/log/kube-audit`, the record a
bounded admin window needs, at the cost of disk. `sfi.k3s.datastore` is
the manifest's `[cluster] datastore`: sqlite by default, since a single
node buys nothing from etcd and k3s with embedded etcd was a third of a
4 GB node (forts#163/#164); sqlite migrates to etcd in place if an HA
join ever happens, and the reverse does not.

**The cloud lines.** Upstream's `linode-config.nix` sets `PermitRootLogin
= "prohibit-password"` at normal priority and collides with the
framework's `no`, so the host forces `no`: root never logs in, Lish is
the break-glass. `services.resolved.enable`: a cloud host has no LAN, and
the names it needs — the hosts of its mesh and the forge's pin — are in
`/etc/hosts` and coredns-custom from `mesh-dns.nix` and `lab-dns.nix`;
public names never ride the tunnel.

**The LAN block** (lab and baremetal shapes): a static address from the
provider table's `ip`, with `lan_prefix`, `lan_gateway` and `lan_dns`
derived or set ([scaffold.md](scaffold.md)). A `[baremetal] mac` turns
the `en*` name match into a MAC match: a NIC behind a dock or a USB port
is named for where it is plugged in, and `en*` would also claim a second
adapter.

**zram swap** (forts#163): a swapless 4 GB node hits page-cache thrash as
a cliff — memory PSI full-stalls while the kernel re-reads evicted program
text, and kubelet never sees MemoryPressure. Compressed swap in RAM makes
the degradation gradual and observable. `vm.swappiness = 180` swaps
aggressively since swap is now cheaper than a disk round-trip, and
`vm.page-cluster = 0` skips readahead, which buys nothing on zram. On
Linode, upstream also mounts `/dev/sdb` as disk swap; zram's higher
priority wins while it has room and the disk tier catches overflow. The
lab shapes have no disk tier.

**secrets.nix** points sops-nix at `secrets/<host>.yaml` and decrypts
with the age key derived from the host's SSH ed25519 host key. `fort
mint` mints that key, and the initrd places it before activation: from
the Linode Metadata channel (forts#606) or the NoCloud cidata volume
(forts#657); the baremetal image carries no key, and its channel is
forts#658. Secrets are split per host, so a host declares only the keys
it carries and no declared-but-absent secret fails the activation. The
file declares `wireguard-private-key`; `k3s-server` declares `k3s-token`
and `ops-console` declares `ops-password-hash` on their own.

## The cluster's flux tree

`flux/clusters/<host>/` is the FluxInstance's sync path. `flux-operator`
manages the Flux distribution itself: the `flux-bootstrap` module installs
it on day 0 with `helm install`, and the HelmRelease adopts it (same
release name and namespace) so upgrades flow through renovate.
`cluster-vars.yaml` is the per-cluster identity the shared layer
substitutes with `postBuild.substituteFrom`: `CLUSTER_NAME` and
`ESTATE_NAME`, the two labels every metric and log line leaves the fort
with ([scaffold.md](scaffold.md), "The two identity labels"), and
`MESH_IP`, which must match `mesh/peers.json`. A layer that pushes
somewhere adds the variable its wiring reads beside them.
`infrastructure.yaml` is the flux-standard two-layer split: controllers
first (CRDs and helm releases), then configs (the CRs whose kinds those
controllers define). The configs Kustomization keeps the pre-split name
`infrastructure`, so the live object is never deleted and the apps'
`dependsOn` still holds.

`flux/apps/<host>/kustomization.yaml` lists `sops-canary.yaml` before
the file exists: `fort mint` writes it, encrypted to the cluster's fresh
age key, and until then `kustomize build` fails, which is the pre-merge
guard. `fort add` and a layer's verb append the workloads below it. The
gateway battery beside it is one `Gateway edge` in `traefik` with the
http listener alone, where the ACME http01 challenge routes attach, and
the catch-all `http→https` 301 in its own file so the battery stays
new-files-only; a challenge route attaches with an exact path match and
takes precedence over the catch-all. Each service's https listener
arrives as a JSON6902 patch beside the Gateway (`listener-<app>.yaml`)
plus its Certificate, appended by `fort add` ([add.md](add.md)) or by a
layer's scaffold. The name and namespace are uniform across clusters, so
route manifests stay portable.

## The app dir

`fort add` renders `flux/apps/<host>/<app>/` from the chart's own
`forts.contract.yaml` ([add.md](add.md) has the report and the shapes;
[contracts.md](contracts.md) the contract). The lines whose reason is
not the contract's:

- **`forts.inventory.yaml`** is non-secret: it names every key of the
  app's Secret and the source each value comes from, and `fort seed`
  executes it ([inventory.md](inventory.md)). The key set is the
  contract's `secret.keys`. An `external` key stays absent from the
  Secret until a person points it at a source the seeder can read, or
  sets it with `fort seed <host> <app> --set KEY`. A `template` key
  composes a provider output; the layer that renders the provider
  rewrites it to a sops ref, and `fort seed` waits for that.
- **`kustomization.yaml`** lists `secrets.sops.yaml` before the file
  exists, so `kustomize build` fails until `fort seed` writes it — the
  pre-merge guard. On an estate with a CA it carries a plain
  `secretGenerator` with `disableNameSuffixHash` for the local copy of
  `nixos/certs/ca-root.pem` (kustomize's build-root restriction forbids
  reaching the original): a public cert, so no sops. `repository.yaml`
  names it as `certSecretRef`, because source-controller pods do not
  inherit the node's trust in the estate's CA the way containerd image
  pulls do.
- **`repository.yaml`** pins the chart as a single-chart OCI artifact.
  A plain pin is `ref.tag`, which renovate's flux manager tracks. A PR
  or main pin ([add.md](add.md), "Following a PR", "Following main") is
  a `semver` range with a `semverFilter` on the `0.0.0-pr.<n>.` or
  `0.0.0-main.` prereleases the chart's preview workflow publishes, at a
  10-minute interval; the OCIRepository status records the exact
  revision running, and renovate never sees a `0.0.0-` prerelease.
- **`release.yaml`** retries install and upgrade forever (`-1`): the
  first install races its providers, a preview pin races its images,
  and a release must never park failed waiting for an operator. A chart
  that `requires` a platform service waits on the layer that renders it.
- **`monitoring.yaml`** is a PodMonitor the edge Prometheus of a
  monitoring layer scrapes (`podMonitorSelector {}`). Alert rules are
  the fort's policy, not a chart fact, so none is rendered.
- **`gateway/certificate-<app>.yaml`** is gated on DNS: until the
  hostname resolves to this fort where the ACME server looks,
  cert-manager retries harmlessly and the listener serves its
  self-signed placeholder. **`gateway/listener-<app>.yaml`** is a
  JSON6902 `add` to `/spec/listeners/-`, since kustomize has no merge
  key for a CRD's listener list; it is the one exception to "new files
  only", and `gateway.yaml` itself is never edited.

## The shared flux layer

`flux/infrastructure/` is what every cluster applies: three controllers
and the cluster-wide configs. The edge is Gateway API only — no Ingress.

**gateway-api.** The Gateway API CRDs are vendored (`crds.yaml`, the
unmodified `standard-install.yaml` of the upstream release) because the
traefik chart stopped shipping them (v38+). Flux applies the file on every
reconcile, so the file in the tree *is* the schema on every fort; the
thing that ages is the pin, and the framework moves it (above).

**traefik.** A DaemonSet with hostPorts 80/443. The Gateway itself is
per-cluster, in `flux/apps/<cluster>/gateway/`, because its hostname
listeners grow one service at a time, so the chart's own Gateway is off.
The Service is `ClusterIP`: hostPort handles external access, and a
`LoadBalancer` would summon k3s's klipper svclb, which grabs node ports
80/443 first. The update strategy is `maxUnavailable: 1, maxSurge: 0`: the
chart default (0/1) deadlocks a hostPort DaemonSet on a single node, since
the surge pod can never schedule while the old pod holds the ports;
kill-then-create costs seconds of edge downtime per upgrade, accepted.

`install.crds` and `upgrade.crds` are `CreateReplace` (sfi/forts#116). The
chart ships its CRDs in `crds/`, which helm installs once and never
touches; flux's defaults (`Create` on install, `Skip` on upgrade) leave a
fort with the schema of the chart version that built it. `CreateReplace`
applies every CRD on every upgrade and never deletes one. Traefik is the
one chart here that needs this: cert-manager renders its CRDs as
templates. The test for another chart is `helm template` with and without
`--include-crds`; a larger second count means the chart needs the two
keys.

The websecure entrypoint carries one middleware, `traefik-compress`,
shipped through the chart's `extraObjects` so the reference and the
object land in one release — a reference to a missing middleware
disables every router on the entrypoint. An entrypoint middleware applies
to every router whatever provider made it, so Gateway API routes need no
per-app Middleware (forts#226). gzip only: traefik 3's default set adds
brotli and zstd, and the validated CPU trade (2 vCPU nodes at 90% on the
knee) was gzip's. Text types only, so a hub's edge never re-compresses
git packs or object downloads.

The access log is JSON, so a log shipper's kubernetes filter lifts the
fields, and filtered: a line is written when any filter matches (an error
status, a retry, or slower than 1s, the knee the k6 runs settled on), so
the happy path is dropped. Unfiltered, every 200 cost about 1.1 KiB of
JSON shipped over the mesh to a hub where nothing read it; on a staging
fort's capacity run traefik was the whole log volume. The request layer of
a dashboard is traefik's Prometheus metrics, and a rule on this stream
wants 5xx, which the filter keeps. `statusCodes` is a string in the chart,
not a list.

**cert-manager.** `enableGatewayAPI` so the http01 solver's challenge
routes attach to the per-cluster Gateway's http listener, which a cloud
fort's firewall admits on 80. The public issuer,
`configs/cluster-issuer-letsencrypt.yaml`, renders only when `estate.toml`
names an `[acme]` contact; `server` is the `[acme] directory`, Let's
Encrypt when absent. A private directory (a step-ca) needs the estate's CA
trusted in-cluster, which is a layer's concern. A cluster with no public
name never references the issuer.

**gateway-class.** Cluster-scoped and identical everywhere: "traefik is a
gateway implementation". Listeners and certs are the per-cluster Gateway's.

**ops-readonly.** The read-only ops identity (forts#90): the everyday
kubeconfig is view-shaped by construction, anything write-shaped goes
through git, and cluster-admin is break-glass on the host
([ops.md](ops.md)). The built-in `view` ClusterRole carries pods/log and
the CRDs whose charts ship aggregate-to-view roles (flux, cert-manager);
`ops-ro-cluster-read` adds what `view` lacks — cluster-scoped reads
(nodes, namespaces, PVs, CRD listing, storage classes, `kubectl top`
metrics, ClusterIssuers) and the CRDs with no aggregate role (Gateway API,
traefik Middlewares). It can read no Secret, and that stays absolute: helm
release state is read through HelmRelease status and the `flux` CLI.
`ops-ro-layers-read` is an aggregated ClusterRole: the control plane fills
it from every ClusterRole labelled `sfi.ops/read: "true"`, which is the
one seam a layer has into this identity ([layers.md](layers.md), 5).

The host applies this file too (forts#185): `modules/ops/ops-kubeconfig.nix`
hands it to k3s's add-on directory, so the identity exists from first
boot, before flux does, and renders the token into
`/var/lib/sfi/kubeconfig-ro`. Every object carries
`kustomize.toolkit.fluxcd.io/prune: disabled` so the fleet can stop
listing the file without kustomize-controller garbage-collecting the
host's copy. The fleet still lists it until every fort has reconciled that
annotation; removing the entry earlier would race the prune against the
host's first apply.
