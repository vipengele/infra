// Package validate checks a manifest as a whole (ADR 0048): each resource on its
// own, through package resource, then the rules that span resources. It reads the
// manifest's files only, and no error quotes an environment or a vault value.
//
// A manifest that declares a cluster, a namespace or a postgres server, or only a
// global vault, is the cloud manifest; any other is an infra manifest. Only what
// this manifest holds can be checked, so a reference into the other one passes.
package validate

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.vipengele.org/infra/v6/internal/granttemplate"
	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/pathglob"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// reservedNamespaces are the names no namespace may take, beside kube-* and the
// cluster's name.
var reservedNamespaces = []string{resource.GlobalNamespace, kube.Namespace, "mgmt", "default", "traefik", "cert-manager", "linkerd", "cnpg-system"}

// reservedEnvPrefix starts the environment variables vpg-infra sets itself.
const reservedEnvPrefix = "VPG_INFRA_"

// databaseFields are the fields a grant on a database publishes.
var databaseFields = []string{"USER", "PASSWORD", "HOST", "PORT", "DBNAME", "URL"}

var (
	// envNamePattern is the names every shell can read.
	envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// namePattern is the names an error may quote: other text could forge lines
	// of a CI log.
	namePattern     = regexp.MustCompile(`^[a-z][-a-z0-9]*$`)
	sharedPattern   = regexp.MustCompile(`^global/[a-z]+/[a-z][-a-z0-9]*$`)
	databasePattern = regexp.MustCompile(`^([a-z][-a-z0-9]*)/database/[a-z][-a-z0-9]*$`)
	servicePattern  = regexp.MustCompile(`^([a-z][-a-z0-9]*)/service/[a-z][-a-z0-9]*$`)
)

type checker struct {
	file     string // the entry file
	id       string // the manifest's id
	set      resource.Set
	errs     []error
	warnings []string
}

// Manifest is a manifest as Load reads it.
type Manifest struct {
	ID    string
	Set   resource.Set
	Cloud bool // whether it is the cloud manifest
}

// Validate checks the manifest whose entry file is at file. The error joins every
// problem found, each naming a file and a line. A warning does not make a
// manifest invalid.
func Validate(file string) (warnings []string, err error) {
	_, warnings, err = Load(file)
	return warnings, err
}

// Load reads the manifest whose entry file is at file and checks it as Validate
// does. With an error, the Manifest holds whatever could be read.
func Load(file string) (loaded Manifest, warnings []string, err error) {
	m, loadErr := manifest.Load(file)
	set, parseErr := resource.Parse(m.Resources)
	c := &checker{file: file, id: m.ID, set: set}
	// A truncated or commented-out file loads without error and holds nothing.
	if loadErr == nil && len(m.Resources) == 0 {
		c.errs = append(c.errs, fmt.Errorf("%s:1: the included files declare no resource", c.file))
	}
	cloud := IsCloud(set)
	if cloud {
		c.cloud()
	} else {
		c.infra()
	}
	c.unique()
	c.references()
	c.services()
	c.vaults()
	return Manifest{ID: m.ID, Set: set, Cloud: cloud}, c.warnings, errors.Join(loadErr, parseErr, errors.Join(c.errs...))
}

// ref is <namespace>/<kind>/<name>, leaving out what is absent or malformed.
func ref(namespace, kind, name string) string {
	out := kind
	if namePattern.MatchString(namespace) {
		out = namespace + "/" + out
	}
	if namePattern.MatchString(name) {
		out += "/" + name
	}
	return out
}

// fail reports a problem with the field at path of the resource called id. A
// mapping key in path is text from the file, and is shown as ? when it is not plain.
func (c *checker) fail(src resource.Source, id, message string, path ...string) {
	shown := slices.Clone(path)
	for i, field := range shown {
		shown[i] = yamldoc.PlainName(field)
	}
	c.errs = append(c.errs, fmt.Errorf("%s:%d: %s: %s: %s", src.File, src.LineOf(path...), id, strings.Join(shown, "."), message))
}

// IsCloud reports whether s is what the cloud manifest declares.
func IsCloud(s resource.Set) bool {
	if len(s.Clusters)+len(s.Namespaces)+len(s.Postgres) > 0 {
		return true
	}
	return len(s.Services)+len(s.Databases) == 0 &&
		slices.ContainsFunc(s.Vaults, func(v resource.Vault) bool { return v.Namespace == resource.GlobalNamespace })
}

// cloud checks what the cloud manifest holds.
func (c *checker) cloud() {
	s := c.set
	if len(s.Clusters) == 0 {
		c.errs = append(c.errs, fmt.Errorf("%s:1: the cloud manifest needs one cluster", c.file))
	}
	clusters := map[string]bool{}
	for i, r := range s.Clusters {
		clusters[r.Name] = true
		if i > 0 {
			c.fail(r.Source, ref("", resource.KindCluster, r.Name), "the cloud manifest holds one cluster only", "kind")
		}
	}
	for _, r := range s.Namespaces {
		id := ref("", resource.KindNamespace, r.Name)
		if reserved(r.Name) || r.Name != "" && clusters[r.Name] {
			c.fail(r.Source, id, "the name is reserved", "name")
		}
		if r.Manifest != "" && r.Manifest == c.id {
			c.fail(r.Source, id, "is the cloud manifest's own id", "manifest")
		}
	}
	c.repositories()
	for _, r := range s.Services {
		c.fail(r.Source, ref(r.Namespace, resource.KindService, r.Name), "the cloud manifest holds no service", "kind")
	}
	for _, r := range s.Databases {
		c.fail(r.Source, ref(r.Namespace, resource.KindDatabase, r.Name), "the cloud manifest holds no database", "kind")
	}
	for _, r := range s.Vaults {
		if r.Namespace != "" && r.Namespace != resource.GlobalNamespace {
			c.fail(r.Source, ref(r.Namespace, resource.KindVault, ""), "the cloud manifest holds the vault of global only", "namespace")
		}
	}
}

// repositories checks that the namespaces of one manifest id name one repository,
// and that a repository serves one manifest id.
func (c *checker) repositories() {
	byManifest := map[string]resource.Namespace{}
	byRepository := map[string]resource.Namespace{} // keyed in lower case
	for _, r := range c.set.Namespaces {
		if r.Manifest == "" || !resource.RepositoryPattern.MatchString(r.Repository) {
			continue // already reported
		}
		id := ref("", resource.KindNamespace, r.Name)
		repository := strings.ToLower(r.Repository)
		if first, ok := byManifest[r.Manifest]; !ok {
			byManifest[r.Manifest] = r
		} else if !strings.EqualFold(first.Repository, r.Repository) {
			c.fail(r.Source, id, fmt.Sprintf("the manifest id names another repository at %s:%d", first.File, first.LineOf("repository")), "repository")
		}
		if first, ok := byRepository[repository]; !ok {
			byRepository[repository] = r
		} else if first.Manifest != r.Manifest {
			c.fail(r.Source, id, fmt.Sprintf("the repository serves another manifest id at %s:%d", first.File, first.LineOf("manifest")), "repository")
		}
	}
}

// infra checks where the resources of an infra manifest are.
func (c *checker) infra() {
	check := func(src resource.Source, namespace, kind, name string) {
		switch {
		case namespace == resource.GlobalNamespace:
			c.fail(src, ref(namespace, kind, name), "global belongs to the cloud manifest", "namespace")
		case reserved(namespace):
			c.fail(src, ref(namespace, kind, name), "the namespace is reserved", "namespace")
		}
	}
	for _, r := range c.set.Services {
		check(r.Source, r.Namespace, resource.KindService, r.Name)
	}
	for _, r := range c.set.Databases {
		check(r.Source, r.Namespace, resource.KindDatabase, r.Name)
	}
	for _, r := range c.set.Vaults {
		check(r.Source, r.Namespace, resource.KindVault, "")
	}
}

func reserved(namespace string) bool {
	return slices.Contains(reservedNamespaces, namespace) || strings.HasPrefix(namespace, "kube-")
}

// unique checks that a name is used once per namespace and kind, and that a
// namespace has one vault.
func (c *checker) unique() {
	first := map[string]resource.Source{}
	check := func(src resource.Source, namespace, kind, name, field string) {
		key := namespace + "/" + kind + "/" + name
		if at, ok := first[key]; ok {
			c.fail(src, ref(namespace, kind, name), fmt.Sprintf("already declared at %s:%d", at.File, at.Line), field)
			return
		}
		first[key] = src
	}
	named := func(src resource.Source, namespace, kind, name string) {
		if name != "" {
			check(src, namespace, kind, name, "name")
		}
	}
	for _, r := range c.set.Namespaces {
		named(r.Source, "", resource.KindNamespace, r.Name)
	}
	for _, r := range c.set.Postgres {
		named(r.Source, r.Namespace, resource.KindPostgres, r.Name)
	}
	for _, r := range c.set.Databases {
		named(r.Source, r.Namespace, resource.KindDatabase, r.Name)
	}
	for _, r := range c.set.Services {
		named(r.Source, r.Namespace, resource.KindService, r.Name)
	}
	for _, r := range c.set.Vaults {
		if r.Namespace != "" {
			check(r.Source, r.Namespace, resource.KindVault, "", "namespace")
		}
	}
}

// references checks that what a reference names exists, where its target belongs
// in this manifest.
func (c *checker) references() {
	declared := map[string]bool{}
	for _, r := range c.set.Postgres {
		declared[ref(resource.GlobalNamespace, resource.KindPostgres, r.Name)] = true
	}
	for _, r := range c.set.Databases {
		declared[ref(r.Namespace, resource.KindDatabase, r.Name)] = true
	}
	for _, r := range c.set.Services {
		declared[ref(r.Namespace, resource.KindService, r.Name)] = true
	}

	const missing = "no such resource in this manifest"
	for _, r := range c.set.Namespaces {
		for i, target := range r.GlobalResources {
			if sharedPattern.MatchString(target) && !declared[target] {
				c.fail(r.Source, ref("", resource.KindNamespace, r.Name), missing, "global_resources", strconv.Itoa(i))
			}
		}
	}
	for _, r := range c.set.Services {
		id := ref(r.Namespace, resource.KindService, r.Name)
		for i, g := range r.Grants {
			m := databasePattern.FindStringSubmatch(g.Resource)
			switch {
			case m == nil: // already reported
			case m[1] != r.Namespace:
				c.fail(r.Source, id, "want a database in the service's own namespace", "grants", strconv.Itoa(i), "resource")
			case !declared[g.Resource]:
				c.fail(r.Source, id, missing, "grants", strconv.Itoa(i), "resource")
			}
		}
		for i, caller := range r.AllowedServices {
			m := servicePattern.FindStringSubmatch(caller)
			switch {
			case m == nil:
				c.fail(r.Source, id, "want <namespace>/service/<name>", "allowed_services", strconv.Itoa(i))
			case m[1] != r.Namespace:
				c.fail(r.Source, id, "want a service in the service's own namespace", "allowed_services", strconv.Itoa(i))
			case !declared[caller]:
				c.fail(r.Source, id, missing, "allowed_services", strconv.Itoa(i))
			}
		}
	}
}

// services checks the paths, rate limits, grants and environment of each service,
// and that services sharing a domain share no public path: a request must have one
// destination.
func (c *checker) services() {
	public := make([][]pathglob.Pattern, len(c.set.Services))
	for i, r := range c.set.Services {
		id := ref(r.Namespace, resource.KindService, r.Name)
		public[i] = c.paths(r, id)
		c.environment(r, id)
		for j, other := range c.set.Services[:i] {
			if !slices.ContainsFunc(r.Domains, func(d string) bool { return slices.Contains(other.Domains, d) }) {
				continue
			}
			for k, p := range public[i] {
				if slices.ContainsFunc(public[j], p.Overlaps) {
					c.fail(r.Source, id, "overlaps a public path of "+ref(other.Namespace, resource.KindService, other.Name)+", which shares a domain", "public_paths", strconv.Itoa(k))
				}
			}
		}
	}
}

// globs parses the path globs of a list field, each at field.<index>.<rest>. It
// returns none unless all are valid, so that no check runs on part of a list.
func (c *checker) globs(src resource.Source, id string, paths []string, field string, rest ...string) (globs []pathglob.Pattern, ok bool) {
	ok = true
	for i, path := range paths {
		p, err := pathglob.Parse(path)
		if err != nil {
			// The error of Parse quotes the path.
			c.fail(src, id, "want an absolute path of [A-Za-z0-9._-] and *, such as /v1/users/*, or a subtree such as /v1/**",
				append([]string{field, strconv.Itoa(i)}, rest...)...)
			ok = false
		}
		globs = append(globs, p)
	}
	if !ok {
		return nil, false
	}
	return globs, true
}

// paths checks what a service exposes: public_paths to the internet, internal_paths
// to allowed_services only. It returns the public globs.
func (c *checker) paths(r resource.Service, id string) []pathglob.Pattern {
	if len(r.InternalPaths) > 0 && len(r.AllowedServices) == 0 {
		c.fail(r.Source, id, "needs allowed_services", "internal_paths")
	}
	if len(r.AllowedServices) > 0 && len(r.InternalPaths) == 0 {
		c.fail(r.Source, id, "needs internal_paths", "allowed_services")
	}
	public, publicOK := c.globs(r.Source, id, r.PublicPaths, "public_paths")
	internal, _ := c.globs(r.Source, id, r.InternalPaths, "internal_paths")
	for i, p := range internal {
		if j := slices.IndexFunc(public, p.Overlaps); j >= 0 {
			c.fail(r.Source, id, fmt.Sprintf("overlaps public_paths.%d", j), "internal_paths", strconv.Itoa(i))
		}
	}

	var limited []string
	for _, l := range r.RateLimits {
		limited = append(limited, l.Path)
	}
	limits, _ := c.globs(r.Source, id, limited, "rate_limits", "path")
	for i, p := range limits {
		if publicOK && !slices.ContainsFunc(public, p.Within) {
			c.fail(r.Source, id, "is not inside one of public_paths", "rate_limits", strconv.Itoa(i), "path")
		}
		// Limits may nest, and the innermost applies. Any other overlap leaves a
		// request with no one limit.
		if j := slices.IndexFunc(limits[:i], func(o pathglob.Pattern) bool {
			return p.Overlaps(o) && p.Within(o) == o.Within(p)
		}); j >= 0 {
			c.fail(r.Source, id, fmt.Sprintf("overlaps rate_limits.%d, and neither path is the more specific", j), "rate_limits", strconv.Itoa(i), "path")
		}
	}
	return public
}

// environment checks the variables a service receives, from its environment and
// from the outputs of its grants.
func (c *checker) environment(r resource.Service, id string) {
	used := map[string]bool{}
	name := func(name string, path ...string) {
		switch {
		case !envNamePattern.MatchString(name):
			c.fail(r.Source, id, "want a name of letters, digits and _, not starting with a digit", path...)
		case strings.HasPrefix(name, reservedEnvPrefix):
			c.fail(r.Source, id, "names starting with "+reservedEnvPrefix+" are reserved", path...)
		case used[name]:
			c.fail(r.Source, id, "the name is already used by environment or another grant", path...)
		}
		used[name] = true
	}
	for _, key := range slices.Sorted(maps.Keys(r.Environment)) {
		name(key, "environment", key)
		// An env: with no name is already reported.
		if v, ok, err := yamldoc.ParseKey(yamldoc.EnvScheme, r.Environment[key]); ok && err == nil && !envNamePattern.MatchString(v) {
			c.fail(r.Source, id, "want env:NAME, a name of letters, digits and _, not starting with a digit", "environment", key)
		}
	}
	granted := map[string]bool{}
	for i, g := range r.Grants {
		at := strconv.Itoa(i)
		if g.Resource != "" && granted[g.Resource] {
			c.fail(r.Source, id, "the service already has a grant on this database", "grants", at, "resource")
		}
		granted[g.Resource] = true
		for _, key := range slices.Sorted(maps.Keys(g.Outputs)) {
			name(key, "grants", at, "outputs", key)
			// The error of ParseTemplate quotes the template.
			t, err := granttemplate.ParseTemplate(g.Outputs[key])
			fields := t.Fields()
			if err != nil || len(fields) == 0 ||
				slices.ContainsFunc(fields, func(f string) bool { return !slices.Contains(databaseFields, f) }) {
				c.fail(r.Source, id, "want a template of at least one of {"+strings.Join(databaseFields, "}, {")+"} and no other field",
					"grants", at, "outputs", key)
			}
		}
	}
}

// vaults checks that every vault:KEY is in the vault it is read from, and warns
// about the entries nothing reads.
func (c *checker) vaults() {
	entries := map[string]map[string]bool{} // namespace -> KEY -> read
	// unreadable are the namespaces with a vault whose entries did not decode,
	// which is already reported.
	unreadable := map[string]bool{}
	for _, v := range c.set.Vaults {
		if v.Secrets == nil {
			unreadable[v.Namespace] = true
		}
		if entries[v.Namespace] == nil {
			entries[v.Namespace] = map[string]bool{}
		}
		for key := range v.Secrets {
			entries[v.Namespace][key] = false
		}
	}
	use := func(src resource.Source, id, namespace, value string, path ...string) {
		key, ok, err := yamldoc.ParseKey(yamldoc.VaultScheme, value)
		// An empty or malformed reference or namespace is already reported.
		if !ok || err != nil || !namePattern.MatchString(namespace) || unreadable[namespace] {
			return
		}
		if _, found := entries[namespace][key]; !found {
			c.fail(src, id, "no such entry in the vault of namespace "+namespace, path...)
			return
		}
		entries[namespace][key] = true
	}
	for _, r := range c.set.Clusters {
		id := ref("", resource.KindCluster, r.Name)
		use(r.Source, id, resource.GlobalNamespace, r.Backups.AccessKeyID, "backups", "access_key_id")
		use(r.Source, id, resource.GlobalNamespace, r.Backups.SecretAccessKey, "backups", "secret_access_key")
	}
	for _, r := range c.set.Services {
		id := ref(r.Namespace, resource.KindService, r.Name)
		for _, name := range slices.Sorted(maps.Keys(r.Environment)) {
			use(r.Source, id, r.Namespace, r.Environment[name], "environment", name)
		}
	}
	for _, v := range c.set.Vaults {
		for _, key := range slices.Sorted(maps.Keys(v.Secrets)) {
			if !entries[v.Namespace][key] {
				c.warnings = append(c.warnings, fmt.Sprintf("%s:%d: %s: secrets.%s: nothing reads this entry",
					v.File, v.LineOf("secrets", key), ref(v.Namespace, resource.KindVault, ""), yamldoc.PlainName(key)))
			}
		}
	}
}
