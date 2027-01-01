package yamldoc

import (
	"errors"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// quoted lists the yaml.v3 messages that echo text from the file, each with what
// is left of it once that text is cut. Any of it may be a secret: a value of the
// wrong type, or one that YAML takes for a tag, an alias or a nested mapping (an
// unquoted leading `!`, `*` or `{`). Names of keys and fields stay.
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

// redact returns a yaml.v3 error without the file's values. The result does not
// wrap err, which would carry them along.
func redact(err error) error {
	messages := []string{err.Error()}
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) {
		messages = append([]string{"yaml: unmarshal errors:"}, typeErr.Errors...)
	}
	// One message at a time, so that a pattern cannot span two of them.
	for i := range messages {
		for _, q := range quoted {
			messages[i] = q.pattern.ReplaceAllString(messages[i], q.keep)
		}
	}
	return errors.New(strings.Join(messages, "\n  "))
}
