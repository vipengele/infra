package yamldoc

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// errForm reports YAML that is valid but that the editor does not rewrite.
var errForm = errors.New("the YAML is written in a form that cannot be rewritten safely; edit the file by hand")

// A quoted scalar, from its opening quote to its closing one.
var (
	doubleQuoted = regexp.MustCompile(`(?s)^"(?:[^"\\]|\\.)*"`)
	singleQuoted = regexp.MustCompile(`^'(?:[^']|'')*'`)
)

// Bytes returns the whole file the document was parsed from.
func (d Document) Bytes() []byte { return d.src }

// SetEntry returns the whole file with one entry of the document's top-level
// mapping field set to value, which ends in a single newline. The entry is added
// after the others when it is absent. Every byte outside the entry is kept, apart
// from what an empty mapping needs to hold its first entry.
//
// The result is parsed again, and is an error unless the entry is the only
// difference. Anchors, aliases and tags in the document are errors too: a change
// to one entry could reach another through them.
func (d Document) SetEntry(field, key, value string) ([]byte, error) {
	e, err := d.editor(field)
	if err != nil {
		return nil, err
	}
	name, err := yaml.Marshal(key) // quotes a key such as null
	if err != nil {
		return nil, fmt.Errorf("edit %s: %w", d.path, err)
	}
	if err := e.set(key, strings.TrimSpace(string(name)), value); err != nil {
		return nil, fmt.Errorf("edit %s: %w", d.path, err)
	}
	return d.verified(e.src, field, key, &value)
}

// RemoveEntry returns the whole file without one entry of the document's
// top-level mapping field, under the rules of SetEntry. Comments on lines of their
// own stay. An absent entry is an error.
func (d Document) RemoveEntry(field, key string) ([]byte, error) {
	e, err := d.editor(field)
	if err != nil {
		return nil, err
	}
	if err := e.remove(key); err != nil {
		return nil, fmt.Errorf("edit %s: %w", d.path, err)
	}
	return d.verified(e.src, field, key, nil)
}

// editor changes one mapping field of a document in the file's bytes. The nodes
// give where things start, and the bytes give where they end. Offsets are those of
// the original bytes, so each edit is one splice, or several from the end backwards.
type editor struct {
	src   []byte
	lines []int // the offset each line starts at
	eol   string
	flow  bool // the document itself is written {in braces}
	field *yaml.Node
	value *yaml.Node // a mapping, or null
}

func (d Document) editor(field string) (*editor, error) {
	root := d.content()
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("edit %s: the document is not a mapping", d.path)
	}
	if shared(root) {
		return nil, fmt.Errorf("edit %s: the document uses an anchor, an alias or a tag: %w", d.path, errForm)
	}
	e := &editor{src: slices.Clone(d.src), eol: "\n", flow: root.Style&yaml.FlowStyle != 0}
	if i := pair(root, field); i >= 0 {
		e.field, e.value = root.Content[i], root.Content[i+1]
	}
	if e.value == nil || e.value.Kind != yaml.MappingNode && e.value.Tag != "!!null" {
		return nil, fmt.Errorf("edit %s: %s is not a mapping", d.path, field)
	}

	// The reader also ends a line at these, which would shift every later line.
	plain := bytes.ReplaceAll(d.src, []byte("\r\n"), []byte("\n"))
	if !utf8.Valid(d.src) || bytes.ContainsAny(plain, "\r\u0085\u2028\u2029") {
		return nil, fmt.Errorf("edit %s: want UTF-8 with LF or CRLF line ends", d.path)
	}
	// The reader's columns leave out a byte order mark.
	e.lines = []int{len(d.src) - len(bytes.TrimPrefix(d.src, []byte("\ufeff")))}
	for i, b := range d.src {
		if b == '\n' {
			e.lines = append(e.lines, i+1)
		}
	}
	if first, _, _ := bytes.Cut(d.src, []byte("\n")); bytes.HasSuffix(first, []byte("\r")) {
		e.eol = "\r\n"
	}
	return e, nil
}

// shared reports whether n or a node below it has an anchor, an alias or a tag.
func shared(n *yaml.Node) bool {
	return n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 ||
		slices.ContainsFunc(n.Content, shared)
}

// pair returns the index of key in the mapping's Content, or -1.
func pair(mapping *yaml.Node, key string) int {
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func (e *editor) set(key, name, value string) error {
	entries := e.value.Content
	inFlow := e.flow || e.value.Style&yaml.FlowStyle != 0 && len(entries) > 0

	if i := pair(e.value, key); i >= 0 {
		start, end, err := e.token(entries[i+1])
		if err != nil {
			return err
		}
		if inFlow {
			e.splice(start, end, e.gap(start)+strconv.Quote(value))
			return nil
		}
		_, next, indent, err := e.lineAfter(entries[i], entries[i+1])
		if err != nil {
			return err
		}
		// What follows the old value on its line is a comment.
		rest := e.restOfLine(end)
		e.splice(start, next, e.gap(start)+"|"+rest+e.eol+e.indented(value, indent))
		return nil
	}

	if inFlow {
		entry := name + ": " + strconv.Quote(value)
		start := e.offset(e.value)
		switch {
		case e.value.Kind != yaml.MappingNode:
			_, end, err := e.token(e.value)
			if err != nil {
				return err
			}
			e.splice(start, end, e.gap(start)+"{"+entry+"}")
		case len(entries) > 0:
			e.splice(start+1, start+1, entry+", ")
		default:
			e.splice(start+1, start+1, entry)
		}
		return nil
	}

	if len(entries) == 0 {
		start, end, err := e.token(e.value)
		if err != nil {
			return err
		}
		rest := e.restOfLine(end)
		_, next := e.line(end)
		start = len(bytes.TrimRight(e.src[:start], " "))
		column := e.field.Column + 1
		e.splice(start, next, rest+e.eol+strings.Repeat(" ", column)+name+": |"+e.eol+e.indented(value, column+2))
		return nil
	}

	last := len(entries) - 2
	at, end, _, err := e.lineAfter(entries[last], entries[last+1])
	if err != nil {
		return err
	}
	if bytes.HasSuffix(e.src[:end], []byte("\n")) {
		at = end
	} else {
		// Ending the file's last line could add a newline to the value on it, so the
		// entry goes above the last one and its comments. The field's own line, which is
		// not a comment, ends the search.
		for {
			above, _ := e.line(at - 1)
			if !bytes.HasPrefix(bytes.TrimLeft(e.src[above:at], " "), []byte("#")) {
				break
			}
			at = above
		}
	}
	column := entries[last].Column - 1
	e.splice(at, at, strings.Repeat(" ", column)+name+": |"+e.eol+e.indented(value, column+2))
	return nil
}

func (e *editor) remove(key string) error {
	i := pair(e.value, key)
	if i < 0 {
		return errors.New("no such entry")
	}
	name, value := e.value.Content[i], e.value.Content[i+1]

	if e.flow || e.value.Style&yaml.FlowStyle != 0 {
		start := e.offset(name)
		_, end, err := e.token(value)
		if err != nil {
			return err
		}
		spaces := func(at int) int { return at + len(e.src[at:]) - len(bytes.TrimLeft(e.src[at:], " ")) }
		if at := spaces(end); bytes.HasPrefix(e.src[at:], []byte(",")) {
			end = spaces(at + 1)
		} else if before := bytes.TrimRight(e.src[:start], " "); bytes.HasSuffix(before, []byte(",")) {
			start = len(before) - 1
		}
		e.splice(start, end, "")
		return nil
	}

	start, end, _, err := e.lineAfter(name, value)
	if err != nil {
		return err
	}
	e.splice(start, end, "")
	if len(e.value.Content) == 2 {
		// With no entry left the field would read as null.
		_, at, err := e.token(e.field)
		if err != nil {
			return err
		}
		colon := bytes.IndexByte(e.src[at:], ':')
		if colon < 0 {
			return errForm
		}
		e.splice(at+colon+1, at+colon+1, " {}")
	}
	return nil
}

func (e *editor) splice(start, end int, text string) {
	e.src = slices.Concat(e.src[:start], []byte(text), e.src[end:])
}

// offset returns where n starts. A column counts characters, not bytes.
func (e *editor) offset(n *yaml.Node) int {
	at := e.lines[n.Line-1]
	for range n.Column - 1 {
		_, size := utf8.DecodeRune(e.src[at:])
		at += size
	}
	return at
}

// line returns where the line holding the byte at starts and where the next one does.
func (e *editor) line(at int) (start, next int) {
	i, found := slices.BinarySearch(e.lines, at)
	if !found {
		i--
	}
	if i+1 < len(e.lines) {
		return e.lines[i], e.lines[i+1]
	}
	return e.lines[i], len(e.src)
}

// restOfLine returns what follows at on its line, without the line end.
func (e *editor) restOfLine(at int) string {
	_, next := e.line(at)
	return strings.TrimRight(string(e.src[at:next]), "\r\n")
}

// gap is the space a value needs after a colon that has none.
func (e *editor) gap(start int) string {
	if bytes.HasSuffix(e.src[:start], []byte(":")) {
		return " "
	}
	return ""
}

func (e *editor) indented(value string, column int) string {
	var out strings.Builder
	for line := range strings.Lines(value) {
		out.WriteString(strings.Repeat(" ", column) + strings.TrimSuffix(line, "\n") + e.eol)
	}
	return out.String()
}

// token returns the extent of a scalar or of an empty {}. That of a block scalar
// is its header, such as `|-`.
func (e *editor) token(n *yaml.Node) (start, end int, err error) {
	start = e.offset(n)
	text := e.src[start:]
	size := -1
	switch {
	case n.Kind == yaml.MappingNode && len(n.Content) == 0:
		// A comment inside the braces has no place to go.
		if inner := bytes.TrimLeft(bytes.TrimPrefix(text, []byte("{")), " \t\r\n"); bytes.HasPrefix(inner, []byte("}")) {
			size = len(text) - len(inner) + 1
		}
	case n.Kind != yaml.ScalarNode:
	case n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		size = len(text) - len(bytes.TrimLeft(text[1:], "+-0123456789"))
	case n.Style&yaml.DoubleQuotedStyle != 0:
		size = len(doubleQuoted.Find(text))
	case n.Style&yaml.SingleQuotedStyle != 0:
		size = len(singleQuoted.Find(text))
	case bytes.HasPrefix(text, []byte(n.Value)): // plain, and on one line
		size = len(n.Value)
	}
	if size < 0 {
		return start, end, errForm
	}
	return start, start + size, nil
}

// lineAfter returns where the lines of a block mapping's entry start and where
// the line after them does, and the indent for a block scalar in its place: that of
// the one there, so that a comment after it stays a comment. The blank lines and
// comments after a block scalar are not part of the entry.
func (e *editor) lineAfter(name, value *yaml.Node) (start, next, indent int, err error) {
	key := e.offset(name)
	start, _ = e.line(key)
	if len(bytes.TrimLeft(e.src[start:key], " ")) > 0 {
		return start, next, indent, errForm
	}
	header, end, err := e.token(value)
	if err != nil {
		return start, next, indent, err
	}
	_, next = e.line(end)
	if value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
		return start, next, name.Column + 1, nil
	}

	// Without a digit in the header, the first line that is not blank sets the indent.
	least, detected := name.Column, false
	if digit := strings.Trim(string(e.src[header+1:end]), "+-"); digit != "" {
		n, err := strconv.Atoi(digit)
		if err != nil {
			return start, next, indent, errForm
		}
		least, detected = name.Column-1+n, true
	}
	for at := next; at < len(e.src); {
		_, after := e.line(at)
		line := bytes.TrimRight(e.src[at:after], "\r\n")
		if spaces := len(line) - len(bytes.TrimLeft(line, " ")); spaces < len(line) {
			if spaces < least {
				break
			}
			if !detected {
				least, detected = spaces, true
			}
			next = after
		}
		at = after
	}
	if !detected {
		least = name.Column + 1
	}
	return start, next, least, nil
}

// verified returns out if its only difference from the document's file is the
// entry key of field, which holds value, or is absent when value is nil.
func (d Document) verified(out []byte, field, key string, value *string) ([]byte, error) {
	before, err := ParseAll(d.path, d.src)
	if err != nil {
		return nil, err
	}
	after, err := ParseAll(d.path, out)
	if err != nil || len(after) != len(before) {
		return nil, fmt.Errorf("edit %s: %w", d.path, errForm)
	}
	cut(before[d.index].content(), field, key)
	got := cut(after[d.index].content(), field, key)
	ok := got == nil && value == nil ||
		got != nil && value != nil && got.Kind == yaml.ScalarNode && got.Tag == "!!str" && got.Value == *value
	for i := range before {
		ok = ok && same(before[i].root, after[i].root)
	}
	if !ok {
		return nil, fmt.Errorf("edit %s: %w", d.path, errForm)
	}
	return out, nil
}

// cut removes the entry key from the mapping field of root and returns its value,
// nil when there is none. A null field becomes the empty mapping it stands for.
func cut(root *yaml.Node, field, key string) *yaml.Node {
	i := pair(root, field)
	if i < 0 {
		return nil
	}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Content: root.Content[i+1].Content}
	root.Content[i+1] = mapping
	at := pair(mapping, key)
	if at < 0 {
		return nil
	}
	value := mapping.Content[at+1]
	mapping.Content = slices.Delete(mapping.Content, at, at+2)
	return value
}

// same reports whether two trees hold the same, wherever they are in their files.
func same(a, b *yaml.Node) bool {
	return a.Kind == b.Kind && a.Style == b.Style && a.Tag == b.Tag && a.Value == b.Value &&
		a.Anchor == b.Anchor && slices.EqualFunc(a.Content, b.Content, same)
}
