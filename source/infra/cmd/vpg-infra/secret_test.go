package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/cli/spec"
	"go.vipengele.org/update"

	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/secretstore"
)

// newManifest writes an entry file that includes the files given and every
// vault*.yaml, and returns its path.
func newManifest(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	entry := filepath.Join(dir, "vpg-infra.yaml")
	require.NoError(t, os.WriteFile(entry, []byte("kind: manifest\nid: 01ARZ3NDEKTSV4RRFFQ69G5FAV\ninclude: ['v*.yaml']\n"), 0o600))
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	return entry
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

// names lists the files of a folder.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestInitThenSecretsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "vpg-infra.yaml")

	code, _, stderr := run(t, "init", "-f", entry)
	require.Zero(t, code, stderr)
	assert.Contains(t, stderr, "created "+entry)
	assert.Contains(t, stderr, "valid once there is one that declares a resource")
	code, _, stderr = run(t, "init", "-f", entry)
	assert.NotZero(t, code, "a second init does not overwrite")
	assert.Contains(t, stderr, "exists")

	code, identity, stderr := run(t, "secret", "init", "shop", "-f", entry)
	require.Zero(t, code, stderr)
	assert.Regexp(t, `^AGE-SECRET-KEY-1[0-9A-Z]+\n$`, identity, "the key is all there is on stdout")
	assert.NotContains(t, stderr, "AGE-SECRET-KEY")
	assert.Contains(t, stderr, "it is shown once")
	file := filepath.Join(dir, "vault-shop.yaml")
	assert.Contains(t, stderr, "created "+file)
	assert.NotContains(t, read(t, file), "AGE-SECRET-KEY")

	m, err := manifest.Load(entry)
	require.NoError(t, err)
	assert.Len(t, m.ID, 26)

	want := map[string]string{"A": "one", "B": "two\nlines\n", "C": " spaced "}
	for key, value := range want {
		code, stdout, stderr := runWith(t, value+"\n", "secret", "set", "shop", key, "-f", entry)
		require.Zero(t, code, stderr)
		assert.NotContains(t, stdout+stderr, strings.TrimSpace(value))
	}
	want["A"] = "changed"
	code, _, stderr = runWith(t, "changed\r\n", "secret", "set", "shop", "A", "-f", entry)
	require.Zero(t, code, stderr)
	want["C"] = "binary\r"
	code, _, stderr = runWith(t, want["C"], "secret", "set", "shop", "C", "-f", entry)
	require.Zero(t, code, stderr)

	v, err := findVault(entry, "shop")
	require.NoError(t, err)
	require.Len(t, v.Secrets, 3)
	for key, value := range want {
		got, err := secretstore.Decrypt(v.Secrets[key], identity)
		require.NoError(t, err)
		assert.Equal(t, value, string(got))
	}

	code, _, stderr = run(t, "validate", "-f", entry)
	assert.Zero(t, code, stderr)
	code, stdout, _ := run(t, "secret", "ls", "shop", "-f", entry)
	assert.Zero(t, code)
	assert.Equal(t, "A\nB\nC\n", stdout)

	for range 2 {
		code, _, _ = run(t, "secret", "rm", "shop", "B", "-f", entry)
	}
	assert.NotZero(t, code, "an absent entry cannot be removed")
	_, stdout, _ = run(t, "secret", "ls", "shop", "-f", entry)
	assert.Equal(t, "A\nC\n", stdout)
	assert.Equal(t, []string{"vault-shop.yaml", "vpg-infra.yaml"}, names(t, dir), "no temporary file is left")
}

func TestSecretInitWritesNothingWhenRefused(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	existing := "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets: {}\n"
	for name, args := range map[string][]string{
		"the namespace has a vault":   {"shop", "-o", "v2.yaml"},
		"the file exists":             {"other", "-o", "v.yaml"},
		"the file is a symlink":       {"other", "-o", "vlink.yaml"},
		"the file is not included":    {"other", "-o", "other.yaml"},
		"the file is outside":         {"other", "-o", "../v9.yaml"},
		"the namespace is no name":    {"Other"},
		"the namespace is YAML":       {"other # x"},
		"the namespace is a mapping":  {"other: x"},
		"the namespace is a document": {"other\n---\nkind: x"},
		"the namespace is a path":     {"../other"},
	} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, map[string]string{"v.yaml": existing})
			dir := filepath.Dir(entry)
			require.NoError(t, os.Symlink("v.yaml", filepath.Join(dir, "vlink.yaml")))

			code, stdout, _ := run(t, append([]string{"secret", "init", "-f", entry}, args...)...)

			assert.NotZero(t, code)
			assert.Empty(t, stdout, "no key is shown for a vault that is not there")
			assert.Equal(t, existing, read(t, filepath.Join(dir, "v.yaml")))
			assert.Equal(t, []string{"v.yaml", "vlink.yaml", "vpg-infra.yaml"}, names(t, dir))
			assert.NoFileExists(t, filepath.Join(filepath.Dir(dir), "v9.yaml"))
		})
	}
}

func TestSecretInitDoesNotQuoteTheOutput(t *testing.T) {
	for name, tc := range map[string]struct {
		arg     string
		prepare func(t *testing.T, dir string)
		want    string
	}{
		"not included": {"-os3cret", func(*testing.T, string) {}, "does not include the new file (--output); add it to include first"},
		"already exists": {"-os3cret", func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "s3cret"), nil, 0o600))
		}, "the new file (--output) cannot be created\n  → file exists"},
		"symlink": {"-os3cret", func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink("v.yaml", filepath.Join(dir, "s3cret")))
		}, "the new file (--output) cannot be created\n  → file exists"},
		"symlinked folder": {"-os3cret/v.yaml", func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink(".", filepath.Join(dir, "s3cret")))
		}, "the new file (--output) cannot be created"},
		"missing folder": {"-os3cret/v.yaml", func(*testing.T, string) {}, "the new file (--output) cannot be created\n  → no such file or directory"},
	} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, map[string]string{"v.yaml": "kind: service\n"})
			tc.prepare(t, filepath.Dir(entry))
			before := names(t, filepath.Dir(entry))

			code, stdout, stderr := run(t, "secret", "init", "shop", "-f", entry, tc.arg)

			assert.NotZero(t, code)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, tc.want)
			assert.NotContains(t, stderr, "s3cret")
			assert.Equal(t, before, names(t, filepath.Dir(entry)))
		})
	}
}

func TestSecretInitNamesTheDefaultFile(t *testing.T) {
	entry := newManifest(t, nil)
	file := filepath.Join(filepath.Dir(entry), "vault-shop.yaml")
	require.NoError(t, os.WriteFile(entry, []byte("kind: manifest\nid: 01ARZ3NDEKTSV4RRFFQ69G5FAV\ninclude: [o.yaml]\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(entry), "o.yaml"), []byte("kind: service\n"), 0o600))

	code, _, stderr := run(t, "secret", "init", "shop", "-f", entry)
	assert.NotZero(t, code)
	assert.Contains(t, stderr, "does not include "+file)

	require.NoError(t, os.WriteFile(file, nil, 0o600))
	code, _, stderr = run(t, "secret", "init", "shop", "-f", entry)
	assert.NotZero(t, code)
	assert.Contains(t, stderr, file+" cannot be created\n  → file exists")
}

func TestSecretLsQuotesANameThatIsNotAWellFormedKey(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	entry := newManifest(t, map[string]string{"v.yaml": "kind: vault\nnamespace: shop\nrecipient: " + recipient +
		"\nsecrets:\n  A: x\n  \"B\\e[2K\\rC\\nD\": x\n"})

	code, stdout, stderr := run(t, "secret", "ls", "shop", "-f", entry)

	require.Zero(t, code, stderr)
	assert.Equal(t, "A\n"+`"B\x1b[2K\rC\nD"`+"\n", stdout)
}

// The test runs itself as a subprocess, because SIGPIPE ends a process only for a
// write to its own standard output or error.
func TestSecretInitLeavesNoVaultWhenTheOutputIsClosed(t *testing.T) {
	if entry := os.Getenv("VPG_INFRA_TEST_ENTRY"); entry != "" {
		app := newApp(buildInfo{Version: "7.0.0"}, appOptions{
			Update: func(c *update.Config) {
				c.StateDir = t.TempDir()
				c.IsTerminal = func() bool { return false }
			},
		})
		os.Exit(app.ExecuteArgs(&spec.Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr},
			[]string{"secret", "init", "shop", "-f", entry}))
	}
	for name, closeStderr := range map[string]bool{"stdout": false, "stdout and stderr": true} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, nil)
			r, w, err := os.Pipe()
			require.NoError(t, err)
			require.NoError(t, r.Close())
			defer func() { _ = w.Close() }()
			cmd := exec.Command(os.Args[0], "-test.run=^TestSecretInitLeavesNoVaultWhenTheOutputIsClosed$")
			cmd.Env = append(os.Environ(), "VPG_INFRA_TEST_ENTRY="+entry)
			cmd.Stdout = w
			if closeStderr {
				cmd.Stderr = w
			}

			err = cmd.Run()

			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit)
			assert.Positive(t, exit.ExitCode(), "the command fails and is not killed by a signal")
			assert.Equal(t, []string{"vpg-infra.yaml"}, names(t, filepath.Dir(entry)))
		})
	}
}

func TestSecretSetKeepsTheRestOfTheFile(t *testing.T) {
	identity, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	before := "# vaults\r\nkind: database\r\nname: orders # é\r\n---\r\nkind: vault\r\nnamespace: shop\r\nrecipient: " + recipient +
		"\r\nsecrets:\r\n  # first\r\n  A: TODO\r\n"
	after := "\r\n  # last\r\n  B: \"x\" # b\r\n--- # next\r\nkind: vault\r\nnamespace: other\r\nsecrets: {A: 'y'}"
	entry := newManifest(t, map[string]string{"v.yaml": before + after})
	file := filepath.Join(filepath.Dir(entry), "v.yaml")
	require.NoError(t, os.Chmod(file, 0o640))

	code, _, stderr := runWith(t, "value", "secret", "set", "shop", "A", "-f", entry)
	require.Zero(t, code, stderr)
	assert.Contains(t, stderr, `encrypting to "`+recipient+`"`)
	assert.Contains(t, stderr, `encrypted to "`+recipient+`"`)

	got := read(t, file)
	assert.True(t, strings.HasPrefix(got, strings.TrimSuffix(before, "TODO\r\n")+"|\r\n"), got)
	assert.True(t, strings.HasSuffix(got, after), got)
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o640), info.Mode())
	v, err := findVault(entry, "shop")
	require.NoError(t, err)
	value, err := secretstore.Decrypt(v.Secrets["A"], identity)
	require.NoError(t, err)
	assert.Equal(t, "value", string(value))
}

func TestSecretSetQuotesTheRecipient(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	entry := newManifest(t, map[string]string{"v.yaml": "kind: vault\nnamespace: shop\nrecipient: \"" + recipient +
		"\\r    \"\nsecrets: {}\n"})

	code, _, stderr := runWith(t, "value", "secret", "set", "shop", "A", "-f", entry)

	require.Zero(t, code, stderr)
	assert.NotContains(t, stderr, "\r")
	assert.Contains(t, stderr, `encrypting to "`+recipient+`\r    "`)
	assert.Contains(t, stderr, `encrypted to "`+recipient+`\r    "`)
}

func TestSecretSetRefusals(t *testing.T) {
	identity, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	vault := func(recipient string) string {
		return "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets:\n  A: x\n"
	}
	good := vault(recipient)
	for name, tc := range map[string]struct {
		content, stdin string
		args           []string
		want           string
	}{
		"no vault":                 {good, "s3cret", []string{"other", "A"}, "no vault"},
		"two vaults":               {good + "---\n" + good, "s3cret", []string{"shop", "A"}, "v.yaml:7: a second vault"},
		"malformed recipient":      {vault(identity), "s3cret", []string{"shop", "A"}, "v.yaml:3: recipient: want"},
		"no recipient":             {vault(""), "s3cret", []string{"shop", "A"}, "v.yaml:3: recipient: want"},
		"malformed key":            {good, "", []string{"shop", "A=s3cret"}, "KEY is not valid"},
		"value as argument":        {good, "", []string{"shop", "A", "s3cret"}, "exactly 2"},
		"value as shorthand flags": {good, "", []string{"shop", "A", "-s3cret"}, secretUsageRefusal},
		"value as long flag":       {good, "", []string{"shop", "A", "--s3cret"}, secretUsageRefusal},
		"value as bad syntax":      {good, "", []string{"shop", "A", "-----BEGIN s3cret"}, secretUsageRefusal},
		"value as flag value":      {good, "", []string{"shop", "A", "--json=s3cret"}, secretUsageRefusal},
		"value as file flag":       {good, "", []string{"shop", "A", "-fs3cret"}, "entry file (--file) cannot be opened"},
		"value as file path":       {good, "", []string{"shop", "A", "-fs3cret/x"}, "entry file (--file) cannot be opened"},
		"empty value":              {good, "\n", []string{"shop", "A"}, "the value is empty"},
		"unknown field":            {good + "extra: s3cret\n", "s3cret", []string{"shop", "A"}, "line 6: field extra not found"},
		"anchor":                   {strings.Replace(good, "x", "&a x", 1), "s3cret", []string{"shop", "A"}, "anchor"},
	} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, map[string]string{"v.yaml": tc.content})

			code, stdout, stderr := runWith(t, tc.stdin, append([]string{"secret", "set", "-f", entry}, tc.args...)...)

			assert.NotZero(t, code)
			if tc.want == secretUsageRefusal {
				assert.Equal(t, 2, code)
			}
			assert.Contains(t, stderr, tc.want)
			assert.NotContains(t, stdout+stderr, "s3cret")
			assert.NotContains(t, stdout+stderr, "AGE-SECRET-KEY")
			assert.Equal(t, tc.content, read(t, filepath.Join(filepath.Dir(entry), "v.yaml")))
			assert.Len(t, names(t, filepath.Dir(entry)), 2)
		})
	}
}

func TestSecretRefusesAnUnknownFlagWithoutQuotingIt(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown flag":       {"secret", "--s3cret"},
		"unknown subcommand": {"secret", "s3cret"},
		"log level":          {"secret", "set", "shop", "A", "--log-level=s3cret"},
		"log format":         {"secret", "set", "shop", "A", "--log-format=s3cret"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runWith(t, "", args...)

			assert.Equal(t, 2, code)
			assert.Contains(t, stderr, secretUsageRefusal)
			assert.NotContains(t, stdout+stderr, "s3cret")
		})
	}
}

func TestReadValueRefusesPipedInputAfterAnInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	inv := &spec.Invocation{Env: &spec.Env{Stdin: strings.NewReader("part")}}

	value, err := readValue(ctx, inv, "")

	assert.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, value)
}

func TestReadValueStopsAtAnInterruptWhileThePipeIsOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, w := io.Pipe()
	defer func() { _ = w.Close() }()
	inv := &spec.Invocation{Env: &spec.Env{Stdin: r}}
	type result struct {
		value []byte
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := readValue(ctx, inv, "")
		done <- result{value, err}
	}()
	_, err := w.Write([]byte("part")) // returns once the value is being read
	require.NoError(t, err)

	cancel()

	select {
	case got := <-done:
		assert.ErrorIs(t, got.err, context.Canceled)
		assert.Nil(t, got.value)
	case <-time.After(5 * time.Second):
		t.Fatal("readValue still waits for the pipe")
	}
}

func TestReadValueKeepsALongPipedValueWhole(t *testing.T) {
	want := strings.Repeat("0123456789\n", 1000)
	inv := &spec.Invocation{Env: &spec.Env{Stdin: strings.NewReader(want + "\n")}}

	value, err := readValue(context.Background(), inv, "")

	require.NoError(t, err)
	assert.Equal(t, want, string(value))
}

// cancelAfterEOF cancels a context shortly after its input has ended.
type cancelAfterEOF struct {
	io.Reader
	cancel context.CancelFunc
}

func (r cancelAfterEOF) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if errors.Is(err, io.EOF) {
		time.AfterFunc(20*time.Millisecond, r.cancel)
	}
	return n, err
}

func TestReadValueWaitsForAnInterruptThatFollowsTheInput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	inv := &spec.Invocation{Env: &spec.Env{Stdin: cancelAfterEOF{strings.NewReader("part"), cancel}}}

	value, err := readValue(ctx, inv, "")

	assert.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, value)
}

// lateCancel is a context whose cancellation shows only after the first call of
// Err, as when an interrupt lands just after the input ends.
type lateCancel struct {
	context.Context
	calls int
}

func (c *lateCancel) Err() error {
	c.calls++
	if c.calls == 1 {
		return nil
	}
	return context.Canceled
}

func TestSecretSetKeepsTheVaultWhenTheInterruptFollowsTheInput(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	content := "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets:\n  A: x\n"
	entry := newManifest(t, map[string]string{"v.yaml": content})
	inv := spec.NewInvocation(&spec.Env{Stdin: strings.NewReader("part")}, []string{"shop", "A"},
		map[string]any{"file": entry})

	err = newSecretSet().Run(&lateCancel{Context: context.Background()}, inv)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, content, read(t, filepath.Join(filepath.Dir(entry), "v.yaml")))
}

func TestCheckPromptedRefusesALineTheTerminalMayHaveCut(t *testing.T) {
	short := []byte(strings.Repeat("s", maxPromptedValue-1))
	value, err := checkPrompted(short)
	require.NoError(t, err)
	assert.Equal(t, short, value)

	value, err = checkPrompted(append(short, 's'))
	assert.ErrorContains(t, err, "pipe it")
	assert.Nil(t, value)
}

func TestWritesRefuseASymlinkedManifestFolder(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	content := "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets:\n  A: x\n"
	for name, args := range map[string][]string{
		"secret set":  {"secret", "set", "shop", "A"},
		"secret rm":   {"secret", "rm", "shop", "A"},
		"secret init": {"secret", "init", "other"},
		"init":        {"init"},
	} {
		for kind, tc := range map[string]struct{ cwd, folder, link string }{
			"relative":                  {"", "link", "link"},
			"relative parent":           {"", "up/sub", "up"},
			"relative with ..":          {"", "../work/link", "../work/link"},
			"absolute, last part":       {"", "ABS/link", "ABS/link"},
			"absolute parent":           {"", "ABS/up/sub", "ABS/up"},
			"absolute, from elsewhere":  {"..", "ABS/up/sub", "ABS/up"},
			"entered through a symlink": {"link", ".", "link"},
			"entered below a symlink":   {"up/sub", ".", "up"},
		} {
			t.Run(name+" "+kind, func(t *testing.T) {
				base := t.TempDir()
				work, target := filepath.Join(base, "work"), filepath.Join(base, "target", "sub")
				require.NoError(t, os.MkdirAll(filepath.Join(work, ".git"), 0o700))
				require.NoError(t, os.MkdirAll(target, 0o700))
				require.NoError(t, os.Symlink(target, filepath.Join(work, "link")))
				require.NoError(t, os.Symlink(filepath.Dir(target), filepath.Join(work, "up")))
				want := []string{}
				if name != "init" {
					require.NoError(t, os.WriteFile(filepath.Join(target, "vpg-infra.yaml"),
						[]byte("kind: manifest\nid: 01ARZ3NDEKTSV4RRFFQ69G5FAV\ninclude: ['v*.yaml']\n"), 0o600))
					require.NoError(t, os.WriteFile(filepath.Join(target, "v.yaml"), []byte(content), 0o600))
					want = []string{"v.yaml", "vpg-infra.yaml"}
				}
				t.Chdir(filepath.Join(work, tc.cwd))
				folder := strings.Replace(tc.folder, "ABS", work, 1)
				link := strings.Replace(tc.link, "ABS", work, 1)

				code, stdout, stderr := runWith(t, "s3cret", append(args, "-f", folder+"/vpg-infra.yaml")...)

				assert.NotZero(t, code)
				assert.Empty(t, stdout)
				assert.Contains(t, stderr, "vpg-infra: "+link+" is a symlink, which is not written through")
				assert.ElementsMatch(t, want, names(t, target))
				if name != "init" {
					assert.Equal(t, content, read(t, filepath.Join(target, "v.yaml")))
				}
			})
		}
	}
}

// newTree makes, in a new folder whose path holds no symlink, the folders and then
// the symlinks given, each a name and its target, and returns the folder.
func newTree(t *testing.T, folders []string, links ...[2]string) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, folder := range folders {
		require.NoError(t, os.MkdirAll(filepath.Join(base, folder), 0o700))
	}
	for _, link := range links {
		require.NoError(t, os.Symlink(link[1], filepath.Join(base, link[0])))
	}
	return base
}

func TestOpenFolderChecksTheCheckout(t *testing.T) {
	// "repo" is a checkout, "worktree" one whose .git is a file, and "plain" none.
	// "nested" is a checkout outside the others.
	folders := []string{"repo/.git", "repo/real/sub", "worktree/real", "nested/.git", "nested/sub", "plain/real/sub", "else"}
	links := [][2]string{
		{"repo/link", "real"},
		{"repo/out", "../nested"},
		{"worktree/link", "real"},
		{"plain/link", "real"},
		{"above", "."},
		{"entry", "repo"},
	}
	const crossed = "leaves the current folder through a symlink"
	for name, tc := range map[string]struct{ cwd, file, want string }{
		"real folder":                       {"repo", "real/sub/m.yaml", ""},
		"checkout itself":                   {"repo", "m.yaml", ""},
		"up and down again":                 {"repo/real/sub", "../../real/sub/m.yaml", ""},
		"root folder":                       {"repo", "/m.yaml", ""},
		"missing folder":                    {"repo", "none/m.yaml", "open none: "},
		"absolute, from elsewhere":          {"else", "BASE/repo/link/sub/m.yaml", "BASE/repo/link is a symlink"},
		"relative, from elsewhere":          {"else", "../repo/link/sub/m.yaml", "../repo/link is a symlink"},
		"to another checkout":               {"repo", "out/sub/m.yaml", "out is a symlink"},
		"to another checkout's top":         {"else", "BASE/repo/out/m.yaml", "BASE/repo/out is a symlink"},
		"worktree":                          {"else", "../worktree/link/m.yaml", "../worktree/link is a symlink"},
		"entered through a symlink":         {"repo/link", "m.yaml", "link is a symlink"},
		"entered below a symlink":           {"repo/link/sub", "m.yaml", "link is a symlink"},
		"entered through one, then up":      {"repo/out", "../real/m.yaml", "open ../real: "},
		"entered through one, other place":  {"repo/out", "../else/m.yaml", crossed},
		"symlink above the checkout":        {"else", "BASE/above/repo/real/m.yaml", ""},
		"entered through one above":         {"above/repo/real", "../m.yaml", ""},
		"symlink to the checkout":           {"else", "../entry/real/m.yaml", ""},
		"both above and in the checkout":    {"else", "BASE/above/repo/link/m.yaml", "BASE/above/repo/link is a symlink"},
		"no checkout, last folder":          {"else", "../plain/link/m.yaml", "../plain/link is a symlink"},
		"no checkout, entered by a symlink": {"plain/link", "m.yaml", "link is a symlink"},
		"no checkout, folder above":         {"plain", "link/sub/m.yaml", ""},
		".. after a symlink":                {"repo", "out/../real/m.yaml", ""},
		".. to a symlink":                   {"repo", "real/../link/m.yaml", "link is a symlink"},
	} {
		t.Run(name, func(t *testing.T) {
			base := newTree(t, folders, links...)
			require.NoError(t, os.WriteFile(filepath.Join(base, "worktree", ".git"), []byte("gitdir: x\n"), 0o600))
			t.Chdir(filepath.Join(base, tc.cwd))

			root, err := openFolder(strings.Replace(tc.file, "BASE", base, 1))

			if tc.want == "" {
				require.NoError(t, err)
				assert.NoError(t, root.Close())
				return
			}
			require.Error(t, err)
			assert.Nil(t, root)
			want := strings.Replace(tc.want, "BASE", base, 1)
			if tc.want == crossed {
				assert.Contains(t, err.Error(), want)
			} else {
				assert.True(t, strings.HasPrefix(err.Error(), want), err)
			}
			if !strings.Contains(tc.file, "BASE") {
				assert.NotContains(t, err.Error(), base, "the error adds no path")
			}
		})
	}
}

// The system follows a symlink before the ".." after it. The file is written in the
// folder the path names without the two, which is the one checked.
func TestInitWritesWhereAPathWithDotsWasChecked(t *testing.T) {
	base := newTree(t, []string{"repo/.git", "other/sub"}, [2]string{"repo/link", "../other/sub"})
	t.Chdir(filepath.Join(base, "repo"))

	code, _, stderr := run(t, "init", "-f", "link/../vpg-infra.yaml")

	require.Zero(t, code, stderr)
	assert.FileExists(t, filepath.Join(base, "repo", "vpg-infra.yaml"))
	assert.Equal(t, []string{"sub"}, names(t, filepath.Join(base, "other")))
}

func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "real"), 0o700))
	file := filepath.Join(dir, "real", "a.yaml")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	require.NoError(t, os.Symlink("real/a.yaml", filepath.Join(dir, "link.yaml")))
	require.NoError(t, os.Symlink("real", filepath.Join(dir, "folder")))

	for _, name := range []string{"link.yaml", "folder/a.yaml", "../a.yaml"} {
		assert.Error(t, replaceFile(root, name, []byte("old"), []byte("new")), name)
	}
	assert.ErrorContains(t, replaceFile(root, "real/a.yaml", []byte("other"), []byte("new")), "changed while")
	assert.Equal(t, "old", read(t, file))

	require.NoError(t, replaceFile(root, "real/a.yaml", []byte("old"), []byte("new")))
	assert.Equal(t, "new", read(t, file))
	assert.Equal(t, []string{"a.yaml"}, names(t, filepath.Join(dir, "real")))
}

func TestReplaceFileLeavesTheFileOfAnotherWriter(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	file, temp := filepath.Join(dir, "a.yaml"), filepath.Join(dir, ".a.yaml.tmp")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(temp, []byte("theirs"), 0o600))

	err = replaceFile(root, "a.yaml", []byte("old"), []byte("new"))

	assert.ErrorContains(t, err, "another command may be changing a.yaml")
	assert.ErrorContains(t, err, temp, "the error names the file to remove")
	assert.Equal(t, "old", read(t, file))
	assert.Equal(t, "theirs", read(t, temp))
}

func TestNewULID(t *testing.T) {
	at := time.UnixMilli(1469922850259) // the time of 01ARZ3NDEK…
	a, b := newULID(at), newULID(at)
	assert.Regexp(t, `^01ARZ3NDEK[0-9A-HJKMNP-TV-Z]{16}$`, a)
	assert.NotEqual(t, a, b)
}

// feed returns an input that holds the chunks given and then stays silent, as a
// terminal does.
func feed(chunks ...string) chan chunk {
	input := make(chan chunk, len(chunks))
	for _, c := range chunks {
		input <- chunk{data: []byte(c)}
	}
	return input
}

func TestReadLine(t *testing.T) {
	for name, tc := range map[string]struct{ typed, want, err string }{
		"one line":                   {"s3cret\r", "s3cret", ""},
		"line feed":                  {"s3cret\n", "s3cret", ""},
		"CRLF is one break":          {"s3cret\r\n", "s3cret", ""},
		"empty line":                 {"\r", "", ""},
		"three lines":                {"-----BEGIN\rs3cret\r-----END\r", "", "pipe it"},
		"no break after second line": {"-----BEGIN\rs3cret", "", "pipe it"},
		"two CRLF lines":             {"-----BEGIN\r\ns3cret\r\n", "", "pipe it"},
		"second break":               {"s3cret\r\r", "", "pipe it"},
		"break after CRLF":           {"s3cret\r\n\n", "", "pipe it"},
		"backspace":                  {"s3x\bcret\r", "s3cret", ""},
		"delete removes a rune":      {"s3é\x7fcret\r", "s3cret", ""},
		"delete on an empty line":    {"\x7fs3cret\r", "s3cret", ""},
		"Ctrl-U":                     {"wrong\x15s3cret\r", "s3cret", ""},
		"Ctrl-C":                     {"s3cret\x03", "", errInterrupt.Error()},
		"Ctrl-C after the line":      {"s3cret\r\x03", "", errInterrupt.Error()},
		"Ctrl-D on an empty line":    {"\x04", "", io.EOF.Error()},
		"Ctrl-D within a line":       {"s3c\x04ret\r", "s3cret", ""},
		"paste, then Enter":          {"\x1b[200~s3cret\x1b[201~\r", "s3cret", ""},
		"paste with a break":         {"\x1b[200~s3cret\n\x1b[201~", "s3cret", ""},
		"paste with a CRLF":          {"\x1b[200~s3cret\r\n\x1b[201~", "s3cret", ""},
		"paste within a typed line":  {"s3\x1b[200~cr\x1b[201~et\r", "s3cret", ""},
		"paste with two breaks":      {"\x1b[200~s3cret\n\n\x1b[201~", "", "pipe it"},
		"paste of two lines":         {"\x1b[200~-----BEGIN\ns3cret\x1b[201~", "", "pipe it"},
		"input after a paste's line": {"\x1b[200~s3cret\n\x1b[201~\r", "", "pipe it"},
		"paste after the line":       {"-----BEGIN\r\x1b[200~s3cret\x1b[201~", "", "pipe it"},
		"Ctrl-C in a paste":          {"\x1b[200~s3cret\n\x03", "", errInterrupt.Error()},
		"editing keys in a paste":    {"\x1b[200~\x04a\b\x15\x7f\x1b[201~\r", "\x04a\b\x15\x7f", ""},
		"arrow key":                  {"s3\x1b[Dcret\r", "s3\x1b[Dcret", ""},
		"almost a marker":            {"\x1b[20\x1b[202~\r", "\x1b[20\x1b[202~", ""},
		"Escape before a paste":      {"\x1b\x1b[200~s3cret\x1b[201~\r", "\x1bs3cret", ""},
		"Escape after the line":      {"s3cret\r\x1b", "", "pipe it"},
		"arrow key after the line":   {"s3cret\r\x1b[D", "", "pipe it"},
		"two Escapes after the line": {"s3cret\r\x1b\x1b[201~", "", "pipe it"},
	} {
		for split, chunks := range map[string][]string{
			"in one read":  {tc.typed},
			"byte by byte": bytewise(tc.typed),
		} {
			t.Run(name+" "+split, func(t *testing.T) {
				input := feed(chunks...)

				value, err := readLine(context.Background(), input)

				assert.Empty(t, input, "input left for the shell")
				if tc.err != "" {
					require.ErrorContains(t, err, tc.err)
					assert.NotContains(t, err.Error(), "s3cret")
					assert.Nil(t, value)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, tc.want, string(value))
			})
		}
	}
}

func TestReadLineWaitsForTheEndOfAMarkedPaste(t *testing.T) {
	for name, tc := range map[string]struct {
		chunks    []string
		want, err string
	}{
		"second line":             {[]string{"\x1b[200~-----BEGIN\n", "s3cret\n", "\x1b[201~"}, "", "pipe it"},
		"end marker":              {[]string{"\x1b[200~s3cret\n", "\x1b[201~"}, "s3cret", ""},
		"half of the end marker":  {[]string{"\x1b[200~s3cret\n\x1b[2", "01~"}, "s3cret", ""},
		"paste right after Enter": {[]string{"-----BEGIN\r\x1b[200~", "s3cret", "\x1b[201~"}, "", "pipe it"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				input := make(chan chunk, len(tc.chunks))
				go func() {
					for _, c := range tc.chunks {
						input <- chunk{data: []byte(c)}
						time.Sleep(100 * pasteWait)
					}
				}()

				value, err := readLine(t.Context(), input)

				synctest.Wait()
				assert.Equal(t, tc.want, string(value))
				if tc.err != "" {
					assert.ErrorContains(t, err, tc.err)
				} else {
					assert.NoError(t, err)
				}
				time.Sleep(1000 * pasteWait)
				assert.Empty(t, input, "input left for the shell")
			})
		})
	}
}

func TestReadLineStopsInAMarkedPaste(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 100*pasteWait)
		defer cancel()

		value, err := readLine(ctx, feed("\x1b[200~s3cret\n"))

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Nil(t, value)
	})
}

// bytewise splits s into strings of one byte.
func bytewise(s string) []string {
	var out []string
	for i := range len(s) {
		out = append(out, s[i:i+1])
	}
	return out
}

func TestReadLineEndsWithoutAValue(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	value, err := readLine(canceled, feed())
	assert.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, value)

	input := make(chan chunk, 1)
	input <- chunk{data: []byte("part"), err: io.ErrUnexpectedEOF}
	value, err = readLine(context.Background(), input)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Nil(t, value)
}

func TestCheckPromptedRefusesAControlCharacter(t *testing.T) {
	for _, typed := range []string{"s3cret\x1a", "s3\x1b[Dcret", "\x00", "s3\x7fcret"} {
		value, err := checkPrompted([]byte(typed))
		assert.ErrorContains(t, err, "control character")
		assert.Nil(t, value)
	}

	value, err := checkPrompted([]byte("a\tb é"))
	require.NoError(t, err)
	assert.Equal(t, "a\tb é", string(value))
}

func TestSecretInitRemovesTheVaultWhenTheManifestDoesNotLoad(t *testing.T) {
	entry := newManifest(t, map[string]string{"v.yaml": "s3cret\n"})

	code, stdout, stderr := run(t, "secret", "init", "shop", "-f", entry)

	assert.NotZero(t, code)
	assert.Empty(t, stdout, "no key is shown for a vault that is not there")
	assert.Contains(t, stderr, "v.yaml:1: document has no kind")
	assert.Equal(t, []string{"v.yaml", "vpg-infra.yaml"}, names(t, filepath.Dir(entry)))
}

func TestSecretRm(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	head := "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets:\n"
	for name, tc := range map[string]struct {
		entries, namespace, key string
		want, left              string
		refused                 bool
	}{
		"well-formed key":  {"  A: x\n  B: y\n", "shop", "A", "removed A from ", "  B: y\n", false},
		"other key":        {"  \"A\\rB\": x\n  B: y\n", "shop", "A\rB", `removed "A\rB" from `, "  B: y\n", false},
		"no vault":         {"  A: x\n", "other", "A", "no vault for this namespace", "  A: x\n", true},
		"entry with a tag": {"  A: !!str s3cret\n", "shop", "A", "edit the file by hand", "  A: !!str s3cret\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, map[string]string{"v.yaml": head + tc.entries})

			code, _, stderr := run(t, "secret", "rm", tc.namespace, tc.key, "-f", entry)

			assert.Equal(t, tc.refused, code != 0, stderr)
			assert.Contains(t, stderr, tc.want)
			assert.NotContains(t, stderr, "s3cret")
			assert.Equal(t, head+tc.left, read(t, filepath.Join(filepath.Dir(entry), "v.yaml")))
		})
	}
}

func TestSecretLsFailsWithoutAVault(t *testing.T) {
	code, stdout, stderr := run(t, "secret", "ls", "shop", "-f", newManifest(t, map[string]string{"v.yaml": "kind: database\n"}))

	assert.NotZero(t, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "no vault for this namespace")
}

// closedWriter refuses every write.
type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestSecretLsReportsAnOutputItCannotWrite(t *testing.T) {
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	entry := newManifest(t, map[string]string{"v.yaml": "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets: {A: x}\n"})
	inv := spec.NewInvocation(&spec.Env{Stdout: closedWriter{}}, []string{"shop"}, map[string]any{"file": entry})

	assert.ErrorIs(t, newSecretLs().Run(t.Context(), inv), io.ErrClosedPipe)
}

func TestReadValueReportsAnInputItCannotRead(t *testing.T) {
	stdin := io.MultiReader(strings.NewReader("part"), iotest.ErrReader(io.ErrUnexpectedEOF))

	value, err := readValue(t.Context(), &spec.Invocation{Env: &spec.Env{Stdin: stdin}}, "")

	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Nil(t, value)
}

func TestReadValueDoesNotAskWhereItCannotHideTheAnswer(t *testing.T) {
	file, err := os.Open(newManifest(t, nil)) // a file has no terminal mode to change
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	for name, stdin := range map[string]io.Reader{"no file": strings.NewReader("s3cret\n"), "no terminal": file} {
		t.Run(name, func(t *testing.T) {
			var stderr strings.Builder
			env := &spec.Env{Stdin: stdin, Stderr: &stderr, Terminal: func(spec.Stream) bool { return true }}

			value, err := readValue(t.Context(), &spec.Invocation{Env: env}, "Value: ")

			assert.Error(t, err)
			assert.Nil(t, value)
			assert.NotContains(t, stderr.String(), "Value: ")
		})
	}
}

func TestReplaceFileKeepsAFileWhoseTemporaryNameIsTooLong(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	name := strings.Repeat("a", 255) // the longest name a folder holds
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600))

	assert.Error(t, replaceFile(root, name, []byte("old"), []byte("new")))

	assert.Equal(t, "old", read(t, filepath.Join(dir, name)))
	assert.Equal(t, []string{name}, names(t, dir))
}
