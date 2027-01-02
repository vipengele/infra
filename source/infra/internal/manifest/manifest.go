// Package manifest loads a manifest: the entry file, which holds the one
// `kind: manifest` document, and the resource documents of the files it includes
// (ADR 0048).
//
// A manifest is read from unmerged pull requests, so nothing outside the entry
// file's folder is read, only regular files are opened, no error quotes a
// value from a file, and no included name is printed unless every segment of it
// is plain (yamldoc.PlainName).
package manifest

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// kindManifest is the kind of the entry file's document.
const kindManifest = "manifest"

// ulidPattern is the canonical, upper-case text of a ULID. One spelling per id
// lets ids be compared as strings.
var ulidPattern = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

// yamlLine finds the line a YAML error names.
var yamlLine = regexp.MustCompile(`line (\d+):`)

// Manifest is a loaded manifest.
type Manifest struct {
	ID        string
	Resources []Resource // in include order, then file name and document order
}

// Resource is one document of an included file. Its kind is not checked here,
// beyond not being a manifest.
type Resource struct {
	Kind string
	File string
	Line int // the line the document starts on
	Doc  yamldoc.Document
}

type entryDocument struct {
	Kind    string   `yaml:"kind"`
	ID      string   `yaml:"id"`
	Include []string `yaml:"include"`
}

type loader struct {
	root      *os.Root // the entry file's folder
	dir       string
	entry     string // the entry file's path, as given
	entryInfo fs.FileInfo
	seen      []fs.FileInfo // the included files already read
	manifest  Manifest
	errs      []error
}

// Load reads the manifest whose entry file is at file. The error joins every
// problem found, each naming a file and a line, and the Manifest holds whatever
// could be read despite them.
func Load(file string) (Manifest, error) {
	dir := filepath.Dir(file)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Manifest{}, fmt.Errorf("%s:1: %w", file, err)
	}
	defer func() { _ = root.Close() }()

	l := &loader{root: root, dir: dir, entry: file}
	l.load(filepath.Base(file))
	return l.manifest, errors.Join(l.errs...)
}

func (l *loader) fail(file string, line int, format string, args ...any) {
	l.errs = append(l.errs, fmt.Errorf("%s:%d: "+format, append([]any{file, line}, args...)...))
}

// failYAML reports an error of the YAML reader on the line it names, or on line
// when it names none.
func (l *loader) failYAML(file string, line int, err error) {
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		line, _ = strconv.Atoi(m[1])
	}
	l.fail(file, line, "%w", err)
}

func (l *loader) load(name string) {
	info, err := l.root.Stat(name)
	if err != nil {
		l.fail(l.entry, 1, "%w", err)
		return
	}
	l.entryInfo = info

	var entry yamldoc.Document
	found := false
	for _, r := range l.read(name, l.entry, info) {
		switch {
		case r.Kind != kindManifest:
			l.fail(r.File, r.Line, "the entry file holds the manifest document only")
		case found:
			l.fail(r.File, r.Line, "second manifest document")
		default:
			entry, found = r.Doc, true
		}
	}
	if !found {
		// A file that could not be read has already said why.
		if len(l.errs) == 0 {
			l.fail(l.entry, 1, "the entry file holds no manifest document")
		}
		return
	}

	var doc entryDocument
	if err := entry.DecodeStrict(&doc); err != nil {
		l.failYAML(l.entry, entry.Line(), err)
	}
	line := func(path ...string) int {
		if n, ok := entry.LineOf(path...); ok {
			return n
		}
		return entry.Line()
	}
	switch {
	case doc.ID == "":
		l.fail(l.entry, line("id"), "the manifest has no id")
	case !ulidPattern.MatchString(doc.ID):
		l.fail(l.entry, line("id"), "id is not a ULID in upper case")
	default:
		l.manifest.ID = doc.ID
	}
	if !l.includes(entry) {
		l.fail(l.entry, line("include"), "the manifest includes nothing")
	}
}

// includes reads the files of every include item of the entry document, and
// reports whether there is an item. It walks the source because decoding drops a
// null item, which would hide it and shift the lines of the items after it.
func (l *loader) includes(entry yamldoc.Document) bool {
	for i := 0; ; i++ {
		at := []string{"include", strconv.Itoa(i)}
		line, ok := entry.LineOf(at...)
		if !ok {
			return i > 0
		}
		item, ok := entry.At(at...)
		switch {
		case !ok: // not a scalar, which DecodeStrict reports
		case item.IsNull():
			l.fail(l.entry, line, "include is empty")
		default:
			l.include(item.Literal(), line)
		}
	}
}

// include reads the files that pattern, written on line of the entry file,
// matches.
func (l *loader) include(pattern string, line int) {
	pattern = path.Clean(pattern)
	if !fs.ValidPath(pattern) {
		l.fail(l.entry, line, "include leaves the manifest's folder: want a relative path inside it")
		return
	}
	// path.Match reads ** as *, which would silently leave out deeper files.
	if strings.Contains(pattern, "**") {
		l.fail(l.entry, line, "include uses **, which is not supported")
		return
	}

	before := len(l.errs)
	matched := false
	for _, name := range l.expand(pattern, line) {
		info, err := l.root.Stat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			l.failDangling(name, line)
		case err != nil:
			l.fail(l.entry, line, "%w", withoutName(err))
		case info.IsDir() && hasMeta(pattern):
		case os.SameFile(info, l.entryInfo):
			// A glob may well cover the entry file, which is already read.
		default:
			matched = true
			if slices.ContainsFunc(l.seen, func(s fs.FileInfo) bool { return os.SameFile(s, info) }) {
				continue
			}
			l.seen = append(l.seen, info)
			for _, r := range l.read(name, filepath.Join(l.dir, name), info) {
				if r.Kind == kindManifest {
					l.fail(r.File, r.Line, "second manifest document")
					continue
				}
				l.manifest.Resources = append(l.manifest.Resources, r)
			}
		}
	}
	if !matched && len(l.errs) == before {
		l.fail(l.entry, line, "include matches nothing")
	}
}

// expand returns the names pattern may stand for. fs.Glob is not used because it
// drops what it cannot read, and a symlink leaving the folder is an error.
func (l *loader) expand(pattern string, line int) []string {
	if !hasMeta(pattern) {
		if slices.ContainsFunc(strings.Split(pattern, "/"), unprintable) {
			l.refuseName(line)
			return nil
		}
		return []string{pattern}
	}
	names := []string{"."}
	for i, segment := range strings.Split(pattern, "/") {
		if _, err := path.Match(segment, ""); err != nil {
			l.fail(l.entry, line, "include is not a valid glob")
			return nil
		}
		if !hasMeta(segment) && unprintable(segment) {
			l.refuseName(line)
			return nil
		}
		var next []string
		for _, dir := range names {
			if i > 0 {
				info, err := l.root.Stat(dir)
				switch {
				case errors.Is(err, fs.ErrNotExist):
					l.failDangling(dir, line)
				case err != nil:
					l.fail(l.entry, line, "%w", withoutName(err))
				}
				if err != nil || !info.IsDir() {
					continue
				}
			}
			if !hasMeta(segment) {
				next = append(next, path.Join(dir, segment))
				continue
			}
			entries, err := fs.ReadDir(l.root.FS(), dir)
			if err != nil {
				l.fail(l.entry, line, "%w", withoutName(err))
			}
			for _, e := range entries {
				// As in a shell, and unlike path.Match, only a segment starting with a
				// dot matches a hidden name, such as an editor's dangling lock symlink.
				if strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(segment, ".") {
					continue
				}
				if ok, _ := path.Match(segment, e.Name()); ok {
					if unprintable(e.Name()) {
						// The entry file is already read, so its name is never printed from here.
						if info, err := l.root.Stat(path.Join(dir, e.Name())); err != nil || !os.SameFile(info, l.entryInfo) {
							l.refuseName(line)
						}
						continue
					}
					next = append(next, path.Join(dir, e.Name()))
				}
			}
		}
		names = next
	}
	return names
}

// withoutName drops the name an os.Root error carries. A name taken from an
// include is a value from a file, which may be a secret pasted there.
func withoutName(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// failDangling reports name, which Stat does not find, when it is a symlink: the
// resources it stands for would otherwise be left out without a word. A name
// that is not there at all is not an error, since a literal segment after a glob
// may be absent from some folders.
func (l *loader) failDangling(name string, line int) {
	if _, err := l.root.Lstat(name); err == nil {
		l.fail(l.entry, line, "included file %s is a symlink to a file that does not exist", name)
	}
}

func hasMeta(pattern string) bool { return strings.ContainsAny(pattern, `*?[\`) }

// unprintable reports a segment of an included name that no error may quote:
// printed, it could forge lines or commands of a CI log. PlainName answers ? for
// such text, so a name that is itself ? is refused too.
func unprintable(segment string) bool {
	return segment == "?" || yamldoc.PlainName(segment) != segment
}

func (l *loader) refuseName(line int) {
	l.fail(l.entry, line, "include matches a name holding characters other than letters, digits, '.', '_' and '-'")
}

// read returns the documents of the file name, reported as file. A null
// document, such as the one after a trailing `---`, is skipped.
func (l *loader) read(name, file string, info fs.FileInfo) []Resource {
	// Opening a pipe blocks, so the type is checked first.
	if !info.Mode().IsRegular() {
		l.fail(file, 1, "not a regular file")
		return nil
	}
	f, err := l.root.Open(name)
	if err != nil {
		l.fail(file, 1, "%w", err)
		return nil
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		l.fail(file, 1, "%w", err)
		return nil
	}
	docs, err := yamldoc.ParseAll(file, b)
	if err != nil {
		l.failYAML(file, 1, err)
		return nil
	}

	var out []Resource
	for _, doc := range docs {
		var value any
		if err := doc.Decode(&value); err != nil {
			l.failYAML(file, doc.Line(), err)
			continue
		}
		if value == nil {
			continue
		}
		kind, ok := doc.At("kind")
		if !ok || kind.Literal() == "" {
			l.fail(file, doc.Line(), "document has no kind")
			continue
		}
		out = append(out, Resource{Kind: kind.Literal(), File: file, Line: doc.Line(), Doc: doc})
	}
	return out
}
