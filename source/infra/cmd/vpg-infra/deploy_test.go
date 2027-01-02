package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/update"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/secretstore"
)

const cloudCluster = `kind: cluster
name: main
base_domain: example.com
backups:
  endpoint: https://s3.example.com
  bucket: example-backups
  access_key_id: vault:A
  secret_access_key: vault:A
`

// newCloud writes a cloud manifest whose global vault has the recipient returned
// with the entry file and the private key.
func newCloud(t *testing.T, more map[string]string) (entry, identity string) {
	t.Helper()
	identity, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	armored, err := secretstore.Encrypt([]byte("v"), recipient)
	require.NoError(t, err)
	vault := "kind: vault\nnamespace: global\nrecipient: " + recipient + "\nsecrets:\n  A: |\n"
	for _, line := range strings.Split(strings.TrimSpace(armored), "\n") {
		vault += "    " + line + "\n"
	}
	files := map[string]string{"vault-global.yaml": vault, "v-cluster.yaml": cloudCluster}
	for name, content := range more {
		files[name] = content
	}
	return newManifest(t, files), identity
}

func gitCommit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "c"},
	} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

func TestCommitTimeReadsASignedCommit(t *testing.T) {
	keys := t.TempDir()
	key := filepath.Join(keys, "key")
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput()
	require.NoError(t, err, string(out))
	public, err := os.ReadFile(key + ".pub")
	require.NoError(t, err)
	signers := filepath.Join(keys, "allowed_signers")
	require.NoError(t, os.WriteFile(signers, append([]byte("t@example.com "), public...), 0o600))

	dir := t.TempDir()
	entry := filepath.Join(dir, "v-cluster.yaml")
	require.NoError(t, os.WriteFile(entry, []byte(cloudCluster), 0o600))
	t.Setenv("GIT_AUTHOR_DATE", "1000000000 +0000")
	t.Setenv("GIT_COMMITTER_DATE", "1500000000 +0000")
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@example.com"},
		{"config", "gpg.format", "ssh"},
		{"config", "gpg.ssh.program", "ssh-keygen"},
		{"config", "gpg.ssh.allowedSignersFile", signers},
		{"config", "user.signingkey", key},
		{"config", "log.showSignature", "true"},
		{"add", "-A"},
		{"commit", "-q", "-S", "-m", "c"},
	} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}

	got, err := commitTime(context.Background(), entry, nil)
	require.NoError(t, err)
	assert.Equal(t, time.Unix(1500000000, 0), got)
}

// runConnected runs the App with stdin, connecting to clusters through connect.
func runConnected(t *testing.T, connect connectFunc, source update.Source, stdin string, args ...string) (int, string, string) {
	t.Helper()
	return runApp(t, appOptions{
		Connect: connect,
		Update: func(c *update.Config) {
			c.StateDir = t.TempDir()
			c.IsTerminal = func() bool { return false }
			c.Source = source
		},
	}, stdin, args...)
}

// noConnection fails the test when a command reaches for a cluster.
func noConnection(t *testing.T) connectFunc {
	return func(context.Context, resource.Cluster) (*rest.Config, func(), error) {
		t.Error("the command connected to the cluster")
		return nil, nil, errors.New("no connection")
	}
}

func TestDeployRefusesBeforeItConnects(t *testing.T) {
	refused := func(t *testing.T, entry, want string) {
		t.Helper()
		code, _, stderr := runConnected(t, noConnection(t), nil, "", "deploy", "-f", entry)
		assert.NotZero(t, code)
		assert.Contains(t, stderr, want)
	}
	change := func(t *testing.T, entry, name, content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(entry), name), []byte(content), 0o600))
	}

	t.Run("invalid manifest", func(t *testing.T) {
		entry := newManifest(t, map[string]string{"v.yaml": "kind: nothing\n"})
		refused(t, entry, "unknown kind")
	})
	t.Run("infra manifest", func(t *testing.T) {
		entry := newManifest(t, map[string]string{"v.yaml": "kind: database\nname: orders\nnamespace: shop\nserver: global/postgres/main\n"})
		refused(t, entry, "not yet supported")
	})
	t.Run("no git checkout", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		refused(t, entry, "not in a git checkout")
	})
	t.Run("commit dated in the future", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		t.Setenv("GIT_COMMITTER_DATE", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+" +0000")
		gitCommit(t, filepath.Dir(entry))
		refused(t, entry, "dated in the future")
	})
	t.Run("commit dated past what time.Time holds", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		dir := filepath.Dir(entry)
		gitCommit(t, dir)
		run := func(stdin string, args ...string) string {
			cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
			cmd.Stdin = strings.NewReader(stdin)
			out, err := cmd.Output()
			require.NoError(t, err)
			return strings.TrimSpace(string(out))
		}
		// git commit refuses such a date, so the commit object is written as is.
		commit := "tree " + run("", "rev-parse", "HEAD^{tree}") + "\n" +
			"author t <t@example.com> 0 +0000\n" +
			"committer t <t@example.com> 9223372036854775807 +0000\n\nc\n"
		run("", "update-ref", "HEAD", run(commit, "hash-object", "-t", "commit", "-w", "--literally", "--stdin"))
		refused(t, entry, "dated in the future")
	})
	t.Run("uncommitted change", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		gitCommit(t, filepath.Dir(entry))
		change(t, entry, "v-cluster.yaml", cloudCluster+"# changed\n")
		refused(t, entry, "uncommitted or untracked")
	})
	t.Run("untracked file", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		gitCommit(t, filepath.Dir(entry))
		change(t, entry, "new.txt", "x")
		refused(t, entry, "new.txt")
	})
	t.Run("deleted file", func(t *testing.T) {
		entry, _ := newCloud(t, map[string]string{"v-gone.yaml": ""})
		gitCommit(t, filepath.Dir(entry))
		require.NoError(t, os.Remove(filepath.Join(filepath.Dir(entry), "v-gone.yaml")))
		refused(t, entry, "v-gone.yaml")
	})
	t.Run("ignored file", func(t *testing.T) {
		entry, _ := newCloud(t, map[string]string{".gitignore": "v-cluster.yaml\n"})
		gitCommit(t, filepath.Dir(entry))
		refused(t, entry, "a file of the manifest is not committed")
	})
	t.Run("tracked files that form a bare repository", func(t *testing.T) {
		entry, _ := newCloud(t, nil)
		checkout := t.TempDir()
		folder := filepath.Join(checkout, "cloud")
		require.NoError(t, os.Rename(filepath.Dir(entry), folder))
		entry = filepath.Join(folder, filepath.Base(entry))
		marker := filepath.Join(t.TempDir(), "ran")
		config := "[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tworktree = .\n"
		for name, content := range map[string]string{
			"HEAD":           "ref: refs/heads/main\n",
			"objects/keep":   "",
			"refs/keep":      "",
			"config":         config,
			".gitattributes": "* filter=x\n",
		} {
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o700))
			change(t, entry, name, content)
		}
		// git runs a clean filter on a file in the index whose stat data differs.
		out, err := exec.Command("git", "--git-dir="+folder, "--work-tree="+folder, "add", filepath.Base(entry)).CombinedOutput()
		require.NoError(t, err, "%s", out)
		change(t, entry, "config", config+"[filter \"x\"]\n\tclean = \"touch '"+marker+"'; cat\"\n")
		gitCommit(t, checkout)
		require.NoError(t, os.Chtimes(entry, time.Unix(0, 0), time.Unix(0, 0)))
		out, err = exec.Command("git", "-C", checkout, "log", "-1", "--format=%ct").Output()
		require.NoError(t, err)

		got, err := commitTime(context.Background(), entry, nil)
		assert.NoError(t, err)
		assert.Equal(t, strings.TrimSpace(string(out)), strconv.FormatInt(got.Unix(), 10))
		assert.NoFileExists(t, marker)
	})
}

func TestVaultKeySetRefusesWithoutShowingTheKey(t *testing.T) {
	entry, global := newCloud(t, map[string]string{"v-namespace.yaml": "kind: namespace\nname: shop\n" +
		"manifest: 01BX5ZZKBKACTAV9WEVGEMMVS0\nrepository: example/shop\nmemory: 1Gi\ncpu: \"1\"\n"})
	other, _, err := secretstore.GenerateIdentity()
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		stdin, want string
		args        []string
	}{
		"another vault's key": {other, "not the one of the vault's recipient", []string{"global"}},
		"global key":          {global, "the key is that of the vault at", []string{"shop"}},
		"not a key":           {"AGE-SECRET-KEY-1NOPE", "does not hold a vault key", []string{"global"}},
		"unknown namespace":   {other, "declares no such namespace", []string{"AGE-SECRET-KEY-1NOPE"}},
		"key as a flag":       {"", vaultUsageRefusal, []string{"global", "--AGE-SECRET-KEY-1NOPE"}},
		"key as the file":     {other, "cannot be opened", []string{"global", "-fAGE-SECRET-KEY-1NOPE"}},
	} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"vault", "key", "set", "-f", entry}, tc.args...)
			code, stdout, stderr := runConnected(t, noConnection(t), nil, tc.stdin, args...)
			assert.NotZero(t, code)
			assert.Contains(t, stderr, tc.want)
			assert.NotContains(t, stdout+stderr, "AGE-SECRET-KEY-1NOPE")
			assert.NotContains(t, stdout+stderr, other)
			assert.NotContains(t, stdout+stderr, global)
		})
	}
}

func TestVaultKeySetShowsTheHostBeforeItReadsTheKey(t *testing.T) {
	entry, _ := newCloud(t, nil)
	code, _, stderr := runConnected(t, noConnection(t), nil, "", "vault", "key", "set", "global", "-f", entry)
	assert.NotZero(t, code)
	assert.Contains(t, stderr, `storing the key at "main.example.com"`)
}

func TestCheckVaultKeyAcceptsTheRecipientTheNamespaceShares(t *testing.T) {
	vaults := []resource.Vault{{Namespace: "global", Recipient: "age1shared"}, {Namespace: "shop", Recipient: "age1shared"}}
	assert.NoError(t, checkVaultKey(vaults, "shop", "age1shared"))
	assert.Error(t, checkVaultKey(vaults, "blog", "age1shared"))
}
