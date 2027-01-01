package yamldoc

import (
	"strconv"

	"gopkg.in/yaml.v3"
)

// Line returns the line the document's content starts on, counted from the top of
// the file. It is 0 for an absent or empty file.
func (d Document) Line() int {
	if n := d.content(); n != nil {
		return n.Line
	}
	return 0
}

// LineOf returns the line of the field at path. Each segment is a mapping key or,
// in a list, the item's zero-based index ("services", "0", "name"). A mapping
// field is on its key's line, a list item on its own, and an empty path is the
// document itself. A field reached through an alias or a merge key is on the line
// where the anchored text writes it. The second result is false when the path is
// absent.
func (d Document) LineOf(path ...string) (int, bool) {
	name, _ := d.lookup(path)
	if name == nil {
		return 0, false
	}
	return name.Line, true
}

// content returns the document's top-level node, nil for an absent or empty file.
func (d Document) content() *yaml.Node {
	if d.root != nil && d.root.Kind == yaml.DocumentNode && len(d.root.Content) > 0 {
		return d.root.Content[0]
	}
	return d.root
}

// lookup walks path and returns the node that names the last field (its mapping
// key, or the list item itself) and the field's value. Both are nil when the path
// is absent.
func (d Document) lookup(path []string) (name, value *yaml.Node) {
	name = d.content()
	value = name
	for _, segment := range path {
		name, value = child(deref(value), segment, map[*yaml.Node]bool{})
		if name == nil {
			return nil, nil
		}
	}
	return name, value
}

// child is one step of lookup. A mapping's own keys win over merged ones, and an
// earlier merge source over a later one, as decoding has it. seen terminates a
// mapping that merges itself.
func child(node *yaml.Node, segment string, seen map[*yaml.Node]bool) (name, value *yaml.Node) {
	if node == nil || seen[node] {
		return nil, nil
	}
	seen[node] = true

	switch node.Kind {
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(segment); err == nil && i >= 0 && i < len(node.Content) {
			return node.Content[i], node.Content[i]
		}
	case yaml.MappingNode:
		var merges []*yaml.Node
		// A mapping's Content alternates key, value.
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, val := node.Content[i], node.Content[i+1]
			switch {
			case key.Tag == "!!merge":
				merges = append(merges, val)
			case key.Value == segment:
				return key, val
			}
		}
		for _, m := range merges {
			sources := []*yaml.Node{m}
			if s := deref(m); s != nil && s.Kind == yaml.SequenceNode {
				sources = s.Content
			}
			for _, source := range sources {
				if name, value = child(deref(source), segment, seen); name != nil {
					return name, value
				}
			}
		}
	}
	return nil, nil
}
