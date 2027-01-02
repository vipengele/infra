package connect

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/resource"
)

var testCluster = resource.Cluster{Name: "main", BaseDomain: "example.com"}

// TestMain lets the test binary stand in for ssh, through a link of that name.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "ssh" {
		fakeSSH(os.Args[1:])
	}
	os.Exit(m.Run())
}

// fakeSSH records its arguments in $FAKE/args and its process id in $FAKE/pid. A
// SIGTERM makes it create $FAKE/sigterm and exit. It fails like ssh with the text
// of $FAKE/ssh-error when there is one. Otherwise it forwards the address of -L to
// $FAKE_API and runs the remote command here.
func fakeSSH(args []string) {
	dir := os.Getenv("FAKE")
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	// The handler is in place before the pid file says that this process runs.
	terminated := make(chan os.Signal, 1)
	signal.Notify(terminated, syscall.SIGTERM)
	go func() {
		<-terminated
		check(os.WriteFile(filepath.Join(dir, "sigterm"), nil, 0o600))
		os.Exit(255)
	}()
	check(os.WriteFile(filepath.Join(dir, "args"), []byte(strings.Join(args, "\n")), 0o600))
	check(os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o600))
	if message, err := os.ReadFile(filepath.Join(dir, "ssh-error")); err == nil {
		_, _ = os.Stderr.Write(message)
		os.Exit(255)
	}
	l, err := net.Listen("tcp", strings.TrimSuffix(args[slices.Index(args, "-L")+1], ":"+apiAddress))
	check(err)
	go func() {
		for {
			in, err := l.Accept()
			check(err)
			out, err := net.Dial("tcp", os.Getenv("FAKE_API"))
			check(err)
			go func() { _, _ = io.Copy(out, in) }()
			go func() { _, _ = io.Copy(in, out) }()
		}
	}()
	cmd := exec.Command("sh", "-c", args[len(args)-1])
	// The command gets pipes of this process, not its files, so that they close when
	// this process is killed.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, struct{ io.Writer }{os.Stdout}, struct{ io.Writer }{os.Stderr}
	if cmd.Run() != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// node puts a fake ssh on the PATH, whose node holds kubeconfig. Its cat reads the
// file only as root, which the login is when root is set and its sudo gives when
// sudo is set. It returns the folder of the fakes.
func node(t *testing.T, kubeconfig string, root, sudo bool) string {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	require.NoError(t, err)
	require.NoError(t, os.Symlink(self, filepath.Join(dir, "ssh")))
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700))
	}
	write("kubeconfig", kubeconfig)
	write("cat", `#!/bin/sh
[ $# = 0 ] && exec /bin/cat
[ "$1" = `+kubeconfigPath+` ] && [ -n "$FAKE_ROOT" ] && exec /bin/cat "$FAKE/kubeconfig"
echo "cat: Permission denied" >&2
exit 1
`)
	write("sudo", `#!/bin/sh
[ "$1" = -n ] && [ -n "$FAKE_SUDO" ] && shift && FAKE_ROOT=1 exec "$@"
echo "sudo: a password is required" >&2
exit 1
`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("FAKE", dir)
	set := map[bool]string{true: "1"}
	t.Setenv("FAKE_ROOT", set[root])
	t.Setenv("FAKE_SUDO", set[sudo])
	return dir
}

// api starts a TLS server and returns it with a kubeconfig that trusts it.
func api(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(server.Close)
	t.Setenv("FAKE_API", server.Listener.Addr().String())
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	return server, kubeconfigWith(string(certificate))
}

func encode(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// kubeconfigWith is a kubeconfig as k3s writes it.
func kubeconfigWith(ca string) string {
	return `apiVersion: v1
clusters:
- cluster:
    certificate-authority-data: ` + encode(ca) + `
    server: https://127.0.0.1:6443
  name: default
contexts:
- context:
    cluster: default
    user: default
  name: default
current-context: default
kind: Config
users:
- name: default
  user:
    client-certificate-data: ` + encode("cert") + `
    client-key-data: ` + encode("s3cret") + "\n"
}

// get asks the API through config. The test server wants no client certificate,
// and the one of the kubeconfig is no real one.
func get(config *rest.Config) error {
	config = rest.CopyConfig(config)
	config.CertData, config.KeyData = nil, nil
	client, err := rest.HTTPClientFor(config)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	response, err := client.Get(config.Host)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func TestOpenReachesTheAPIThroughTheTunnel(t *testing.T) {
	for name, login := range map[string]struct{ root, sudo bool }{"as root": {root: true}, "with sudo": {sudo: true}} {
		t.Run(name, func(t *testing.T) {
			_, kubeconfig := api(t)
			dir := node(t, kubeconfig, login.root, login.sudo)

			c, err := Open(t.Context(), testCluster)
			require.NoError(t, err)
			defer c.Close()

			require.NoError(t, get(c.Config))
			assert.Equal(t, "cert", string(c.Config.CertData))
			assert.Equal(t, "s3cret", string(c.Config.KeyData))
			args, err := os.ReadFile(filepath.Join(dir, "args"))
			require.NoError(t, err)
			for _, want := range []string{"StrictHostKeyChecking=yes", "VerifyHostKeyDNS=no", "ControlPath=none", "ExitOnForwardFailure=yes"} {
				assert.Contains(t, string(args), "-o\n"+want+"\n")
			}
			assert.Contains(t, string(args), "\n--\nmain.example.com\n")
		})
	}
}

func TestTheServerIsCheckedAgainstTheKubeconfigsCA(t *testing.T) {
	_, kubeconfig := api(t)
	node(t, kubeconfig, true, false)
	// Another server takes the API's place. httptest gives every server the same
	// certificate, so this one brings its own.
	other := httptest.NewUnstartedServer(http.NotFoundHandler())
	other.TLS = selfSigned(t)
	other.StartTLS()
	t.Cleanup(other.Close)
	t.Setenv("FAKE_API", other.Listener.Addr().String())

	c, err := Open(t.Context(), testCluster)
	require.NoError(t, err)
	defer c.Close()

	assert.ErrorContains(t, get(c.Config), "certificate signed by unknown authority")
}

func TestTheTunnelEndsOnlyWithClose(t *testing.T) {
	for name, interrupt := range map[string]func(t *testing.T, cancel context.CancelFunc, ssh int){
		"without an interruption": func(*testing.T, context.CancelFunc, int) {},
		"with the context":        func(_ *testing.T, cancel context.CancelFunc, _ int) { cancel() },
		"with SIGINT to ssh": func(t *testing.T, _ context.CancelFunc, ssh int) {
			require.NoError(t, syscall.Kill(ssh, syscall.SIGINT))
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, kubeconfig := api(t)
			dir := node(t, kubeconfig, true, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c, err := Open(ctx, testCluster)
			require.NoError(t, err)
			defer c.Close()
			pid, err := os.ReadFile(filepath.Join(dir, "pid"))
			require.NoError(t, err)
			ssh, err := strconv.Atoi(string(pid))
			require.NoError(t, err)

			interrupt(t, cancel, ssh)

			// The end of ssh takes a moment to show.
			select {
			case <-c.done:
				t.Fatal("ssh has exited")
			case <-time.After(200 * time.Millisecond):
			}
			require.NoError(t, get(c.Config))

			c.Close()

			assert.ErrorContains(t, get(c.Config), "connection refused")
		})
	}
}

func TestOpenNeedsSSH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := Open(t.Context(), testCluster)

	assert.ErrorIs(t, err, exec.ErrNotFound)
	assert.ErrorContains(t, err, "ssh")
}

func TestOpenStopsWithTheContext(t *testing.T) {
	// The node's cat blocks, as a node that does not answer does.
	dir := node(t, "", true, false)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cat"), []byte("#!/bin/sh\nexec sleep 2\n"), 0o700))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := Open(ctx, testCluster)

	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

// ssh turns the terminal's echo back on only if it can handle the signal that
// ends it.
func TestOpenTerminatesSSHWhenTheContextEnds(t *testing.T) {
	dir := node(t, "", true, false)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cat"), []byte("#!/bin/sh\nexec sleep 2\n"), 0o700))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		defer cancel()
		assert.Eventually(t, func() bool {
			_, err := os.Stat(filepath.Join(dir, "pid"))
			return err == nil
		}, 10*time.Second, 10*time.Millisecond)
	}()

	_, err := Open(ctx, testCluster)

	require.ErrorIs(t, err, context.Canceled)
	assert.FileExists(t, filepath.Join(dir, "sigterm"))
}

func TestOpenExplainsAFailure(t *testing.T) {
	const unknown = "No ED25519 host key is known for main.example.com and you have requested strict checking.\r\nHost key verification failed."
	for name, tc := range map[string]struct {
		sshError string
		want     []string
		wantNot  string
	}{
		"unknown host": {unknown, []string{"run `ssh main.example.com` once"}, "sudo"},
		// Accepting a changed key is never the advice.
		"changed host key": {"REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.", []string{"connect to main.example.com with ssh: REMOTE HOST"}, "once"},
		"no root":          {"", []string{"log in as root", "sudo: a password is required"}, "s3cret"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := node(t, "s3cret", false, false)
			if tc.sshError != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "ssh-error"), []byte(tc.sshError), 0o600))
			}

			_, err := Open(t.Context(), testCluster)

			for _, want := range tc.want {
				require.ErrorContains(t, err, want)
			}
			assert.NotContains(t, err.Error(), tc.wantNot)
		})
	}
}

func TestOpenRefusesAKubeconfig(t *testing.T) {
	valid := kubeconfigWith("ca")
	in := func(field, added string) string {
		return strings.Replace(valid, "    "+field, "    "+added+"\n    "+field, 1)
	}
	without := func(field, value string) string {
		return strings.Replace(valid, field+": "+encode(value), field+": ''", 1)
	}
	_, err := restConfig([]byte(valid), "127.0.0.1:1")
	require.NoError(t, err)
	for name, tc := range map[string]struct{ content, want string }{
		"no certificate check":   {in("server:", "insecure-skip-tls-verify: true"), "insecure-skip-tls-verify"},
		"another server name":    {in("server:", "tls-server-name: s3cret"), "tls-server-name"},
		"a proxy":                {in("server:", "proxy-url: http://s3cret"), "proxy-url"},
		"a CA file":              {in("server:", "certificate-authority: /s3cret"), "certificate-authority"},
		"a program":              {in("client-key-data:", "exec: {command: s3cret}"), "exec"},
		"an auth provider":       {in("client-key-data:", "auth-provider: {name: s3cret}"), "auth-provider"},
		"a client certificate":   {in("client-key-data:", "client-certificate: /s3cret"), "client-certificate"},
		"a client key file":      {in("client-key-data:", "client-key: /s3cret"), "client-key"},
		"a token file":           {in("client-key-data:", "tokenFile: /s3cret"), "tokenFile"},
		"no CA":                  {without("certificate-authority-data", "ca"), "certificate-authority-data: want base64 data"},
		"no client certificate":  {without("client-certificate-data", "cert"), "client-certificate-data: want base64 data"},
		"a key that is no data":  {strings.Replace(valid, encode("s3cret"), "s3cret!", 1), "client-key-data: want base64 data"},
		"no cluster and no user": {"kind: Config\n", "want one cluster and one user"},
		"no YAML":                {"s3cret: [", "parse " + kubeconfigPath},
	} {
		t.Run(name, func(t *testing.T) {
			node(t, tc.content, true, false)

			_, err := Open(t.Context(), testCluster)

			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, err.Error(), encode("s3cret"))
		})
	}
}
