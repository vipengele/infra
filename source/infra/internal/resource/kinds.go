package resource

import (
	"strconv"
	"strings"

	"go.vipengele.org/infra/v6/internal/pathglob"
	"go.vipengele.org/infra/v6/internal/secretstore"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// RateLimit is a limit on the requests of a caller.
type RateLimit struct {
	RequestsPerSecond int `yaml:"requests_per_second"`
	Burst             int `yaml:"burst"`
}

func (c *checker) rateLimit(field string, l RateLimit) {
	if c.whole(field+".requests_per_second") && l.RequestsPerSecond < 1 {
		c.fail(field+".requests_per_second", "want a whole number above zero")
	}
	if c.whole(field+".burst") && l.Burst < 1 {
		c.fail(field+".burst", "want a whole number above zero")
	}
}

func (c *checker) rateLimits(limits []PathRateLimit) {
	if c.nullItems("rate_limits") {
		return
	}
	for i, l := range limits {
		at := "rate_limits." + strconv.Itoa(i)
		c.required(at+".path", l.Path)
		c.rateLimit(at, l.RateLimit)
	}
}

// Cluster is the `kind: cluster` resource.
type Cluster struct {
	Source     `yaml:"-"`
	Kind       string  `yaml:"kind"`
	Name       string  `yaml:"name"`
	BaseDomain string  `yaml:"base_domain"`
	MinVersion string  `yaml:"min_version"` // the oldest vpg-infra meant to deploy the cluster, or empty
	Backups    Backups `yaml:"backups"`
	// DefaultRateLimit is never nil after Parse.
	DefaultRateLimit *RateLimit `yaml:"default_rate_limit"`
}

// Backups is the object store that holds database backups. The two keys are
// `vault:KEY` entries of the global vault.
type Backups struct {
	Endpoint        string `yaml:"endpoint"`
	Bucket          string `yaml:"bucket"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
}

// Host is the name at which the cluster's node answers.
func (r *Cluster) Host() string { return r.Name + "." + r.BaseDomain }

func (r *Cluster) id() string { return id("", KindCluster, r.Name) }

func (r *Cluster) check(c *checker) {
	c.name("name", r.Name)
	c.match("base_domain", r.BaseDomain, domainPattern, wantDomain)
	if _, ok := c.src.Doc.LineOf("min_version"); ok {
		c.match("min_version", r.MinVersion, versionPattern, "a version as vX.Y.Z")
	}
	c.required("backups.endpoint", r.Backups.Endpoint)
	c.required("backups.bucket", r.Backups.Bucket)
	for _, key := range []struct{ field, value string }{
		{"backups.access_key_id", r.Backups.AccessKeyID},
		{"backups.secret_access_key", r.Backups.SecretAccessKey},
	} {
		if !c.required(key.field, key.value) {
			continue
		}
		if name, ok, err := yamldoc.ParseKey(yamldoc.VaultScheme, key.value); !ok || err != nil || name == "" {
			c.fail(key.field, "want vault:KEY")
		}
	}
	if r.DefaultRateLimit == nil {
		c.nullBlock("default_rate_limit", "requests_per_second", "burst")
		r.DefaultRateLimit = &RateLimit{RequestsPerSecond: 20, Burst: 40}
		return
	}
	c.rateLimit("default_rate_limit", *r.DefaultRateLimit)
}

// Namespace is the `kind: namespace` resource.
type Namespace struct {
	Source   `yaml:"-"`
	Kind     string `yaml:"kind"`
	Name     string `yaml:"name"`
	Manifest string `yaml:"manifest"` // the id of the manifest that may deploy into it
	// Repository is the GitHub repository, owner/name, of that manifest.
	Repository          string   `yaml:"repository"`
	ReleaseRepositories []string `yaml:"release_repositories"`
	Memory              string   `yaml:"memory"`
	CPU                 string   `yaml:"cpu"`
	GlobalResources     []string `yaml:"global_resources"`
	Domains             []string `yaml:"domains"`
	// MaxRateLimit is nil when the cluster's default limit is the maximum.
	MaxRateLimit *RateLimit `yaml:"max_rate_limit"`
}

func (r *Namespace) id() string { return id("", KindNamespace, r.Name) }

func (r *Namespace) check(c *checker) {
	c.name("name", r.Name)
	c.match("manifest", r.Manifest, ulidPattern, "a ULID in upper case")
	c.match("repository", r.Repository, RepositoryPattern, wantRepository)
	c.repositories("release_repositories", r.ReleaseRepositories)
	c.quantity("memory", r.Memory)
	if c.required("cpu", r.CPU) {
		c.cpu(r.CPU)
	}
	if !c.nullItems("global_resources") {
		for i, ref := range r.GlobalResources {
			c.match("global_resources."+strconv.Itoa(i), ref, globalPattern, "global/<kind>/<name>")
		}
	}
	c.domains(r.Domains)
	if r.MaxRateLimit != nil {
		c.rateLimit("max_rate_limit", *r.MaxRateLimit)
	} else {
		c.nullBlock("max_rate_limit", "requests_per_second", "burst")
	}
}

// repositories checks a list of repositories, none listed twice. GitHub compares
// their names ignoring case.
func (c *checker) repositories(field string, repositories []string) {
	if c.nullItems(field) {
		return
	}
	listed := map[string]bool{}
	for i, r := range repositories {
		at := field + "." + strconv.Itoa(i)
		c.match(at, r, RepositoryPattern, wantRepository)
		if key := strings.ToLower(r); RepositoryPattern.MatchString(r) {
			if listed[key] {
				c.fail(at, "is listed twice")
			}
			listed[key] = true
		}
	}
}

// Postgres is the `kind: postgres` resource, a database server.
type Postgres struct {
	Source    `yaml:"-"`
	Kind      string  `yaml:"kind"`
	Name      string  `yaml:"name"`
	Namespace string  `yaml:"namespace"`
	Version   int     `yaml:"version"`
	Memory    string  `yaml:"memory"`
	Storage   string  `yaml:"storage"`
	Backup    *Backup `yaml:"backup"`
	Protect   bool    `yaml:"protect"` // true unless written false
}

// Backup is how long a server's backups are kept, as days: `30d`.
type Backup struct {
	Keep string `yaml:"keep"`
}

func (r *Postgres) id() string { return id(r.Namespace, KindPostgres, r.Name) }

func (r *Postgres) check(c *checker) {
	c.name("name", r.Name)
	if c.required("namespace", r.Namespace) && r.Namespace != GlobalNamespace {
		c.fail("namespace", "a database server belongs to the global namespace")
	}
	if c.whole("version") && r.Version != 17 && r.Version != 18 {
		c.fail("version", "want 17 or 18")
	}
	c.quantity("memory", r.Memory)
	c.quantity("storage", r.Storage)
	if r.Backup != nil {
		c.match("backup.keep", r.Backup.Keep, keepPattern, "a number of days such as 30d")
	} else {
		c.nullBlock("backup", "keep")
	}
}

// Database is the `kind: database` resource.
type Database struct {
	Source    `yaml:"-"`
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
	Server    string `yaml:"server"`
	Protect   bool   `yaml:"protect"` // true unless written false
}

func (r *Database) id() string { return id(r.Namespace, KindDatabase, r.Name) }

func (r *Database) check(c *checker) {
	c.name("name", r.Name)
	c.name("namespace", r.Namespace)
	c.match("server", r.Server, serverPattern, "global/postgres/<name>")
}

// Vault is the `kind: vault` resource, the secrets of one namespace.
type Vault struct {
	Source    `yaml:"-"`
	Kind      string            `yaml:"kind"`
	Namespace string            `yaml:"namespace"`
	Recipient string            `yaml:"recipient"`
	Secrets   map[string]string `yaml:"secrets"` // KEY -> armored age ciphertext
}

func (r *Vault) id() string { return id(r.Namespace, KindVault, "") }

func (r *Vault) check(c *checker) {
	c.name("namespace", r.Namespace)
	// The parse error is dropped: it may quote a private key pasted here.
	if c.required("recipient", r.Recipient) && secretstore.ParseRecipient(r.Recipient) != nil {
		c.fail("recipient", "want an age public key (age1...)")
	}
	if r.Secrets == nil {
		c.fail("secrets", "is required")
	}
	var raw struct {
		Secrets map[string]any `yaml:"secrets"`
	}
	_ = r.Doc.Decode(&raw) // a decoding error is already reported
	c.strings(raw.Secrets, func(path []string, value string) {
		if !armored(value) {
			c.failAt(path, "want an armored age ciphertext")
		}
	}, "secrets")
}

// armored reports whether s is an armor block that holds an age file.
func armored(s string) bool {
	// The error is dropped: it may quote the value.
	return secretstore.CheckCiphertext(s) == nil
}

// Service is the `kind: service` resource.
type Service struct {
	Source    `yaml:"-"`
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
	Port      int    `yaml:"port"`
	// HealthPath is an exact path, not a glob.
	HealthPath string `yaml:"health_path"`
	Memory     string `yaml:"memory"`
	CPU        string `yaml:"cpu"`
	// Environment values are literals, `env:NAME` or `vault:KEY`.
	Environment     map[string]string `yaml:"environment"`
	Domains         []string          `yaml:"domains"`
	PublicPaths     []string          `yaml:"public_paths"`
	InternalPaths   []string          `yaml:"internal_paths"`
	AllowedServices []string          `yaml:"allowed_services"`
	RateLimits      []PathRateLimit   `yaml:"rate_limits"`
	Grants          []Grant           `yaml:"grants"`
}

// PathRateLimit is the limit on the requests to one path.
type PathRateLimit struct {
	Path      string `yaml:"path"`
	RateLimit `yaml:",inline"`
}

// Grant is a service's permissioned access to a database.
type Grant struct {
	Resource   string            `yaml:"resource"`
	Permission string            `yaml:"permission"`
	Outputs    map[string]string `yaml:"outputs"` // environment name -> template
}

func (r *Service) id() string { return id(r.Namespace, KindService, r.Name) }

func (r *Service) check(c *checker) {
	c.name("name", r.Name)
	c.name("namespace", r.Namespace)
	if c.whole("port") && (r.Port < 1 || r.Port > 65535) {
		c.fail("port", "want a port from 1 to 65535")
	}
	if c.required("health_path", r.HealthPath) && pathglob.CheckExact(r.HealthPath) != nil {
		c.fail("health_path", "want an exact absolute path such as /healthz")
	}
	c.quantity("memory", r.Memory)
	if r.CPU != "" {
		c.cpu(r.CPU)
	}
	c.domains(r.Domains)
	for _, field := range []string{"public_paths", "internal_paths", "allowed_services"} {
		c.nullItems(field)
	}
	c.rateLimits(r.RateLimits)

	var raw struct {
		Environment map[string]any `yaml:"environment"`
	}
	_ = r.Doc.Decode(&raw) // a decoding error is already reported
	c.strings(raw.Environment, func(path []string, value string) {
		for _, scheme := range []string{yamldoc.EnvScheme, yamldoc.VaultScheme} {
			// The error of ParseKey quotes the value.
			if _, _, err := yamldoc.ParseKey(scheme, value); err != nil {
				c.failAt(path, "want a name after "+scheme)
			}
		}
	}, "environment")
	c.grants(r)
}

func (c *checker) grants(r *Service) {
	if c.nullItems("grants") {
		return
	}
	for i, g := range r.Grants {
		at := "grants." + strconv.Itoa(i)
		c.match(at+".resource", g.Resource, databasePattern, "<namespace>/database/<name>")
		if c.required(at+".permission", g.Permission) && g.Permission != "ro" && g.Permission != "rw" {
			c.fail(at+".permission", "want ro or rw")
		}
		if len(g.Outputs) == 0 {
			c.fail(at+".outputs", "is required")
		}
	}
	var raw struct {
		Grants []struct {
			Outputs map[string]any `yaml:"outputs"`
		} `yaml:"grants"`
	}
	_ = r.Doc.Decode(&raw) // a decoding error is already reported
	for i, g := range raw.Grants {
		c.strings(g.Outputs, func([]string, string) {}, "grants", strconv.Itoa(i), "outputs")
	}
}
