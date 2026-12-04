package main

import (
	"flag"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gitea.zen.lofi/sfi/forts/internal/contract"
	"gitea.zen.lofi/sfi/forts/internal/estate"
	"gitea.zen.lofi/sfi/forts/internal/inventory"
	"gitea.zen.lofi/sfi/forts/internal/manifest"
	"gitea.zen.lofi/sfi/forts/internal/tools"
)

// check is the merge gate over the core's tree: every manifest parses,
// the tree matches the manifests, every flux layer builds, strict
// envsubst is satisfiable (fleet.go), the mesh, the links, the forge and
// the operator keys hold, and every committed inventory's Secret
// carries the keys it declares (inventoryFindings — key names are
// plaintext under the repo's encrypted_regex, so no age key is
// involved). A layer's check is its own gate step after this one
// (docs/layers.md).
//
// Strict on every fort: every fort is the hardened host profile (that is
// what a fort is, not "serves users"), so there is no lenient tier to
// speak of — a missing required key is an error
// anywhere, extras and missing optional keys are warnings.
func check(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	all := fs.Bool("all", false, "every host with a manifest")
	eval := fs.Bool("eval", false, "after the static checks, nix-eval each checked fort's nixos configuration (needs nix)")
	var forts []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		forts = append(forts, args[0])
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	var problems map[string]error
	var parsed map[string]manifest.Host
	if *all {
		hosts, p, err := manifest.LoadAll(root)
		if err != nil {
			return err
		}
		problems, parsed = p, hosts
		forts = nil
		for name := range hosts {
			forts = append(forts, name)
		}
		sort.Strings(forts)
	}
	if len(forts) == 0 && !*all {
		return fmt.Errorf("usage: fort check (<fort>... | --all)")
	}
	o := checkOpts{root: root, annotate: os.Getenv("GITEA_ACTIONS") != "" || os.Getenv("GITHUB_ACTIONS") != ""}
	// kustomize is one of the declared tools (internal/tools): the
	// fort package carries it, CI installs its own, a checkout run
	// builds it. Resolved here, before the gate reads a single tree.
	if err := tools.Ensure("kustomize"); err != nil {
		return err
	}
	errors := 0
	if *all {
		errors += reportFindings(os.Stdout, manifest.Dir, manifestFindings(problems), o.annotate)
	}
	known := map[string]bool{}
	for _, f := range forts {
		known[f] = true
	}
	shared := checkFleetShared(root, known, *all)
	// The estate's name is what every cluster's ESTATE_NAME must say
	// (forts#50): read once, judged per fort.
	est, err := estate.Load(root)
	if err != nil {
		return err
	}
	shared.estate = est.Name
	if *all {
		// The source facts lead, then who operates, then the mesh — the
		// info lines print in this order, and that is the order an
		// operator reads the estate in.
		shared.findings = append(shared.findings, sourceFindings(est)...)
		shared.findings = append(shared.findings, knownHostsFindings(est)...)
		// The channel the hosts build against (forts#322): a source
		// fact too, read off the lock.
		shared.findings = append(shared.findings, channelFindings(root)...)
		shared.findings = append(shared.findings, operatorFindings(root, est, parsed)...)
		shared.findings = append(shared.findings, meshFindings(root, parsed)...)
		shared.findings = append(shared.findings, meshSubnetFindings(root, est, parsed)...)
		shared.findings = append(shared.findings, zoneFindings(root, est, parsed)...)
		shared.findings = append(shared.findings, forgeFindings(root, est, parsed)...)
		shared.findings = append(shared.findings, linkFindings(root, est, parsed, sopsCLI{root: root})...)
		shared.findings = append(shared.findings, layerFindings(root)...)
	}
	errors += reportFindings(os.Stdout, "estate", shared.findings, o.annotate)
	for _, fort := range forts {
		entry, ok := parsed[fort]
		if !ok {
			if entry, err = manifest.Load(root, fort); err != nil {
				return err
			}
		}
		// The fort's mesh touchpoints lead its section: the facts a
		// reviewer reads off CI (mesh.go, fortMeshInfo).
		findings := append(fortMeshInfo(fort, entry, est), checkFleetFort(root, fort, entry, shared)...)
		// The console failsafe (#524): its two halves live in different
		// files, and either one alone fails quietly (console.go).
		findings = append(findings, consoleFindings(root, fort)...)
		// Which hypervisor a lab fort lives on (forts#27).
		findings = append(findings, hypervisorFindings(fort, entry)...)
		// The LAN block: the gateway on the subnet, and the host file
		// in step with the manifest (forts#265).
		findings = append(findings, lanFindings(root, fort, entry)...)
		// The inventories against their Secrets (forts#250, #88).
		findings = append(findings, inventoryFindings(root, fort)...)
		errors += reportFindings(os.Stdout, fort, findings, o.annotate)
	}
	if *eval {
		if err := tools.Ensure("nix"); err != nil {
			return err
		}
		for _, fort := range forts {
			errors += evalHost(root, fort, o.annotate)
		}
	}
	if errors > 0 {
		return fmt.Errorf("%d error(s)", errors)
	}
	fmt.Println("all checks passed")
	return nil
}

// nixEval execs the one eval and returns the derivation path; a
// variable so the test needs no nix store behind it.
var nixEval = func(root, host string) (string, error) {
	cmd, err := tools.Command("nix", "eval", "--raw", "./nixos#nixosConfigurations."+host+".config.system.build.toplevel.drvPath")
	if err != nil {
		return "", err
	}
	cmd.Dir = root
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	err = cmd.Run()
	return out.String(), err
}

// evalHost is the nix half of the gate (--eval): the host's whole
// module system evaluates, through to the toplevel derivation, whose
// name prints as the proof (the store hash says nothing a reader
// verifies by eye, so it is trimmed). A staged-but-unprovisioned host
// fails here by design — its mesh peer does not exist until mint — the
// same deliberate red the workflow comment documents.
func evalHost(root, fort string, annotate bool) int {
	fmt.Printf("== nix eval ⛫ %s\n", fort)
	drv, err := nixEval(root, fort)
	if err != nil {
		fmt.Printf("  ✗ nixos/hosts/%s: %v\n", fort, err)
		if annotate {
			fmt.Printf("::error::nix eval failed for %s\n", fort)
		}
		return 1
	}
	fmt.Printf("  ✓ %s\n", drvName(drv))
	return 0
}

// drvName strips /nix/store/<hash>- from a derivation path.
func drvName(path string) string {
	base := filepath.Base(strings.TrimSpace(path))
	if i := strings.IndexByte(base, '-'); i == 32 {
		return base[i+1:]
	}
	return base
}

// manifestFindings: every manifest parses and validates — exactly one
// provider table, the neutral fields consistent, the table complete
// (manifest.Validate). A host with a bad manifest is inert — nothing
// provisions, previews or destroys it — and that is an error, not a lab
// default.
func manifestFindings(problems map[string]error) []finding {
	var out []finding
	for name, err := range problems {
		out = append(out, finding{"error", manifest.Path(name), strings.TrimPrefix(err.Error(), manifest.Path(name)+": ")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].dir < out[j].dir })
	return out
}

// operatorFindings (forts#81): who holds `ops`, the operator
// account of every fort. The framework ships no operator key — the key
// list it carried MERGED with the estate's, so SFI's devices reached
// every estate's forts — so estate.toml's operator_keys is what
// modules/ops/account.nix puts in the account's authorized_keys. An
// estate that names none has a fort that does not evaluate (the
// assertion in that module), and the gate says so here, where a reader
// is already looking.
//
// A host file that sets sfi.ops.account.authorizedKeys REPLACES the
// estate's list for that one fort, which is how a fort of a shared
// estate carries one team's keys alone. That is a positive declaration,
// so the gate names it per host: a device added to the estate does not
// reach that fort.
func operatorFindings(root string, est estate.Estate, hosts map[string]manifest.Host) []finding {
	var out []finding
	overrides := map[string]bool{}
	for _, name := range sortedNames(hosts) {
		path := filepath.Join("nixos/hosts", name, "default.nix")
		raw, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			continue // scaffold has not run; nix-eval is that finding
		}
		for i, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)
			if j := strings.Index(code, "#"); j >= 0 {
				code = strings.TrimSpace(code[:j])
			}
			if !strings.Contains(code, "sfi.ops.account.authorizedKeys") {
				continue
			}
			overrides[name] = true
			out = append(out, finding{"warning", path, fmt.Sprintf("line %d sets the operator keys of this fort alone — it replaces the estate's list, so a device added to %s does not reach this host", i+1, estate.Path)})
		}
	}
	ops := est.Operators()
	var devices []string
	for i, op := range ops {
		if op.Name == "" {
			out = append(out, finding{"warning", estate.Path, fmt.Sprintf("operator_keys #%d carries no comment — nothing says which device holds it, and vetting trims the list by device", i+1)})
			devices = append(devices, fmt.Sprintf("#%d (no device named)", i+1))
			continue
		}
		devices = append(devices, op.Name)
	}
	switch {
	case len(ops) > 0:
		out = append(out, finding{"info", "ops", strings.Join(devices, ", ")})
	case len(hosts) > 0 && len(overrides) == len(hosts):
		out = append(out, finding{"warning", estate.Path, "no operator_keys, and every host file names its own operator keys — the next fort of this estate carries no operator key, and does not evaluate until a host file or this file names one"})
	default:
		out = append(out, finding{"error", estate.Path, "no operator_keys: the framework ships no operator key, so `ops` holds none and no fort of this estate evaluates (the assertion in modules/ops/account.nix). Add one line per operator device, the device as the key's comment: operator_keys = [ \"ssh-ed25519 AAAAC3Nza… macbook-air\" ]"})
	}
	return out
}

// hypervisorFindings (forts#27): which hypervisor a [libvirt] fort
// lives on. The manifest's [libvirt] uri records it, as [linode] region
// records a cloud host's region, and the shape of that URI is the
// manifest's own refusal (internal/manifest.ValidateLibvirtURI). Two
// things remain for the gate, because neither one is a bad manifest.
//
// A fort that names no uri works, as long as every operator exports
// LIBVIRT_DEFAULT_URI before every apply — and nothing in the repo then
// says which machine holds the domain. That is a warning, not an error:
// the variable is the escape hatch, and an estate migrates one fort at
// a time.
//
// A uri that carries keyfile= works on the machine that wrote it alone.
// The manifest is one file, and a key path is one machine's: /Users on
// a Mac against /home on a Linux box (sfi/estate-hub, 2026-10-21). Put
// the identity in ~/.ssh/config, or the whole URI in
// LIBVIRT_DEFAULT_URI on that machine.
func hypervisorFindings(fort string, entry manifest.Host) []finding {
	spec := entry.Libvirt()
	if spec == nil {
		return nil
	}
	path := manifest.Path(fort)
	if spec.URI == "" {
		return []finding{{"warning", path, "[libvirt] names no uri: nothing here says which hypervisor holds this fort, and every apply verb needs LIBVIRT_DEFAULT_URI in the environment. Add uri = \"qemu+ssh://<hypervisor>/system\""}}
	}
	out := []finding{{"info", "libvirt", fmt.Sprintf("%s · pool %s", spec.URI, spec.PoolName())}}
	if u, err := url.Parse(spec.URI); err == nil && u.Query().Get("keyfile") != "" {
		out = append(out, finding{"warning", path, "[libvirt] uri carries keyfile=: that path belongs to one operator machine, and a second machine with another home directory has no such file. Name the identity in ~/.ssh/config, or export the whole URI as LIBVIRT_DEFAULT_URI there"})
	}
	return out
}

// lanFindings (forts#265): the lab LAN block bakes into the image, and
// a wrong block boots a fort with no default route: k3s crash-loops
// while the mesh still answers. Two ways to get there.
//
// The gateway lies outside ip/lan_prefix. Scaffold derives a gateway
// on the subnet when the manifest names none, so this is a gateway the
// operator wrote.
//
// The host file disagrees with the manifest. Scaffold seeds the LAN
// block once and never overwrites, so an edit of lan_gateway after the
// scaffold changes nothing in the image. The repair is to remove the
// host file and scaffold again.
func lanFindings(root, fort string, entry manifest.Host) []finding {
	ip, setPrefix, setGW, setDNS, ok := lanKeys(entry)
	if !ok {
		return nil
	}
	path := manifest.Path(fort)
	prefix, gw, dns := lanBlock(ip, setPrefix, setGW, setDNS)
	// The effective block, one line (#301): a derived value is silent
	// otherwise, and the gateway of #265 hid in that silence.
	out := []finding{{"info", "lan", lanSummary(ip, prefix, gw, dns, setGW != "", len(setDNS) > 0)}}
	if a, err := netip.ParseAddr(ip); err == nil {
		if g, err := netip.ParseAddr(gw); err != nil {
			out = append(out, finding{"error", path, fmt.Sprintf("lan_gateway %q is not an IP address", gw)})
		} else if p, err := a.Prefix(prefix); err == nil && !p.Contains(g) {
			out = append(out, finding{"error", path, fmt.Sprintf("lan_gateway %s lies outside %s/%d, the subnet of ip %s: the image boots with no default route and k3s crash-loops%s", gw, p.Addr(), prefix, ip, gwHint(setGW != "", ip))})
		}
	}
	hostPath := filepath.Join("nixos/hosts", fort, "default.nix")
	raw, err := os.ReadFile(filepath.Join(root, hostPath))
	if err != nil {
		return out // scaffold has not run
	}
	hostGW, hostDNS, ok := hostLan(string(raw))
	if !ok {
		return out // a host file that carries no LAN block is not drift
	}
	rescaffold := fmt.Sprintf("remove %s and run `fort scaffold %s` again", hostPath, fort)
	if hostGW != gw {
		out = append(out, finding{"error", hostPath, fmt.Sprintf("the gateway is %s, and the manifest says %s. Scaffold seeds the LAN block once and never overwrites: %s", hostGW, gw, rescaffold)})
	}
	if strings.Join(hostDNS, " ") != strings.Join(dns, " ") {
		out = append(out, finding{"error", hostPath, fmt.Sprintf("the DNS is [%s], and the manifest says [%s]. Scaffold seeds the LAN block once and never overwrites: %s", strings.Join(hostDNS, " "), strings.Join(dns, " "), rescaffold)})
	}
	return out
}

// lanKeys returns the lab LAN keys the manifest names, as written.
func lanKeys(entry manifest.Host) (ip string, prefix int, gw string, dns []string, ok bool) {
	if l := entry.Libvirt(); l != nil {
		return l.IP, l.LanPrefix, l.LanGateway, l.LanDNS, true
	}
	if b := entry.Baremetal(); b != nil {
		return b.IP, b.LanPrefix, b.LanGateway, b.LanDNS, true
	}
	return "", 0, "", nil, false
}

// lanSummary renders the effective LAN block and marks each value as
// derived or set (#301). A value is set when the manifest names it.
func lanSummary(ip string, prefix int, gw string, dns []string, gwSet, dnsSet bool) string {
	mark := func(set bool) string {
		if set {
			return "set"
		}
		return "derived"
	}
	return fmt.Sprintf("%s/%d gateway %s (%s) dns %s (%s)", ip, prefix, gw, mark(gwSet), strings.Join(dns, " "), mark(dnsSet))
}

// gwHint tells an operator whose gateway is derived that the
// derivation assumes .1, and what to write instead (#301).
func gwHint(gwSet bool, ip string) string {
	if gwSet {
		return ""
	}
	return fmt.Sprintf(". The gateway is derived and assumes .1 of the subnet: set lan_gateway to the real router of %s", ip)
}

var (
	hostGatewayRe = regexp.MustCompile(`(?m)^\s*gateway\s*=\s*\[([^\]]*)\]`)
	hostDNSRe     = regexp.MustCompile(`(?m)^\s*dns\s*=\s*\[([^\]]*)\]`)
	quotedRe      = regexp.MustCompile(`"([^"]*)"`)
)

// hostLan reads the gateway and the DNS list of the LAN block that
// scaffold renders into a host file.
func hostLan(src string) (gw string, dns []string, ok bool) {
	g := hostGatewayRe.FindStringSubmatch(src)
	if g == nil {
		return "", nil, false
	}
	if q := quotedRe.FindStringSubmatch(g[1]); q != nil {
		gw = q[1]
	}
	if d := hostDNSRe.FindStringSubmatch(src); d != nil {
		for _, q := range quotedRe.FindAllStringSubmatch(d[1], -1) {
			dns = append(dns, q[1])
		}
	}
	return gw, dns, true
}

// knownHostsFindings (forts#139): the forge's SSH host key is an estate
// fact every clone a fort makes pins to, and the framework ships none.
// An estate on the ssh route that names none has no fort that evaluates
// (the throw in modules/estate.nix), and the gate says so where a reader
// is looking. The anonymous route (forts#167) pins nothing: an https
// clone trusts the forge's certificate through the system roots (and
// the estate's CA under nixos/certs, where it carries one), so a key
// there is unread — sourceFindings' route line covers the route, and
// the one finding left here is a key named anyway.
func knownHostsFindings(est estate.Estate) []finding {
	if est.Anonymous() {
		if est.Source.KnownHosts != "" {
			return []finding{{"warning", estate.Path, "known_hosts is set, and the anonymous route reads no host key: flux and the rebuild loop clone " + est.Source.Repo + " over https, with TLS from the system roots. Drop the key, or name an ssh:// repo for the ssh route"}}
		}
		return nil
	}
	if est.Source.KnownHosts == "" {
		return []finding{{"error", estate.Path, "no known_hosts: the forge's SSH host key, one known_hosts line (ssh-keyscan -p <port> <forge>) — flux's clone and the rebuild loop pin it, and no fort evaluates until the estate names it (fort estate init --known-hosts, or this file)"}}
	}
	return []finding{{"ok", estate.Path, "known_hosts pins the forge's host key (" + strings.Fields(est.Source.KnownHosts)[0] + ")"}}
}

// sourceFindings (forts#1, #167): the forge's kind — declared in
// [source] forge, else derived from the host of repo — and the clone
// route — declared in [source] auth, else derived from the scheme of
// repo — and so which API fort mint and fort destroy speak and which
// token they read, or that they speak none. An estate with no
// [hubs.forge] on a forge the core knows only as a hosted one (github)
// is tier one: the gate names the token before the first mint asks for
// it. On the anonymous route the line says what the estate does
// without: no deploy key, no token, no host key. Two facts, not checks
// — the one failure here is a repo the estate cannot parse a forge from.
func sourceFindings(est estate.Estate) []finding {
	host, _, _, err := est.Forge()
	if err != nil {
		return []finding{{"error", estate.Path, err.Error()}}
	}
	kind := est.ForgeKind()
	repo := finding{"info", "repo", est.RepoGit()}
	if est.Anonymous() {
		return []finding{repo, {"info", "forge", fmt.Sprintf("%s — anonymous https: no deploy key, no %s", kind, forgeTokenKey(kind))}}
	}
	api := "https://" + host + "/api/v1"
	if kind == estate.ForgeGitHub {
		api = "https://api.github.com"
	}
	return []finding{repo, {"info", "forge", fmt.Sprintf("%s — ssh: mint registers the deploy key via %s (%s)", kind, api, forgeTokenKey(kind))}}
}

type checkOpts struct {
	root     string
	annotate bool
}

type finding struct {
	level string // "error" | "warning" | "ok" | "info"
	dir   string // the path judged; for "info", the fact's short label
	msg   string
}

// count says "1 peer" or "2 peers" — the gate's lines read as prose,
// and "%d peer(s)" reads as placeholder text.
func count(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// reportFindings prints one section's findings and returns its error
// count. A section with nothing to say prints nothing, not even the
// header. Info lines are the section's facts — the config touchpoints
// an operator reads off the gate: addresses, routes, devices — and
// print first, unmarked; ✓ marks a check that could have failed and
// did not, so an ok message is self-contained (no path column). With
// annotate, errors and warnings also go out as workflow commands.
func reportFindings(w io.Writer, section string, findings []finding, annotate bool) int {
	if len(findings) == 0 {
		return 0
	}
	fmt.Fprintf(w, "== ⛫ %s\n", section)
	width := 0
	for _, f := range findings {
		if f.level == "info" && len(f.dir) > width {
			width = len(f.dir)
		}
	}
	for _, f := range findings {
		if f.level == "info" {
			fmt.Fprintf(w, "  %-*s  %s\n", width, f.dir, f.msg)
		}
	}
	errors := 0
	for _, f := range findings {
		switch f.level {
		case "info":
		case "ok":
			fmt.Fprintf(w, "  ✓ %s\n", f.msg)
		case "warning":
			fmt.Fprintf(w, "  ! %s: %s\n", f.dir, f.msg)
			if annotate {
				fmt.Fprintf(w, "::warning::%s: %s\n", f.dir, f.msg)
			}
		case "error":
			errors++
			fmt.Fprintf(w, "  ✗ %s: %s\n", f.dir, f.msg)
			if annotate {
				fmt.Fprintf(w, "::error::%s: %s\n", f.dir, f.msg)
			}
		default:
			// A typo'd level used to vanish here — the finding was
			// computed, then silently dropped by the switch (cost an
			// hour, 2026-09-16). A gate that loses findings quietly is
			// the one failure it must not have.
			errors++
			fmt.Fprintf(w, "  ✗ %s: %s [unknown finding level %q — this is a bug in the check]\n", f.dir, f.msg, f.level)
		}
	}
	return errors
}

// inventoryFindings is the gate over a fort's inventories: for every dir
// of the apps root that commits an forts.inventory.yaml, each Secret file it
// describes exists and carries its non-external keys, and every sops:
// ref lands on a committed file that carries the key. It reads the
// committed tree alone — no chart pull, no network — so a dir that
// commits no inventory has nothing here; the kustomize build (fleet.go)
// still fails on its listed-but-absent Secret. A fort-side
// forts.contract.yaml is read as the overlay it must be, so the
// pre-#88 shape — an inventory under the contract's name — is named
// once, with the rename as the fix.
func inventoryFindings(root, fort string) []finding {
	apps := filepath.Join("flux/apps", fort)
	if !exists(root, apps) {
		return nil
	}
	dirs, err := inventoryDirs(root, apps)
	if err != nil {
		return []finding{{"error", apps, err.Error()}}
	}
	var out []finding
	for _, dir := range dirs {
		if raw, _, err := contract.Read(filepath.Join(root, dir)); err == nil {
			if _, err := parseOverlay(raw); err != nil {
				out = append(out, finding{"error", dir, err.Error()})
			}
		}
		inv, err := inventory.Load(filepath.Join(root, dir))
		if err != nil {
			out = append(out, finding{"error", dir, err.Error()})
			continue
		}
		if inv == nil {
			continue
		}
		before := len(out)
		out = append(out, checkSecrets(root, dir, inv)...)
		out = append(out, checkVars(root, dir, inv)...)
		if len(out) == before {
			out = append(out, finding{"ok", dir, strings.TrimPrefix(dir, apps+"/") + ": every inventory key seeded"})
		}
	}
	return out
}

// checkSecrets: each Secret file the inventory describes exists and
// carries its non-external keys; required externals are errors, optional
// ones and extras are warnings.
func checkSecrets(root, dir string, inv *inventory.Inventory) []finding {
	var out []finding
	for _, sf := range inv.Secrets {
		path := filepath.Join(dir, sf.File)
		if !exists(root, path) {
			out = append(out, finding{"error", dir, sf.File + ": not seeded (fort seed)"})
			continue
		}
		names, err := secretKeyNames(filepath.Join(root, path))
		if err != nil {
			out = append(out, finding{"error", dir, sf.File + ": " + err.Error()})
			continue
		}
		have := map[string]bool{}
		for _, n := range names {
			have[n] = true
		}
		want := map[string]bool{}
		var missing, missingOpt, missingExt []string
		for _, k := range sf.Keys {
			want[k.Name] = true
			if have[k.Name] {
				continue
			}
			switch {
			case k.Spec.External != "" && k.Spec.Optional:
				missingOpt = append(missingOpt, k.Name)
			case k.Spec.External != "":
				missingExt = append(missingExt, k.Name+" ("+k.Spec.External+")")
			default:
				missing = append(missing, k.Name)
			}
		}
		var extra []string
		for n := range have {
			if !want[n] {
				extra = append(extra, n)
			}
		}
		sort.Strings(extra)
		if len(missing) > 0 {
			out = append(out, finding{"error", dir, sf.File + ": missing " + strings.Join(missing, ", ") + " — fort seed adds them"})
		}
		if len(missingExt) > 0 {
			out = append(out, finding{"error", dir, sf.File + ": required external key(s) not set: " + strings.Join(missingExt, "; ") + " — fort seed --set KEY"})
		}
		if len(missingOpt) > 0 {
			out = append(out, finding{"warning", dir, sf.File + ": optional external key(s) unset: " + strings.Join(missingOpt, ", ")})
		}
		if len(extra) > 0 {
			out = append(out, finding{"warning", dir, sf.File + ": extra key(s) not in the inventory: " + strings.Join(extra, ", ") + " (migration superset?)"})
		}
	}
	return out
}

// checkVars: every sops: ref (vars and keys) points at a committed file
// that carries the key — a source seeded before its reader, or a
// cross-fort source still present.
func checkVars(root, dir string, inv *inventory.Inventory) []finding {
	var out []finding
	check := func(what string, s inventory.Spec) {
		if s.Sops == nil {
			return
		}
		rel, dotted := s.Sops[0], s.Sops[1]
		path, err := sopsRefPath(dir, rel)
		if err != nil {
			out = append(out, finding{"error", dir, what + ": " + err.Error()})
			return
		}
		if !exists(root, path) {
			out = append(out, finding{"error", dir, what + ": sops ref " + rel + " does not exist (seed its dir first)"})
			return
		}
		parts := strings.SplitN(dotted, ".", 2)
		if len(parts) == 2 && (parts[0] == "stringData" || parts[0] == "data") {
			names, err := secretKeyNames(filepath.Join(root, path))
			if err != nil {
				return
			}
			for _, n := range names {
				if n == parts[1] {
					return
				}
			}
			out = append(out, finding{"error", dir, what + ": " + rel + " has no key " + parts[1]})
		}
	}
	for _, v := range inv.Vars {
		check("var "+v.Name, v.Spec)
	}
	for _, sf := range inv.Secrets {
		for _, k := range sf.Keys {
			check(sf.File+"/"+k.Name, k.Spec)
		}
	}
	return out
}
