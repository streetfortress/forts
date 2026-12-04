package main

import (
	"bytes"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"

	"gitea.zen.lofi/sfi/forts/internal/estate"
)

// init is the verb that creates an estate (#385): the files a checkout
// needs before its first `fort scaffold` — what every verb assumes is
// there. estate.toml (the estate's name, git URL and hubs), the estate
// flake (sfi/forts as inputs.forts, hosts auto-discovered), the two sops
// rule files with the admin recipients, the empty mesh, the Pulumi
// project file, the shared flux infrastructure layer, the gate workflow,
// and the directories the verbs write into. A pure render, like
// scaffold: no secrets, no network, nothing overwritten. What init cannot
// write it names: the lab CA, the edge Alertmanager's webhook, the fleet
// secrets — the estate's, and the report says where each goes.
//
//go:embed all:templates/init
var initTemplates embed.FS

// initView is what the templates see.
type initView struct {
	Name, Repo, RepoGit, Mesh, Interface, Zone, Forts, KnownHosts, ACMEEmail, ACMEDirectory string
	Admins                                                                                  []string
	// OperatorKeys: the devices that hold `ops` on every fort of
	// the estate (estate.toml operator_keys, forts#81). Empty renders
	// the commented example, and no fort of the estate evaluates until
	// the estate names one — the framework ships no operator key.
	OperatorKeys []string
	// Hubs: the roles another fort serves this estate ([hubs.<role>],
	// forts#38): the forge first, then the rest sorted by name.
	Hubs []hubView
	// Forge: a [hubs.forge] is declared (the template's example is
	// omitted then).
	Forge bool
	// Anonymous: the repo is https://, the anonymous route (forts#167):
	// the [source] comments say so, and no known_hosts example is
	// rendered — the route pins no host key.
	Anonymous bool
	// ForgeKind: the forge's kind, "gitea" or "github" (forts#1). It
	// picks where the gate renders: .gitea/workflows/ or .github/workflows/.
	// Empty reads as gitea.
	ForgeKind string
	// ForgeTag and DocsURL: the release tag Forts pins and the reference
	// docs of that tag, read off the flake URL (forgeRef). Either is empty
	// when the URL does not say; AGENTS.md then names the directory.
	ForgeTag, DocsURL string
	// Nixpkgs: the nixpkgs branch the estate pins (nixos-26.11), from
	// --nixpkgs (nixpkgsRef). The estate owns its channel and forts
	// follows it (docs/reference/release.md, "The channel"). Empty
	// renders the default channel.
	Nixpkgs string
}

// forgeRef reads the release tag out of the framework's flake URL and
// builds the URL of that tag's reference docs. It knows two spellings:
// git+https://<host>/<owner>/<repo>?ref=refs/tags/<tag>, and
// github:<owner>/<repo>/<tag>. Anything else gives no tag.
func forgeRef(flakeURL string) (tag, docs string) {
	if rest, ok := strings.CutPrefix(flakeURL, "github:"); ok {
		parts := strings.Split(strings.SplitN(rest, "?", 2)[0], "/")
		if len(parts) == 3 && parts[2] != "" {
			return parts[2], fmt.Sprintf("https://github.com/%s/%s/tree/%s/docs/reference", parts[0], parts[1], parts[2])
		}
		return "", ""
	}
	base, query, ok := strings.Cut(flakeURL, "?")
	if !ok {
		return "", ""
	}
	for _, kv := range strings.Split(query, "&") {
		if t, ok := strings.CutPrefix(kv, "ref=refs/tags/"); ok && t != "" {
			tag = t
		}
	}
	if tag == "" {
		return "", ""
	}
	base = strings.TrimSuffix(strings.TrimPrefix(base, "git+"), ".git")
	if strings.HasPrefix(base, "https://github.com/") {
		return tag, base + "/tree/" + tag + "/docs/reference"
	}
	if strings.HasPrefix(base, "https://") {
		return tag, base + "/src/tag/" + tag + "/docs/reference" // gitea
	}
	return tag, ""
}

// hubView is one [hubs.<role>] table as the template renders it.
type hubView struct {
	Role, Estate, Fort, Name string
}

// hubsView orders an estate's hubs for the template: every role in
// e.Hubs — the forge first, then the rest sorted by name (#176).
// estate.Roles stays the list of roles the core renders for; a role it
// does not know still gets its table, because the table is the whole
// declaration on the served side (docs/hub.md).
func hubsView(e estate.Estate) []hubView {
	var out []hubView
	if h, ok := e.Hub(estate.RoleForge); ok {
		out = append(out, hubView{Role: estate.RoleForge, Estate: h.Estate, Fort: h.Fort, Name: h.Name})
	}
	rest := make([]string, 0, len(e.Hubs))
	for role := range e.Hubs {
		if role != estate.RoleForge {
			rest = append(rest, role)
		}
	}
	sort.Strings(rest)
	for _, role := range rest {
		h := e.Hubs[role]
		out = append(out, hubView{Role: role, Estate: h.Estate, Fort: h.Fort, Name: h.Name})
	}
	return out
}

// parseHubFlag reads one --hub value, <role>=<fort>@<estate git url>
// (forge=forge@ssh://git@forge.example:22/acme/hub): the
// role, the hub fort, and the hub's estate by its URL — the one
// spelling of an estate estate.toml uses everywhere, this estate's own
// for an in-estate hub. The fort comes first because the URL carries an
// @ of its own. The forge's name is --forge-name.
func parseHubFlag(v string) (role string, h estate.Hub, err error) {
	role, rest, ok := strings.Cut(v, "=")
	if !ok {
		return "", h, fmt.Errorf("--hub %q: want <role>=<fort>@<estate git url> (forge=forge@ssh://git@forge.example:22/acme/hub)", v)
	}
	fort, repo, ok := strings.Cut(rest, "@")
	if !ok || fort == "" || repo == "" {
		return "", h, fmt.Errorf("--hub %q: want <role>=<fort>@<estate git url> (forge=forge@ssh://git@forge.example:22/acme/hub)", v)
	}
	return role, estate.Hub{Estate: repo, Fort: fort}, nil
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// parseWithFile parses flags that may come before or after one positional
// path (estate.toml, forts/<fort>.toml), which the flag package alone
// would stop at.
func parseWithFile(fl *flag.FlagSet, args []string) (file string, err error) {
	for {
		if err := fl.Parse(args); err != nil {
			return "", err
		}
		if fl.NArg() == 0 {
			return file, nil
		}
		if file != "" {
			return "", fmt.Errorf("one file at most, got %q and %q", file, fl.Arg(0))
		}
		file, args = fl.Arg(0), fl.Args()[1:]
	}
}

// initCmd is `fort estate init [estate.toml] [flags]` (forts#197): the
// estate's name, repo, hubs and the rest can be written first, in the
// file. With no file argument, the estate.toml at the root of the
// checkout is the file when it exists (forts#293). A flag given beside
// the file overrides the file's value. --forts is not an estate.toml
// key, so it stays a flag. --admin stays one too; when none is given,
// init reads the operator's own age key (localAdmin).
func initCmd(args []string) error {
	fl := flag.NewFlagSet("estate", flag.ContinueOnError)
	name := fl.String("name", "", "the estate's name (the repo's)")
	repo := fl.String("repo", "", "the estate's git URL as flux and auto-rebuild clone it: ssh://git@<forge>:<port>/<owner>/<name> (the deploy-key route), or https://<forge>/<owner>/<name> (a public repo, cloned anonymously)")
	var hubs multiFlag
	fl.Var(&hubs, "hub", "a role another fort serves this estate, <role>=<fort>@<estate git url> (forge=forge@ssh://git@forge.example:22/acme/hub); repeat per role. The forge is the role the core renders for; any other name is a role a layer or the estate serves (docs/hub.md). The estate may be this one.")
	forgeName := fl.String("forge-name", "", "the forge's one name on every mesh (forge.example), with --hub forge=…")
	meshNet := fl.String("mesh", "", "the estate's WireGuard subnet, CIDR (10.2.0.0/24); fort check keeps every mesh address inside it")
	iface := fl.String("interface", "", "the WireGuard interface name every host gives this mesh (wg-second; at most 15 characters); default wg0")
	zone := fl.String("zone", "", "the DNS zone of the mesh: every host on it is <host>.<zone> (docs/mesh.md); default <name>"+estate.DefaultZoneSuffix)
	forts := fl.String("forts", "", "the framework's flake URL, inputs.forts of the estate flake (github:streetfortress/forts/v0.1.0, or git+https://<forge>/<owner>/forts?ref=refs/tags/v0.1.0 on a private forge); default the latest release, read off "+canonicalRemote)
	nixpkgs := fl.String("nixpkgs", defaultChannel(), "the NixOS channel the estate's hosts build against, one of "+strings.Join(channels(), ", ")+"; the estate pins it and forts follows (docs/reference/release.md)")
	knownHosts := fl.String("known-hosts", "", "the forge's SSH host key as one known_hosts line (ssh-keyscan -p <port> <forge>); on the ssh route every clone a fort makes pins it, and no fort evaluates until the estate names one. Unread on the anonymous (https) route")
	acmeEmail := fl.String("acme-email", "", "the public ACME account's contact; set, the shared layer carries a Let's Encrypt ClusterIssuer")
	var admins multiFlag
	fl.Var(&admins, "admin", "an admin age recipient (age1…); repeat for each")
	var operatorKeys multiFlag
	fl.Var(&operatorKeys, "operator-key", "an SSH public key that holds `ops`, the operator account of every fort of this estate, with the device as its comment (\"ssh-ed25519 AAAA… macbook-air\"); repeat per device. No fort evaluates until the estate names one.")
	fl.Usage = func() {
		fmt.Fprintln(os.Stderr, `usage: fort estate init [estate.toml] [--forts <flake url>] [--nixpkgs <channel>]
	[--name <estate>] [--repo <git url>]
	[--admin <age1…> …] [--operator-key <ssh-ed25519 …> …]
	[--mesh <cidr>] [--interface <name>] [--zone <name>]
	[--hub <role>=<fort>@<estate git url> … [--forge-name <name>]]
	[--known-hosts <line>] [--acme-email <mailbox>]`)
		fl.PrintDefaults()
	}
	file, err := parseWithFile(fl, args)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	fl.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if file == "" {
		// The estate.toml written first, in the checkout's root: the
		// file is the input, so init needs no path for it (forts#293).
		if root, err := repoRoot(); err == nil && exists(root, estate.Path) {
			// An estate that already has its flake is not fresh: that
			// re-run is refused below, as it was before.
			if !exists(root, "nixos/flake.nix") {
				file = filepath.Join(root, estate.Path)
			}
		}
	}
	var fromFile *estate.Estate
	if file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		e, err := estate.Parse(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		fromFile = &e
		pick := func(flagSet bool, flagVal *string, fileVal string) {
			if !flagSet {
				*flagVal = fileVal
			}
		}
		pick(set["name"], name, e.Name)
		pick(set["repo"], repo, e.Source.Repo)
		pick(set["known-hosts"], knownHosts, e.Source.KnownHosts)
		pick(set["mesh"], meshNet, e.Mesh.CIDR)
		pick(set["interface"], iface, e.Mesh.Interface)
		pick(set["zone"], zone, e.Mesh.Zone)
		pick(set["acme-email"], acmeEmail, e.ACME.Email)
		if !set["operator-key"] {
			operatorKeys = e.OperatorKeys
		}
	}
	if len(admins) == 0 {
		if a, from, err := localAdmin(); err == nil {
			admins = multiFlag{a}
			fmt.Printf("admin: %s (from %s; --admin overrides)\n", a, from)
		}
	}
	if *name == "" || *repo == "" || len(admins) == 0 {
		fl.Usage()
		return fmt.Errorf("--name and --repo are required (or an estate.toml that names them), and an --admin when no age key file is present (%s)", ageKeyFileHint)
	}
	nixpkgsBranch, err := nixpkgsRef(*nixpkgs)
	if err != nil {
		return err
	}
	if *forts == "" {
		// No --forts: the latest release, by its fixed tag (release.go).
		// The lookup is the one network call init makes, and the flag
		// is the way around it.
		url, err := resolveLatest()
		if err != nil {
			return fmt.Errorf("no --forts, and the latest release could not be read: %w", err)
		}
		*forts = url
		fmt.Printf("forts: %s (the latest release; --forts overrides)\n", url)
	}
	for _, a := range admins {
		if !strings.HasPrefix(a, "age1") {
			return fmt.Errorf("--admin %q: want an age recipient (age1…)", a)
		}
	}
	est := estate.Estate{
		Name:         *name,
		Source:       estate.Source{Repo: *repo, KnownHosts: *knownHosts},
		Mesh:         estate.Mesh{CIDR: *meshNet, Interface: *iface, Zone: *zone},
		ACME:         estate.ACME{Email: *acmeEmail},
		OperatorKeys: operatorKeys,
	}
	if fromFile != nil && len(hubs) == 0 {
		est.Hubs = fromFile.Hubs
		est.Source.Forge, est.Source.Auth = fromFile.Source.Forge, fromFile.Source.Auth
	}
	for _, v := range hubs {
		role, h, err := parseHubFlag(v)
		if err != nil {
			return err
		}
		if est.Hubs == nil {
			est.Hubs = map[string]estate.Hub{}
		}
		if _, dup := est.Hubs[role]; dup {
			return fmt.Errorf("--hub %s: the role is given twice", role)
		}
		est.Hubs[role] = h
	}
	if *forgeName != "" {
		h, ok := est.Hubs[estate.RoleForge]
		if !ok {
			return fmt.Errorf("--forge-name names the forge, and no --hub forge=… declares one")
		}
		h.Name = *forgeName
		est.Hubs[estate.RoleForge] = h
	}
	if err := est.Validate(); err != nil {
		return err
	}
	root, err := repoRoot()
	if err != nil {
		return fmt.Errorf("fort estate init renders into the root of a git checkout — git init first (%w)", err)
	}
	// The file handed in may be this checkout's own estate.toml, written
	// first: init keeps it as authored and renders the rest around it.
	own := false
	if file != "" {
		if abs, err := filepath.Abs(file); err == nil {
			own = abs == filepath.Join(root, estate.Path)
		}
	}
	if exists(root, estate.Path) && !own {
		return fmt.Errorf("%s already has %s — this checkout is an estate; init creates one, it does not re-render", root, estate.Path)
	}
	forgeTag, docsURL := forgeRef(*forts)
	files, err := renderInit(initView{ForgeTag: forgeTag, DocsURL: docsURL, Nixpkgs: nixpkgsBranch, Name: est.Name, Repo: est.Source.Repo, RepoGit: est.RepoGit(), Anonymous: est.Anonymous(), ForgeKind: est.ForgeKind(), Hubs: hubsView(est), Mesh: est.Mesh.CIDR, Interface: est.Mesh.Interface, Zone: est.Mesh.Zone, Forge: est.Hubs[estate.RoleForge].Fort != "", Forts: *forts, KnownHosts: est.Source.KnownHosts, ACMEEmail: est.ACME.Email, ACMEDirectory: est.ACMEDirectory(), Admins: admins, OperatorKeys: est.OperatorKeys})
	if err != nil {
		return err
	}

	fmt.Printf("%s   (estate: %s)\n", est.Name, root)
	written, infra := 0, 0
	for _, f := range files {
		if strings.HasPrefix(f.path, "flux/infrastructure/") {
			infra++
		}
		mark, status := '●', ""
		if exists(root, f.path) {
			mark, status = '○', "exists — kept"
		} else {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f.path)), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(root, f.path), f.content, 0o644); err != nil {
				return err
			}
			written++
		}
		if strings.HasPrefix(f.path, "flux/infrastructure/") || filepath.Base(f.path) == ".gitkeep" {
			continue // summarized below
		}
		fmt.Println(strings.TrimRight(fmt.Sprintf("%c %-34s %s", mark, f.path, status), " "))
	}
	fmt.Printf("● %-34s %d files\n", "flux/infrastructure/", infra)
	fmt.Println("● the directories the verbs write into")
	fmt.Println()
	fmt.Println("yours to provide (init cannot write them):")
	fmt.Printf("· %-34s the CA root, if the estate runs a private CA\n", "nixos/certs/ca-root.pem")
	fmt.Printf("· %-34s the fleet secrets (see provisioning/README.md)\n", "provisioning/secrets.yaml")
	if len(est.OperatorKeys) == 0 {
		// The framework ships no operator key (forts#81), so an estate
		// that names none has an `ops` nobody can reach: the host
		// asserts it at evaluation, and so does `fort check --all`.
		fmt.Printf("· %s: operator_keys\n", estate.Path)
		fmt.Println("  No fort evaluates until the estate names one (--operator-key, or this file).")
	}
	if est.Source.KnownHosts == "" && !est.Anonymous() {
		fmt.Printf("· %s: [source] known_hosts\n", estate.Path)
		fmt.Println("  No fort evaluates until the estate names it (--known-hosts, or this file).")
	}
	pinned := forgeTag
	if pinned == "" {
		pinned = *forts // a URL that names no tag: say what was written
	}
	fmt.Printf("\n%d file(s) written. next: git add -A, then nix flake lock ./nixos (forts at %s, nixpkgs at %s)\n", written, pinned, nixpkgsBranch)
	return nil
}

// renderInit is the pure half: the view → every file under templates/init,
// a .gotpl rendered and the suffix dropped, anything else copied as is.
func renderInit(v initView) ([]scaffoldFile, error) {
	if v.Nixpkgs == "" {
		v.Nixpkgs, _ = nixpkgsRef(defaultChannel())
	}
	notes := map[string]string{
		"estate.toml":                     "the estate: name and the operator keys, then [source], [mesh], [acme], the hubs",
		"README.md":                       "the estate's README: the layout, the first fort",
		"AGENTS.md":                       "the agent's rules: the pinned docs, the verbs, the invariants, what done means",
		"justfile":                        "the estate's own verbs: fort (the CLI from the estate flake), fetch-kubeconfig, updatekeys",
		".gitignore":                      "",
		".sops.yaml":                      "the flux rules: provisioning/, the shared infrastructure rule (+ fort-managed cluster recipients)",
		"nixos/.sops.yaml":                "the per-host rules: the catch-all; fort mint adds a block per fort",
		"nixos/flake.nix":                 "the estate flake: " + v.Forts + " as inputs.forts, nixpkgs at " + v.Nixpkgs + " with forts following it, hosts auto-discovered",
		"nixos/certs/README.md":           "where the lab CA goes",
		"mesh/peers.json":                 "empty; fort mint adds the first peer",
		"provisioning/README.md":          "what secrets.yaml holds",
		"provisioning/pulumi/Pulumi.yaml": "the project file: the program is fort-pulumi, beside fort",
		".gitea/workflows/checks.yaml":    "the gate: fort check --all, nix eval of every host; a layer's step lands after it",
		".github/workflows/checks.yaml":   "the gate: fort check --all, nix eval of every host; a layer's step lands after it",
	}
	var out []scaffoldFile
	err := fs.WalkDir(initTemplates, "templates/init", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := initTemplates.ReadFile(path)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, "templates/init/")
		// The gate renders for the estate's forge only: each runner reads
		// its own directory (forts#191).
		gate := ".gitea/workflows/checks.yaml.gotpl"
		if v.ForgeKind == estate.ForgeGitHub {
			gate = ".github/workflows/checks.yaml.gotpl"
		}
		if (rel == ".gitea/workflows/checks.yaml.gotpl" || rel == ".github/workflows/checks.yaml.gotpl") && rel != gate {
			return nil
		}
		if strings.HasSuffix(rel, ".gotpl") {
			rel = strings.TrimSuffix(rel, ".gotpl")
			tpl, err := template.New(rel).Parse(string(raw))
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			var b bytes.Buffer
			if err := tpl.Execute(&b, v); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			raw = b.Bytes()
		}
		out = append(out, scaffoldFile{path: rel, content: raw, note: notes[rel]})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// ageKeyFileHint names where localAdmin looks, for the error that
// asks for an --admin.
const ageKeyFileHint = "$SOPS_AGE_KEY_FILE or ~/.config/sops/age/keys.txt"

// localAdmin is the admin recipient init uses when no --admin is given:
// the first age key of the operator's own key file, the one sops reads
// ($SOPS_AGE_KEY_FILE, else <user config dir>/sops/age/keys.txt). The
// recipient is the "# public key:" comment age-keygen writes, or derived
// from the AGE-SECRET-KEY line when the comment is missing. The secret is
// read to derive the recipient and never printed.
func localAdmin() (recipient, from string, err error) {
	path := os.Getenv("SOPS_AGE_KEY_FILE")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", "", err
		}
		path = filepath.Join(dir, "sops", "age", "keys.txt")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	recipient, err = firstAgeRecipient(string(raw))
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	return recipient, path, nil
}

// firstAgeRecipient reads the first recipient of an age key file.
func firstAgeRecipient(text string) (string, error) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if pub, ok := strings.CutPrefix(line, "# public key:"); ok {
			if pub = strings.TrimSpace(pub); strings.HasPrefix(pub, "age1") {
				return pub, nil
			}
		}
		if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			k, err := ageKeyFrom(line)
			if err != nil {
				return "", err
			}
			return k.recipient, nil
		}
	}
	return "", fmt.Errorf("no age key")
}
