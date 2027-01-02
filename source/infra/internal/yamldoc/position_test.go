package yamldoc

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const multi = `# header
kind: compute
name: a
---
kind: service
defaults: &d
  port: 80
routes:
  - listen: 443
  - <<: *d
    host: x
environment:
  LOG: info
copy: *d
`

func TestParseAllPlacesDocumentsAndFields(t *testing.T) {
	docs, err := ParseAll("m.yaml", []byte(multi))
	require.NoError(t, err)
	require.Len(t, docs, 2)
	assert.Equal(t, 2, docs[0].Line())
	assert.Equal(t, 5, docs[1].Line())

	for _, tc := range []struct {
		path []string
		line int
	}{
		{nil, 5},
		{[]string{"routes"}, 8},
		{[]string{"routes", "0"}, 9},
		{[]string{"routes", "1", "host"}, 11},
		{[]string{"routes", "1", "port"}, 7}, // merged
		{[]string{"environment", "LOG"}, 13},
		{[]string{"copy"}, 14},
		{[]string{"copy", "port"}, 7}, // aliased
	} {
		line, ok := docs[1].LineOf(tc.path...)
		assert.True(t, ok, tc.path)
		assert.Equal(t, tc.line, line, tc.path)
	}
	for _, path := range [][]string{{"name"}, {"routes", "2"}, {"routes", "-1"}, {"kind", "x"}} {
		line, ok := docs[1].LineOf(path...)
		assert.False(t, ok, path)
		assert.Zero(t, line, path)
	}
}

func TestDecodeStrictReadsItsOwnDocumentAndReportsFileLines(t *testing.T) {
	docs, err := ParseAll("m.yaml", []byte("name: a\n---\n# c\nname: b\n---\nname: c\nbogus: 1\n"))
	require.NoError(t, err)
	require.Len(t, docs, 3)

	var v strictTarget
	require.NoError(t, docs[1].DecodeStrict(&v))
	assert.Equal(t, "b", v.Name)

	err = docs[2].DecodeStrict(&v)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "line 7: field bogus not found")
}

func TestLineOfTerminatesOnASelfMerge(t *testing.T) {
	d, err := Parse("m.yaml", []byte("a: &a\n  <<: *a\n"))
	require.NoError(t, err)
	_, ok := d.LineOf("a", "missing")
	assert.False(t, ok)
}

func TestReadAllTellsAbsentFromEmpty(t *testing.T) {
	_, err := ReadAll(filepath.Join(t.TempDir(), "nope.yaml"))
	require.ErrorIs(t, err, fs.ErrNotExist)

	file := filepath.Join(t.TempDir(), "m.yaml")
	require.NoError(t, os.WriteFile(file, []byte("# nothing\n"), 0o600))
	docs, err := ReadAll(file)
	require.NoError(t, err)
	assert.Empty(t, docs)

	require.NoError(t, os.WriteFile(file, []byte("a: 1\n---\nb: 2\n"), 0o600))
	docs, err = ReadAll(file)
	require.NoError(t, err)
	require.Len(t, docs, 2)
	assert.Equal(t, file, docs[1].Path())
	assert.Equal(t, 3, docs[1].Line())
}

func TestErrorsNeverQuoteValues(t *testing.T) {
	var target struct {
		Port int `yaml:"port"`
	}
	for name, src := range map[string]string{
		"wrong type":     "port: hunter2secret\n",
		"explicit tag":   "port: !hunter2secret x\n",
		"bad scalar tag": "port: !!int hunter2secret\n",
		"alias":          "port: *hunter2secret\n",
		"recursion":      "port: &hunter2secret [*hunter2secret]\n",
		"nested map key": "port: {{hunter2secret: 1}}\n",
		"second doc":     "port: 1\n---\nport: hunter2secret\n",
		"duplicate key":  "\"hunter2 invalid map key: x\": 1\n\"hunter2 invalid map key: x\": 2\n",
	} {
		t.Run(name, func(t *testing.T) {
			decode := []func() error{
				func() error {
					docs, err := ParseAll("m.yaml", []byte(src))
					for _, d := range docs {
						if err == nil {
							err = d.Decode(&target)
						}
					}
					return err
				},
				func() error {
					docs, err := ParseAll("m.yaml", []byte(src))
					for _, d := range docs {
						if err == nil {
							err = d.DecodeStrict(&target)
						}
					}
					return err
				},
				func() error {
					docs, err := ParseAll("m.yaml", []byte(src))
					for _, d := range docs {
						if err == nil {
							err = d.DecodeResolved(context.Background(), nil, &target)
						}
					}
					return err
				},
			}
			for _, run := range decode {
				err := run()
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "hunter2")
			}
		})
	}
}

func TestAnEmptyFileHasNoLines(t *testing.T) {
	d, err := Parse("m.yaml", nil)
	require.NoError(t, err)
	assert.Zero(t, d.Line())
	_, ok := d.LineOf("a")
	assert.False(t, ok)
}

func TestLineOfPrefersTheEarlierMergeSource(t *testing.T) {
	d, err := Parse("m.yaml", []byte("a: &a\n  x: 1\nb: &b\n  x: 2\n  y: 3\nc:\n  <<: [*a, *b]\n"))
	require.NoError(t, err)
	for field, want := range map[string]int{"x": 2, "y": 5} {
		line, ok := d.LineOf("c", field)
		assert.True(t, ok, field)
		assert.Equal(t, want, line, field)
	}
}
