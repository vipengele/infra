// Package granttemplate parses the outputs templates of a grant: a service's
// declared, permissioned access to a resource (ADR-0025). A template composes
// literal text with the {FIELD} placeholders of the fields the resource publishes.
package granttemplate

import (
	"fmt"
	"regexp"
	"strings"
)

// fieldNameRE matches a well-formed {FIELD} placeholder name.
var fieldNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// segment is one piece of a parsed template: either literal text (literal set) or
// a {field} placeholder (field set). Exactly one of the two is non-empty.
type segment struct {
	literal string
	field   string
}

// Template is a parsed outputs template — an ordered sequence of literal and
// {FIELD} placeholder segments. Braces are reserved for placeholders; a literal
// brace is not supported.
type Template struct {
	segments []segment
}

// ParseTemplate parses an outputs template into literal and placeholder segments,
// rejecting unbalanced braces and empty or malformed placeholder names.
func ParseTemplate(s string) (Template, error) {
	var segs []segment
	var lit strings.Builder
	for i := 0; i < len(s); {
		switch s[i] {
		case '{':
			rel := strings.IndexByte(s[i+1:], '}')
			if rel < 0 {
				return Template{}, fmt.Errorf("unbalanced '{' in template %q", s)
			}
			name := s[i+1 : i+1+rel]
			if !fieldNameRE.MatchString(name) {
				return Template{}, fmt.Errorf("invalid placeholder {%s} in template %q (want {FIELD})", name, s)
			}
			if lit.Len() > 0 {
				segs = append(segs, segment{literal: lit.String()})
				lit.Reset()
			}
			segs = append(segs, segment{field: name})
			i += rel + 2
		case '}':
			return Template{}, fmt.Errorf("unbalanced '}' in template %q", s)
		default:
			lit.WriteByte(s[i])
			i++
		}
	}
	if lit.Len() > 0 {
		segs = append(segs, segment{literal: lit.String()})
	}
	return Template{segments: segs}, nil
}

// Fields returns the placeholder field names referenced, in order, with
// duplicates preserved.
func (t Template) Fields() []string {
	var out []string
	for _, s := range t.segments {
		if s.field != "" {
			out = append(out, s.field)
		}
	}
	return out
}

// HasLiteral reports whether the template contains any literal (non-placeholder)
// text. A file-field template must have no literal text and exactly one
// placeholder (the field is a path, not a substring).
func (t Template) HasLiteral() bool {
	for _, s := range t.segments {
		if s.literal != "" {
			return true
		}
	}
	return false
}

// Interpolate substitutes each placeholder with its value from values, returning
// the composed string. It errors if a referenced field has no value.
func (t Template) Interpolate(values map[string]string) (string, error) {
	var b strings.Builder
	for _, s := range t.segments {
		if s.field == "" {
			b.WriteString(s.literal)
			continue
		}
		v, ok := values[s.field]
		if !ok {
			return "", fmt.Errorf("no value for field %q", s.field)
		}
		b.WriteString(v)
	}
	return b.String(), nil
}
