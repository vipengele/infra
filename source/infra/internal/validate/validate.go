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

	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// reservedNamespaces are the names no namespace may take, beside kube-* and the
// cluster's name.
var reservedNamespaces = []string{resource.GlobalNamespace, "mgmt", "default", "traefik", "cert-manager", "linkerd", "cnpg-system"}

var (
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

// Validate checks the manifest whose entry file is at file. The error joins every
// problem found, each naming a file and a line. A warning does not make a
// manifest invalid.
func Validate(file string) (warnings []string, err error) {
	m, loadErr := manifest.Load(file)
	set, parseErr := resource.Parse(m.Resources)
	c := &checker{file: file, id: m.ID, set: set}
	if c.isCloud() {
		c.cloud()
	} else {
		c.infra()
	}
	c.unique()
	c.references()
	c.vaults()
	return c.warnings, errors.Join(loadErr, parseErr, errors.Join(c.errs...))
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

// fail reports a problem with the field at path of the resource called id.
func (c *checker) fail(src resource.Source, id, message string, path ...string) {
	c.errs = append(c.errs, fmt.Errorf("%s:%d: %s: %s: %s", src.File, src.LineOf(path...), id, strings.Join(path, "."), message))
}

func (c *checker) isCloud() bool {
	s := c.set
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
	// owned are the namespaces this manifest deploys into. One manifest owns a
	// namespace, so all that is in it is declared here.
	owned := map[string]bool{}
	for _, r := range c.set.Postgres {
		declared[ref(resource.GlobalNamespace, resource.KindPostgres, r.Name)] = true
	}
	for _, r := range c.set.Databases {
		declared[ref(r.Namespace, resource.KindDatabase, r.Name)] = true
		owned[r.Namespace] = true
	}
	for _, r := range c.set.Services {
		declared[ref(r.Namespace, resource.KindService, r.Name)] = true
		owned[r.Namespace] = true
	}
	for _, r := range c.set.Vaults {
		owned[r.Namespace] = true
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
			if m := databasePattern.FindStringSubmatch(g.Resource); m != nil && owned[m[1]] && !declared[g.Resource] {
				c.fail(r.Source, id, missing, "grants", strconv.Itoa(i), "resource")
			}
		}
		for i, caller := range r.AllowedServices {
			m := servicePattern.FindStringSubmatch(caller)
			switch {
			case m == nil:
				c.fail(r.Source, id, "want <namespace>/service/<name>", "allowed_services", strconv.Itoa(i))
			case owned[m[1]] && !declared[caller]:
				c.fail(r.Source, id, missing, "allowed_services", strconv.Itoa(i))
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
				c.warnings = append(c.warnings, fmt.Sprintf("%s:%d: %s: secrets.%q: nothing reads this entry",
					v.File, v.LineOf("secrets", key), ref(v.Namespace, resource.KindVault, ""), key))
			}
		}
	}
}
