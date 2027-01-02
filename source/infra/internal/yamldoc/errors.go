package yamldoc

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// quoted lists the yaml.v3 messages that echo text from the file, each with what
// is left of it once that text is cut. Any of it may be a secret: a value of the
// wrong type, or one that YAML takes for a tag, an alias or a nested mapping (an
// unquoted leading `!`, `*` or `{`). Names of duplicated keys and unknown fields are
// not listed: redact keeps the plain ones.
var quoted = []struct {
	pattern *regexp.Regexp
	keep    string
}{
	{regexp.MustCompile(`(?s)cannot unmarshal .* into `), "cannot unmarshal value into "},
	{regexp.MustCompile(`(?s)cannot decode .* as a `), "cannot decode value as a "},
	{regexp.MustCompile(`(?s)invalid map key: .*`), "invalid map key"},
	{regexp.MustCompile(`(?s)unknown anchor '.*' referenced`), "unknown anchor referenced"},
	{regexp.MustCompile(`(?s)anchor '.*' value contains itself`), "anchor value contains itself"},
}

var (
	// duplicateKey is the yaml.v3 message that echoes a mapping key, Go-quoted.
	duplicateKey = regexp.MustCompile(`(?s)mapping key (.*) already defined at line `)
	// unknownField is the yaml.v3 message that echoes a field name as written.
	unknownField = regexp.MustCompile(`(?s)field (.*) not found in type `)
	plainName    = regexp.MustCompile(`^[-._A-Za-z0-9]+$`)
)

// PlainName returns name if an error may quote it, and ? if not: other text could
// forge lines of a CI log.
func PlainName(name string) string {
	if plainName.MatchString(name) {
		return name
	}
	return "?"
}

// redact returns a yaml.v3 error without the file's values, and with only plain
// field names and keys. The result does not wrap err, which would carry them along.
func redact(err error) error {
	messages := []string{err.Error()}
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) {
		messages = append([]string{"yaml: unmarshal errors:"}, typeErr.Errors...)
	}
	// One message at a time, so that a pattern cannot span two of them.
	for i := range messages {
		// Keys and field names come before quoted, whose patterns would otherwise cut
		// inside a name and leave its start behind, unchecked by PlainName.
		messages[i] = duplicateKey.ReplaceAllStringFunc(messages[i], func(m string) string {
			// A key that does not unquote is "", which PlainName hides.
			key, _ := strconv.Unquote(duplicateKey.FindStringSubmatch(m)[1])
			return "mapping key " + PlainName(key) + " already defined at line "
		})
		messages[i] = unknownField.ReplaceAllStringFunc(messages[i], func(m string) string {
			return "field " + PlainName(unknownField.FindStringSubmatch(m)[1]) + " not found in type "
		})
		for _, q := range quoted {
			messages[i] = q.pattern.ReplaceAllString(messages[i], q.keep)
		}
	}
	return errors.New(strings.Join(messages, "\n  "))
}
