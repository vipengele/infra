package yamldoc

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const newValue = "-----BEGIN-----\nab+/=\n-----END-----\n"

// edit applies SetEntry, or RemoveEntry when value is empty, to the last document
// that is not null.
func edit(t *testing.T, src, key, value string) (string, error) {
	t.Helper()
	docs, err := ParseAll("v.yaml", []byte(src))
	require.NoError(t, err)
	d := docs[len(docs)-1]
	if d.content().Tag == "!!null" {
		d = docs[len(docs)-2]
	}
	var out []byte
	if value == "" {
		out, err = d.RemoveEntry("s", key)
	} else {
		out, err = d.SetEntry("s", key, value)
	}
	assert.Equal(t, src, string(d.Bytes()), "the parsed bytes are not changed")
	return string(out), err
}

func TestSetEntry(t *testing.T) {
	const body = "    -----BEGIN-----\n    ab+/=\n    -----END-----\n"
	const flow = `"-----BEGIN-----\nab+/=\n-----END-----\n"`
	for name, tc := range map[string]struct{ src, want string }{
		"replace a block scalar": {
			"# top\nkind: x # é\n---\n# head\ns: # c\n  # a\n  A: |\n    old\n  # k\n  K: |- # why\n    old\n\n    old\n\n  # b\n  B: 'x' # d\nend: 1\n---\n",
			"# top\nkind: x # é\n---\n# head\ns: # c\n  # a\n  A: |\n    old\n  # k\n  K: | # why\n" + body + "\n  # b\n  B: 'x' # d\nend: 1\n---\n",
		},
		"replace a quoted value":            {"s:\n  K: \"a \\\" # b\" # c\n  B: x\n", "s:\n  K: | # c\n" + body + "  B: x\n"},
		"replace a quoted value over lines": {"s:\n  K: 'a''\n\n    b'\n  B: x\n", "s:\n  K: |\n" + body + "  B: x\n"},
		"replace a plain value":             {"s:\n  K: TODO # c\n", "s:\n  K: | # c\n" + body},
		"replace an empty value":            {"s:\n  K:\n  B: x\n", "s:\n  K: |\n" + body + "  B: x\n"},
		"replace without a last newline":    {"s:\n  K: |\n    old", "s:\n  K: |\n" + body},
		"replace beside a shallow comment":  {"s:\n  K: |\n      old\n    # c\n  B: x\n", "s:\n  K: |\n" + "      -----BEGIN-----\n      ab+/=\n      -----END-----\n" + "    # c\n  B: x\n"},
		"replace with an indent digit":      {"s:\n  K: |1-\n     old\n   old\n  B: x\n", "s:\n  K: |\n   -----BEGIN-----\n   ab+/=\n   -----END-----\n  B: x\n"},
		"replace with a hash in the text":   {"s:\n  K: |\n    # not a comment\n  B: x\n", "s:\n  K: |\n" + body + "  B: x\n"},
		"replace an empty block scalar":     {"s:\n  K: |\n  B: x\n", "s:\n  K: |\n" + body + "  B: x\n"},
		"replace in braces":                 {"s: {A: 1, K: 'a, ''}', B: 2} # c\n", "s: {A: 1, K: " + flow + ", B: 2} # c\n"},

		"add last":                           {"s:\n  # a\n  A: |\n    x\n  # foot\n\nend: 1\n", "s:\n  # a\n  A: |\n    x\n  K: |\n" + body + "  # foot\n\nend: 1\n"},
		"add at the file's indent":           {"s:\n      A: x\n", "s:\n      A: x\n      K: |\n" + "        -----BEGIN-----\n        ab+/=\n        -----END-----\n"},
		"add above a last line with no end":  {"s:\n  B: y\n  # a\n  A: |\n    x", "s:\n  B: y\n  K: |\n" + body + "  # a\n  A: |\n    x"},
		"add to an empty mapping":            {"a: 1\ns: {} # c\nend: 1\n", "a: 1\ns: # c\n  K: |\n" + body + "end: 1\n"},
		"add to an empty mapping at the end": {"s: { }", "s:\n  K: |\n" + body},
		"add to nothing":                     {"s: # c\n# d\nend: 1\n", "s: # c\n  K: |\n" + body + "# d\nend: 1\n"},
		"add to nothing at the end":          {"s:", "s:\n  K: |\n" + body},
		"add to null":                        {"s: ~\n", "s:\n  K: |\n" + body},
		"add after an empty first line":      {"\ns:\n  A: x\n", "\ns:\n  A: x\n  K: |\n" + body},
		"add in braces":                      {"s: {A: 1}\n", "s: {K: " + flow + ", A: 1}\n"},
		"add to empty braces in braces":      {"{a: 1, s: {}}\n", "{a: 1, s: {K: " + flow + "}}\n"},
		"add to null in braces":              {"{a: 1, s: }\n", "{a: 1, s: {K: " + flow + "}}\n"},
		"add after a byte order mark":        {"\ufeffs: {}\n", "\ufeffs:\n  K: |\n" + body},
		"add after the same name elsewhere":  {"s:\n  K: first\n---\nK: top\ns:\n  A: x\n", "s:\n  K: first\n---\nK: top\ns:\n  A: x\n  K: |\n" + body},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := edit(t, tc.src, "K", newValue)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)

			if !strings.Contains(strings.ReplaceAll(tc.src, "\r\n", ""), "\r") && strings.Contains(tc.src, "\n") {
				crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
				got, err = edit(t, crlf(tc.src), "K", newValue)
				require.NoError(t, err)
				assert.Equal(t, crlf(tc.want), got, "CRLF")
			}
		})
	}
}

func TestRemoveEntry(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"first":                  {"s:\n  # k\n  K: |\n    x\n\n  # b\n  B: y\n", "s:\n  # k\n\n  # b\n  B: y\n"},
		"last without a newline": {"s:\n  B: y\n  K: |\n    x", "s:\n  B: y\n"},
		"only":                   {"s: # c\n  # k\n  K: |\n    x\nend: 1\n", "s: {} # c\n  # k\nend: 1\n"},
		"only, quoted names":     {"\"s\" :\n  'K': x\n", "\"s\" : {}\n"},
		"in braces":              {"s: {A: 1, K: 'x', B: 2}\n", "s: {A: 1, B: 2}\n"},
		"first in braces":        {"s: {K: 'x' , A: 1}\n", "s: {A: 1}\n"},
		"last in braces":         {"s: {A: 1, K: \"x\" }\n", "s: {A: 1 }\n"},
		"only in braces":         {"s: {K: x}\n", "s: {}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := edit(t, tc.src, "K", "")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// Every layout of an entry is combined with every neighbour and ending. An edit
// either is refused or changes nothing else, and a refusal is only for the forms
// listed.
func TestEditsOfEveryLayout(t *testing.T) {
	values := []string{"|\n    x\n    y\n", "|-\n      x\n", "|+\n    x\n\n", ">\n    x\n    y\n", "|2\n     x\n    y\n",
		"\"x\\n\"\n", "'x'\n", "x y\n", "\n", "\"x\n    y\" # c\n", "|\n    x\n\n  # c\n", "x\n    y\n"}
	for _, first := range values {
		for _, last := range values {
			for _, tail := range []string{"", "\n", "# c\n", "end: 1\n", "---\ns: {K: z}\n"} {
				for _, cut := range []bool{false, true} {
					src := "kind: v\ns:\n  A: " + first + "  B: " + last + tail
					if cut {
						src = strings.TrimSuffix(src, "\n")
					}
					docs, err := ParseAll("v.yaml", []byte(src))
					require.NoError(t, err, src)
					for _, key := range []string{"A", "B", "K"} {
						before := entriesOf(t, docs[0])
						out, err := docs[0].SetEntry("s", key, newValue)
						if err != nil {
							assert.True(t, strings.Contains(src, "|+") || strings.Contains(src, ": x\n    y"), "%s\n%q", err, src)
							continue
						}
						before[key] = newValue
						after, err := ParseAll("v.yaml", out)
						require.NoError(t, err)
						assert.Equal(t, before, entriesOf(t, after[0]), "%q", src)

						// Removing it again keeps every comment.
						back, err := after[0].RemoveEntry("s", key)
						if err == nil {
							assert.Equal(t, strings.Count(src, "# c")-lost(src, key), strings.Count(string(back), "# c"), "%q", src)
						}
					}
				}
			}
		}
	}
}

// lost is the number of comments on the entry's own line, which go with it.
func lost(src, key string) int {
	_, rest, _ := strings.Cut(src, "  "+key+": ")
	if strings.HasPrefix(rest, "\"x\n    y\" # c") {
		return 1
	}
	return 0
}

func entriesOf(t *testing.T, d Document) map[string]string {
	t.Helper()
	var out struct {
		S map[string]string `yaml:"s"`
	}
	require.NoError(t, d.Decode(&out))
	return out.S
}

func TestEditsAreRefused(t *testing.T) {
	for name, src := range map[string]string{
		"anchored entry":      "s:\n  A: &a s3cret\n  K: x\n",
		"aliased entry":       "a: &a s3cret\ns:\n  K: *a\n",
		"merged mapping":      "a: &a {K: s3cret}\ns:\n  <<: *a\n",
		"tag":                 "s:\n  K: !!str s3cret\n",
		"plain over lines":    "s:\n  K: s3cret\n    s3cret\n",
		"explicit key":        "s:\n  ? K\n  : s3cret\n",
		"nested mapping":      "s:\n  K:\n    a: s3cret\n",
		"no field":            "K: s3cret\n",
		"a list":              "s: [s3cret]\n",
		"a scalar":            "s: s3cret\n",
		"not a mapping":       "- s3cret\n",
		"unusual line end":    "a: s3cret\u2028s:\n  K: x\n",
		"old Mac line end":    "a: s3cret\rs:\r  K: x\r",
		"comment in the void": "s: {\n  # s3cret\n  }\n",
	} {
		t.Run(name, func(t *testing.T) {
			out, err := edit(t, src, "K", newValue)
			require.Error(t, err)
			assert.Empty(t, out)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, err.Error(), "BEGIN")
		})
	}

	_, err := edit(t, "s:\n  A: x\n", "K", "")
	assert.ErrorContains(t, err, "no such entry")
	_, err = edit(t, "s:\n  A: x\n", "K", "no newline")
	assert.Error(t, err, "a literal block would add a newline to the value")
	_, err = edit(t, "s:\n  A: x\n", "K", "s3cret\x01\n")
	require.ErrorIs(t, err, errForm, "a literal block cannot hold a control character")
	assert.NotContains(t, err.Error(), "s3cret")
}

func TestSetEntryQuotesANameYAMLReadsAsSomethingElse(t *testing.T) {
	out, err := edit(t, "s: {}\n", "null", "x\n")
	require.NoError(t, err)
	assert.Equal(t, "s:\n  \"null\": |\n    x\n", out)
}

func TestRemovalsAreRefused(t *testing.T) {
	for name, src := range map[string]string{
		"anchored entry":   "s:\n  A: &a s3cret\n  K: x\n",
		"nested mapping":   "s:\n  K:\n    a: s3cret\n",
		"list in braces":   "s: {A: 1, K: [s3cret]}\n",
		"explicit key":     "s:\n  ? K\n  : s3cret\n",
		"plain over lines": "s:\n  K: s3cret\n    s3cret\n",
	} {
		t.Run(name, func(t *testing.T) {
			out, err := edit(t, src, "K", "")
			require.ErrorIs(t, err, errForm)
			assert.Empty(t, out)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}
