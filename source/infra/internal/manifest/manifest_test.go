package manifest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	id    = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	entry = "kind: manifest\nid: " + id + "\ninclude:\n"
)

// write lays out files under a new folder and returns the folder.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	}
	return dir
}

func TestLoad(t *testing.T) {
	dir := write(t, map[string]string{
		// The glob covers the entry file, and both includes cover a.yaml.
		"vpg-infra.yaml": entry + "  - '*.yaml'\n  - ./a.yaml\n  - sub/*/c.yaml\n---\n",
		"a.yaml":         "kind: namespace\n---\n# comment\nkind: vault\n---\n",
		"sub/b/c.yaml":   "kind: service\n",
	})

	m, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

	require.NoError(t, err)
	assert.Equal(t, id, m.ID)
	var got []string
	for _, r := range m.Resources {
		got = append(got, r.Kind)
	}
	assert.Equal(t, []string{"namespace", "vault", "service"}, got)
	assert.Equal(t, filepath.Join(dir, "a.yaml"), m.Resources[1].File)
	assert.Equal(t, 4, m.Resources[1].Line)
}

func TestLoadReportsEveryError(t *testing.T) {
	dir := write(t, map[string]string{
		"vpg-infra.yaml": "kind: manifest\nid: s3cret\nextra: 1\ninclude:\n" +
			"  - none/*.yaml\n  - a.yaml\n  - broken.yaml\n  - missing.yaml\n  - '**/*.yaml'\n" +
			"---\nkind: vault\n",
		"a.yaml":      "kind: manifest\n---\nname: s3cret\n",
		"broken.yaml": "kind: vault\nvalue: *s3cret\n",
	})
	file := filepath.Join(dir, "vpg-infra.yaml")

	_, err := Load(file)

	require.Error(t, err)
	for _, want := range []string{
		file + ":11: the entry file holds the manifest document only",
		file + ":3: decode",
		file + ":2: id is not a ULID",
		file + ":5: include matches nothing",
		filepath.Join(dir, "a.yaml") + ":1: second manifest document",
		filepath.Join(dir, "a.yaml") + ":3: document has no kind",
		filepath.Join(dir, "broken.yaml") + ":1: parse",
		file + ":8: include matches nothing",
		file + ":9: include uses **",
	} {
		assert.Contains(t, err.Error(), want)
	}
	assert.NotContains(t, err.Error(), "s3cret")
}

func TestLoadReportsAnIncludeWithNoValue(t *testing.T) {
	dir := write(t, map[string]string{
		"vpg-infra.yaml": entry + "  -\n  - a.yaml\n  - [s3cret]\n  - missing.yaml\n  - null\n",
		"a.yaml":         "kind: vault\n",
	})
	file := filepath.Join(dir, "vpg-infra.yaml")

	m, err := Load(file)

	require.Error(t, err)
	assert.Len(t, m.Resources, 1, "the other items are read")
	for _, want := range []string{
		file + ":4: include is empty",
		file + ":6: decode",
		file + ":7: include matches nothing",
		file + ":8: include is empty",
	} {
		assert.Contains(t, err.Error(), want)
	}
	assert.NotContains(t, err.Error(), "includes nothing")
	assert.NotContains(t, err.Error(), "s3cret")
}

func TestLoadRefusesAManifestWithoutIncludes(t *testing.T) {
	for name, include := range map[string]string{"absent": "", "null": "include:\n", "empty": "include: []\n"} {
		t.Run(name, func(t *testing.T) {
			dir := write(t, map[string]string{"vpg-infra.yaml": "kind: manifest\nid: " + id + "\n" + include})

			_, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

			require.ErrorContains(t, err, "the manifest includes nothing")
		})
	}
}

func TestLoadQuotesOnlyPlainFieldNames(t *testing.T) {
	// Each key also holds the words of a yaml.v3 message that echoes file text.
	keys := "extra: 1\n"
	for _, marker := range []string{
		"invalid map key: y",
		"cannot unmarshal y into ",
		"cannot decode y as a ",
		"unknown anchor 'y' referenced",
		"anchor 'y' value contains itself",
	} {
		keys += "\"x\\n::error::forged " + marker + "\": 1\n"
	}
	dir := write(t, map[string]string{
		"vpg-infra.yaml": entry + "  - a.yaml\n" + keys,
		"a.yaml":         "kind: vault\n",
	})

	_, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "field extra not found in type")
	assert.Contains(t, err.Error(), "field ? not found in type")
	assert.NotContains(t, err.Error(), "forged")
}

func TestLoadDoesNotQuoteAnIncludeItCannotStat(t *testing.T) {
	long := strings.Repeat("s3cret", 50)
	for title, include := range map[string]string{
		"name too long":           long,
		"path through a file":     "a.yaml/s3cret",
		"name too long in glob":   "*/" + long,
		"folder too long in glob": "*/" + long + "/r.yaml",
	} {
		t.Run(title, func(t *testing.T) {
			dir := write(t, map[string]string{
				"vpg-infra.yaml": entry + "  - '" + include + "'\n",
				"a.yaml":         "kind: vault\n",
				"sub/r.yaml":     "kind: vault\n",
			})
			file := filepath.Join(dir, "vpg-infra.yaml")

			_, err := Load(file)

			require.Error(t, err)
			assert.Contains(t, err.Error(), file+":4: ")
			assert.NotContains(t, err.Error(), "include matches nothing", "the reason is given")
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}

func TestLoadStaysInsideTheFolder(t *testing.T) {
	outside := write(t, map[string]string{"o.yaml": "kind: vault\n"})
	for name, include := range map[string]string{
		"parent path":       "../o.yaml",
		"absolute path":     filepath.Join(outside, "o.yaml"),
		"file symlink":      "file.yaml",
		"globbed symlink":   "f*.yaml",
		"directory symlink": "d*/o.yaml",
		"directory":         "real",
	} {
		t.Run(name, func(t *testing.T) {
			dir := write(t, map[string]string{
				"vpg-infra.yaml": entry + "  - '" + include + "'\n",
				"real/o.yaml":    "kind: vault\n",
			})
			require.NoError(t, os.Symlink(filepath.Join(outside, "o.yaml"), filepath.Join(dir, "file.yaml")))
			require.NoError(t, os.Symlink(outside, filepath.Join(dir, "dir")))

			m, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

			require.Error(t, err)
			assert.True(t, strings.HasPrefix(err.Error(), dir), err.Error())
			assert.Empty(t, m.Resources)
		})
	}
}

func TestLoadReportsADanglingSymlink(t *testing.T) {
	for title, test := range map[string]struct{ include, link string }{
		"file":            {"*.yaml", "b.yaml"},
		"folder":          {"*/r.yaml", "b"},
		"literal include": {"b.yaml", "b.yaml"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := write(t, map[string]string{
				"vpg-infra.yaml": entry + "  - a.yaml\n  - '" + test.include + "'\n",
				"a.yaml":         "kind: vault\n",
				// A folder without the literal file is skipped.
				"sub/r.yaml":   "kind: vault\n",
				"empty/x.yaml": "kind: vault\n",
			})
			require.NoError(t, os.Symlink("gone", filepath.Join(dir, test.link)))
			file := filepath.Join(dir, "vpg-infra.yaml")

			_, err := Load(file)

			require.EqualError(t, err, file+":5: included file "+test.link+" is a symlink to a file that does not exist")
		})
	}
}

func TestLoadGlobMatchesHiddenNamesOnlyAfterADot(t *testing.T) {
	dir := write(t, map[string]string{
		"vpg-infra.yaml": entry + "  - '*.yaml'\n  - '*/s.yaml'\n",
		"r.yaml":         "kind: vault\n",
		"sub/s.yaml":     "kind: service\n",
		".h.yaml":        "kind: namespace\n",
		".hidden/s.yaml": "kind: namespace\n",
	})
	require.NoError(t, os.Symlink("gone", filepath.Join(dir, ".#r.yaml")))
	file := filepath.Join(dir, "vpg-infra.yaml")

	m, err := Load(file)

	require.NoError(t, err)
	require.Len(t, m.Resources, 2)
	assert.Equal(t, "vault", m.Resources[0].Kind)
	assert.Equal(t, "service", m.Resources[1].Kind)

	require.NoError(t, os.WriteFile(file, []byte(entry+"  - '.h*.yaml'\n  - '.hid*/s.yaml'\n"), 0o600))

	m, err = Load(file)

	require.NoError(t, err)
	require.Len(t, m.Resources, 2)
	assert.Equal(t, filepath.Join(dir, ".h.yaml"), m.Resources[0].File)
	assert.Equal(t, filepath.Join(dir, ".hidden/s.yaml"), m.Resources[1].File)
}

func TestLoadRefusesAnEntryFileOutsideItsFolder(t *testing.T) {
	outside := write(t, map[string]string{"o.yaml": entry + "  - o.yaml\n"})
	file := filepath.Join(t.TempDir(), "vpg-infra.yaml")
	require.NoError(t, os.Symlink(filepath.Join(outside, "o.yaml"), file))

	_, err := Load(file)

	assert.ErrorContains(t, err, file+":1:")
}

func TestLoadGlobCoversAnEntryFileWhoseNameIsNotPlain(t *testing.T) {
	dir := write(t, map[string]string{
		"my infra.yaml": entry + "  - '*.yaml'\n",
		"a.yaml":        "kind: vault\n",
	})

	m, err := Load(filepath.Join(dir, "my infra.yaml"))

	require.NoError(t, err)
	require.Len(t, m.Resources, 1)
	assert.Equal(t, "vault", m.Resources[0].Kind)
}

func TestLoadRefusesNamesThatAreNotPlain(t *testing.T) {
	const (
		control = "a\n::error file=x"
		command = "##[add-mask]x"
		bidi    = "a\u202eb"
	)
	for title, test := range map[string]struct{ file, include string }{
		"globbed file":               {control + ".yaml", "'*.yaml'"},
		"globbed directory":          {control + "/r.yaml", "'*/r.yaml'"},
		"literal include":            {control + ".yaml", `"a\n::error file=x.yaml"`},
		"globbed logging command":    {command + ".yaml", "'*.yaml'"},
		"literal logging command":    {"##x.yaml", "'##x.yaml'"},
		"literal folder":             {"##x/r.yaml", "'##x/*.yaml'"},
		"literal file after a glob":  {"sub/##x.yaml", "'*/##x.yaml'"},
		"globbed bidi override":      {bidi + ".yaml", "'*.yaml'"},
		"literal bidi override":      {bidi + ".yaml", `"a\u202eb.yaml"`},
		"globbed question mark name": {"?", "'*'"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := write(t, map[string]string{
				"vpg-infra.yaml": entry + "  - " + test.include + "\n",
				test.file:        "name: x\n",
			})
			file := filepath.Join(dir, "vpg-infra.yaml")

			_, err := Load(file)

			require.EqualError(t, err, file+":4: include matches a name holding characters other than letters, digits, '.', '_' and '-'")
		})
	}
}

func TestLoadRefusesAnEntryFileItCannotUse(t *testing.T) {
	for title, test := range map[string]struct{ content, want string }{
		"no document":        {"# nothing\n", ":1: the entry file holds no manifest document"},
		"two manifests":      {entry + "  - a.yaml\n---\n" + entry + "  - a.yaml\n", ":6: second manifest document"},
		"no id":              {"# c\nkind: manifest\ninclude: [a.yaml]\n", ":2: the manifest has no id"},
		"no include":         {"kind: manifest\nid: " + id + "\n", ":1: the manifest includes nothing"},
		"malformed glob":     {entry + "  - 's3cret[.yaml'\n", ":4: include is not a valid glob"},
		"glob of one folder": {entry + "  - 's*'\n", ":4: include matches nothing"},
	} {
		t.Run(title, func(t *testing.T) {
			dir := write(t, map[string]string{"vpg-infra.yaml": test.content, "a.yaml": "kind: vault\n", "sub/b.yaml": "kind: vault\n"})
			file := filepath.Join(dir, "vpg-infra.yaml")

			_, err := Load(file)

			require.EqualError(t, err, file+test.want)
		})
	}
}

func TestLoadReportsAFolderThatDoesNotExist(t *testing.T) {
	file := filepath.Join(t.TempDir(), "gone", "vpg-infra.yaml")

	m, err := Load(file)

	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, file+":1: ")
	assert.Empty(t, m)
}

func TestLoadGlobSkipsAFolder(t *testing.T) {
	dir := write(t, map[string]string{"vpg-infra.yaml": entry + "  - 's*'\n", "s.yaml": "kind: vault\n", "sub/b.yaml": "kind: service\n"})

	m, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

	require.NoError(t, err)
	require.Len(t, m.Resources, 1)
	assert.Equal(t, "vault", m.Resources[0].Kind)
}

func TestLoadKeepsTheDocumentsBesideOneThatDoesNotDecode(t *testing.T) {
	dir := write(t, map[string]string{
		"vpg-infra.yaml": entry + "  - a.yaml\n",
		"a.yaml":         "kind: vault\n---\nkind: service\nport: !!int s3cret\n---\nkind: database\n",
	})

	m, err := Load(filepath.Join(dir, "vpg-infra.yaml"))

	require.ErrorContains(t, err, filepath.Join(dir, "a.yaml")+":3: decode")
	assert.NotContains(t, err.Error(), "s3cret")
	require.Len(t, m.Resources, 2)
	assert.Equal(t, "vault", m.Resources[0].Kind)
	assert.Equal(t, "database", m.Resources[1].Kind)
}
