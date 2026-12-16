package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/infra/v6/internal/pki"
)

// captureStderr swaps os.Stderr for the duration of fn and returns what it wrote.
func captureStderr(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	runErr := fn()
	require.NoError(t, w.Close())
	os.Stderr = orig
	out, _ := io.ReadAll(r)
	return string(out), runErr
}

// captureBoth returns what fn wrote to stdout and to stderr.
func captureBoth(t *testing.T, fn func() error) (stdout, stderr string, err error) {
	t.Helper()
	stderr, err = captureStderr(t, func() error {
		var inner error
		stdout, inner = captureStdout(t, fn)
		return inner
	})
	return stdout, stderr, err
}

// The commands print the next step an operator must take, in the vipengele-infra
// binary's own name. These tests pin that guidance: it is the only place the
// operator learns what to run next.

func TestPkiInitGuidesTheOperator(t *testing.T) {
	dir, _ := pkiFixture(t)
	stdout, stderr, err := captureBoth(t, func() error { return runPkiInit(dir, "prd", "", "") })
	require.NoError(t, err)

	assert.Contains(t, stdout, "AGE-SECRET-KEY-", "the offline root identity goes to stdout, and only it")
	assert.Contains(t, stderr, "the offline root identity below is shown ONCE")
	assert.Contains(t, stderr, pki.RootIdentityEnvVar)
	assert.Contains(t, stderr, "vipengele-infra pki intermediate")
	assert.Contains(t, stderr, "vipengele-infra pki add prd <name> --topology two-tier|root-only")
}

func TestPkiAddGuidesTheOperatorToMintIntermediates(t *testing.T) {
	dir, _ := pkiFixture(t)
	require.NoError(t, runPkiInit(dir, "prd", "", ""))

	out, err := captureStdout(t, func() error { return runPkiAdd(dir, "prd", "wardnet-mesh", pki.TopologyTwoTier, "") })
	require.NoError(t, err)
	assert.Contains(t, out, "mint a per-scope intermediate")
	assert.Contains(t, out, "vipengele-infra pki intermediate prd wardnet-mesh global")
	assert.Contains(t, out, "intermediate minting needs the offline root identity in "+pki.RootIdentityEnvVar)
}

func TestPkiRotateGuidance(t *testing.T) {
	leaf, err := captureStdout(t, func() error { return runPkiRotateLeaf("prd", "wardnet-mesh") })
	require.NoError(t, err)
	assert.Contains(t, leaf, "released service also gets a fresh leaf from `vipengele-infra releases deploy`")

	dir, _, _ := mintedIntermediate(t)
	inter, err := captureStdout(t, func() error { return runPkiRotateIntermediate(dir, "prd", "wardnet-mesh", "global") })
	require.NoError(t, err)
	assert.Contains(t, inter, "re-mint leaves from the new intermediate")
	assert.Contains(t, inter, "vipengele-infra pki renew prd")

	root, err := captureStdout(t, func() error { return runPkiRotateRoot(dir, "prd", "wardnet-mesh", false) })
	require.NoError(t, err)
	assert.Contains(t, root, "once every consumer trusts the new root")
	assert.Contains(t, root, "vipengele-infra pki rotate prd wardnet-mesh --root --finalize")
}

func TestSecretGuidance(t *testing.T) {
	dir := secretFixture(t)
	stdout, stderr, err := captureBoth(t, func() error { return runSecretInit(dir, "prd", "") })
	require.NoError(t, err)
	assert.Contains(t, stdout, "AGE-SECRET-KEY-")
	assert.Contains(t, stderr, "the master identity below is shown ONCE")
	assert.Contains(t, stderr, "vipengele-infra secret set prd <service> <KEY>")

	out, err := captureStdout(t, func() error { return runSecretWrite(dir, "prd", "api", "API_TOKEN", true, false) })
	require.NoError(t, err)
	assert.Contains(t, out, "vipengele-infra service restart prd api", "a service secret needs a restart to take effect")
}

// failOnWriter fails the write that carries marker, so the error path of one
// specific print is reachable.
type failOnWriter struct {
	buf    bytes.Buffer
	marker string
}

func (w *failOnWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.marker) {
		return 0, errors.New("disk full")
	}
	return w.buf.Write(p)
}

func TestRenderInstancesReportsAFailedStaleCallout(t *testing.T) {
	w := &failOnWriter{marker: "instance(s) STALE"}
	err := renderInstances(w, []instance{
		{Target: targets()[0], State: "active", Running: "beef", OnDisk: "cafe"},
	}, "prd", "ddns")
	require.ErrorContains(t, err, "disk full")
}

func TestReturnsAreZeroOnError(t *testing.T) {
	ttl, err := resolveTTL("48h", 24*time.Hour)
	require.Error(t, err)
	assert.Zero(t, ttl, "no TTL comes back with an error")

	t.Setenv("VIPENGELE_INFRA_DEPLOY_KEY", "")
	t.Setenv("VIPENGELE_INFRA_DEPLOY_PRIVATE_KEY", "")
	path, cleanup, err := resolveSSHKey("")
	require.ErrorContains(t, err, "SSH deploy key required")
	assert.Empty(t, path, "no key path comes back with an error")
	assert.NotNil(t, cleanup)
}
