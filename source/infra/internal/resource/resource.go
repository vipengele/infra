// Package resource turns the documents of a manifest into one type per kind
// (ADR 0048) and checks the shape and format of each on its own. Checks across
// resources belong to the caller. No error quotes a value from a file.
//
// The JSON schemas in source/infra/schemas describe the same documents to
// editors, and are kept in step with these types.
package resource

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// The kinds of resource.
const (
	KindCluster   = "cluster"
	KindNamespace = "namespace"
	KindPostgres  = "postgres"
	KindDatabase  = "database"
	KindVault     = "vault"
	KindService   = "service"
)

// GlobalNamespace is the namespace that holds the database servers.
const GlobalNamespace = "global"

// Source is where a resource is written.
type Source struct {
	File string
	Line int // the line the document starts on
	Doc  yamldoc.Document
}

// LineOf returns the line of the field at path, in the segments
// yamldoc.Document.LineOf takes. An absent field is on the line of its nearest
// present parent.
func (s Source) LineOf(path ...string) int {
	for ; len(path) > 0; path = path[:len(path)-1] {
		if n, ok := s.Doc.LineOf(path...); ok {
			return n
		}
	}
	return s.Line
}

func (s *Source) source() *Source { return s }

// Set holds the resources of a manifest by kind, each in the order given.
type Set struct {
	Clusters   []Cluster
	Namespaces []Namespace
	Postgres   []Postgres
	Databases  []Database
	Vaults     []Vault
	Services   []Service
}

type resource interface {
	source() *Source
	// id is the resource's reference, as far as its names are well formed.
	id() string
	check(*checker)
}

// Parse reads every resource and checks it. The error joins every problem found,
// each naming a file, a line and a resource, and the Set holds whatever could be
// read despite them.
func Parse(resources []manifest.Resource) (Set, error) {
	var s Set
	var errs []error
	for _, r := range resources {
		var v resource
		switch r.Kind {
		case KindCluster:
			v = add(&s.Clusters, Cluster{})
		case KindNamespace:
			v = add(&s.Namespaces, Namespace{})
		case KindPostgres:
			v = add(&s.Postgres, Postgres{Protect: true})
		case KindDatabase:
			v = add(&s.Databases, Database{Protect: true})
		case KindVault:
			v = add(&s.Vaults, Vault{})
		case KindService:
			v = add(&s.Services, Service{})
		default:
			// The kind is not quoted: it may be any text.
			errs = append(errs, fmt.Errorf("%s:%d: unknown kind", r.File, r.Line))
			continue
		}
		*v.source() = Source{File: r.File, Line: r.Line, Doc: r.Doc}
		err := r.Doc.DecodeStrict(v)
		c := &checker{src: *v.source(), id: v.id(), undecoded: map[int]bool{}}
		if err != nil {
			c.decodeFailed(err)
		}
		v.check(c)
		errs = append(errs, c.errs...)
	}
	return s, errors.Join(errs...)
}

// add appends v and returns its place in list, valid until the next append.
func add[T any](list *[]T, v T) *T {
	*list = append(*list, v)
	return &(*list)[len(*list)-1]
}

var (
	decodeMessage = regexp.MustCompile(`line (\d+): (.*)`)
	unknownField  = regexp.MustCompile(`^field (.*) not found in type .*$`)
)

type checker struct {
	src Source
	id  string
	// undecoded holds the lines of decoding errors. A field there is left at its
	// zero value, so checking it would report a second, misleading error.
	undecoded map[int]bool
	errs      []error
}

func (c *checker) report(line int, message string) {
	c.errs = append(c.errs, fmt.Errorf("%s:%d: %s: %s", c.src.File, line, c.id, message))
}

// decodeFailed reports each problem of a decoding error on its own line.
func (c *checker) decodeFailed(err error) {
	found := decodeMessage.FindAllStringSubmatch(err.Error(), -1)
	if found == nil {
		c.report(c.src.Line, err.Error())
	}
	for _, m := range found {
		line, _ := strconv.Atoi(m[1])
		c.undecoded[line] = true
		c.report(line, unknownField.ReplaceAllString(m[2], "unknown field $1"))
	}
}

// fail reports a problem with the field at the dotted path.
func (c *checker) fail(field, message string) {
	c.failAt(strings.Split(field, "."), message)
}

// failAt is fail for a path whose keys may themselves hold dots. A key that an
// error may not quote shows as ?.
func (c *checker) failAt(path []string, message string) {
	if line := c.src.LineOf(path...); !c.undecoded[line] {
		shown := make([]string, len(path))
		for i, key := range path {
			shown[i] = yamldoc.PlainName(key)
		}
		c.report(line, strings.Join(shown, ".")+": "+message)
	}
}

func (c *checker) required(field, value string) bool {
	if value == "" {
		c.fail(field, "is required")
	}
	return value != ""
}

// match checks a required value against pattern, described by want.
func (c *checker) match(field, value string, pattern *regexp.Regexp, want string) {
	if c.required(field, value) && !pattern.MatchString(value) {
		c.fail(field, "want "+want)
	}
}

// nullBlock reports each required field of an optional block whose key is written
// with no value. Such a block decodes as an absent one, and would be silently
// defaulted or skipped.
func (c *checker) nullBlock(block string, required ...string) {
	if _, ok := c.src.Doc.LineOf(block); !ok {
		return
	}
	for _, field := range required {
		c.fail(block+"."+field, "is required")
	}
}

// nullItems reports each item of a list field that is written with no value, and
// whether there is one. Decoding drops such an item, so the indexes of the decoded
// list are then not those of the source, and a check by index would read or name
// the wrong item.
func (c *checker) nullItems(field string) bool {
	found := false
	for i := 0; ; i++ {
		at := []string{field, strconv.Itoa(i)}
		line, ok := c.src.Doc.LineOf(at...)
		if !ok {
			return found
		}
		if item, ok := c.src.Doc.At(at...); ok && item.IsNull() {
			found = true
			c.failAt(at, "is required")
			c.undecoded[line] = true
		}
	}
}

// whole reports whether the number at the dotted field, if present, is written as
// an integer, which decoding into an int does not require: it truncates a float.
func (c *checker) whole(field string) bool {
	if s, ok := c.src.Doc.At(strings.Split(field, ".")...); ok && !s.IsInt() {
		c.fail(field, "want a whole number")
		return false
	}
	return true
}

// strings checks that every value of the mapping at path is written as a string,
// which decoding into a string does not: it takes a number or a boolean too.
func (c *checker) strings(values map[string]any, check func(path []string, value string), path ...string) {
	for _, key := range slices.Sorted(maps.Keys(values)) {
		at := append(slices.Clone(path), key)
		if value, ok := values[key].(string); ok {
			check(at, value)
		} else {
			c.failAt(at, "want a string")
		}
	}
}

// RepositoryPattern matches a GitHub repository, written owner/name.
var RepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9][-A-Za-z0-9]*/[-A-Za-z0-9._]+$`)

var (
	// namePattern is a DNS label, so that a name can name a cluster object and
	// never holds the `/` of a reference.
	namePattern     = regexp.MustCompile(`^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	ulidPattern     = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)
	domainPattern   = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?\.)+[a-z]([-a-z0-9]{0,61}[a-z0-9])?$`)
	quantityPattern = regexp.MustCompile(`^[1-9][0-9]*(Mi|Gi)$`)
	cpuPattern      = regexp.MustCompile(`^([0-9]+m|[0-9]+(\.[0-9]+)?)$`)
	keepPattern     = regexp.MustCompile(`^[1-9][0-9]*d$`)
	versionPattern  = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	globalPattern   = reference(GlobalNamespace, `[a-z]+`)
	serverPattern   = reference(GlobalNamespace, KindPostgres)
	databasePattern = reference(`[a-z][-a-z0-9]*`, KindDatabase)
)

// reference matches <namespace>/<kind>/<name>.
func reference(namespace, kind string) *regexp.Regexp {
	return regexp.MustCompile(`^` + namespace + `/` + kind + `/[a-z][-a-z0-9]*$`)
}

const (
	wantName     = "a name of lower-case letters, digits and `-`, starting with a letter, at most 63 long"
	wantQuantity = "a whole number of Mi or Gi"
	wantDomain   = "a lower-case domain name"

	wantRepository = "a GitHub repository as owner/name"
)

func (c *checker) name(field, value string) { c.match(field, value, namePattern, wantName) }

func (c *checker) quantity(field, value string) {
	c.match(field, value, quantityPattern, wantQuantity)
}

func (c *checker) cpu(value string) {
	if !cpuPattern.MatchString(value) || !strings.ContainsAny(value, "123456789") {
		c.fail("cpu", "want a number above zero, or millicores such as 500m")
	}
}

func (c *checker) domains(domains []string) {
	if c.nullItems("domains") {
		return
	}
	for i, d := range domains {
		c.match("domains."+strconv.Itoa(i), d, domainPattern, wantDomain)
	}
}

// id joins the parts of a reference, leaving out a namespace or a name that is
// absent or malformed.
func id(namespace, kind, name string) string {
	out := kind
	if namePattern.MatchString(namespace) {
		out = namespace + "/" + out
	}
	if namePattern.MatchString(name) {
		out += "/" + name
	}
	return out
}
