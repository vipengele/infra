// Package connect reaches the Kubernetes API of a cluster with the SSH access of
// the person who runs vpg-infra. It runs the system's ssh, so their SSH
// configuration, keys, agent and known hosts apply.
package connect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

const (
	// kubeconfigPath is where k3s writes the administrator's kubeconfig on the node.
	kubeconfigPath = "/etc/rancher/k3s/k3s.yaml"
	// kubeconfigEnd is the line that follows the whole kubeconfig in ssh's output.
	kubeconfigEnd = "# end of kubeconfig"
	// apiAddress is the Kubernetes API as the node itself reaches it.
	apiAddress = "127.0.0.1:6443"

	// remoteCommand prints the kubeconfig and then waits for its input to end, which
	// keeps the session and its tunnel open. When vpg-infra dies, its end of that
	// input closes, so no tunnel outlives it. sh -c makes the command independent of
	// the user's login shell.
	remoteCommand = "sh -c '{ cat " + kubeconfigPath + " || sudo -n cat " + kubeconfigPath + "; } || exit 1; " +
		`echo; echo "` + kubeconfigEnd + `"; exec cat >/dev/null'`

	// localCommand becomes ssh with its arguments, and ssh ignores SIGINT. Ctrl-C
	// reaches every process in the terminal's foreground group, and ssh stays in that
	// group so that it can ask for a passphrase.
	localCommand = `trap "" INT; exec ssh "$@"`
)

// Connection is an open tunnel to a cluster's Kubernetes API.
type Connection struct {
	// Config reaches the API through the tunnel as the cluster's administrator.
	Config *rest.Config

	stop context.CancelFunc
	done chan struct{} // closed once ssh has exited
}

// Close stops the tunnel and waits until ssh has exited.
func (c *Connection) Close() {
	c.stop()
	<-c.done
}

// Open connects to the node that answers at the cluster's name under its base
// domain. The end of ctx stops Open, but not a tunnel that Open has returned: that
// lasts until Close, so that a canceled caller can still clean up in the cluster.
// No error quotes the kubeconfig.
func Open(ctx context.Context, cluster resource.Cluster) (*Connection, error) {
	host := cluster.Host()
	address, err := freeAddress()
	if err != nil {
		return nil, fmt.Errorf("find a local port for the tunnel: %w", err)
	}

	// Without this, a missing ssh looks like a failure of the remote command.
	if _, err := exec.LookPath("ssh"); err != nil {
		return nil, fmt.Errorf("run ssh: %w", err)
	}

	tunnel, cancel := context.WithCancel(context.WithoutCancel(ctx))
	detach := context.AfterFunc(ctx, cancel)
	defer detach()
	cmd := exec.CommandContext(tunnel, "sh", append([]string{"-c", localCommand, "sh"}, sshArgs(host, address)...)...)
	// SIGTERM lets ssh turn the terminal's echo back on when it is asking for a
	// passphrase, which SIGKILL does not.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	// A program ssh started, such as a ProxyCommand, can hold stderr open after ssh
	// is gone.
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_, inErr := cmd.StdinPipe() // held open until ssh exits: see remoteCommand
	stdout, outErr := cmd.StdoutPipe()
	if err := errors.Join(inErr, outErr); err != nil {
		cancel()
		return nil, fmt.Errorf("run ssh: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("run ssh: %w", err)
	}

	kubeconfig, complete := readKubeconfig(stdout)
	c := &Connection{stop: cancel, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()
	if !complete {
		<-c.done
		defer cancel()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("connect to %s: %w", host, ctx.Err())
		}
		return nil, sshError(host, cmd.ProcessState.ExitCode(), strings.TrimSpace(stderr.String()))
	}
	// ssh runs the remote command only after it holds the local port, so the tunnel
	// is ready here.
	if c.Config, err = restConfig(kubeconfig, address); err != nil {
		c.Close()
		return nil, fmt.Errorf("kubeconfig of %s: %w", host, err)
	}
	if !detach() {
		c.Close()
		return nil, fmt.Errorf("connect to %s: %w", host, ctx.Err())
	}
	return c, nil
}

// sshArgs are the arguments of the one ssh process that reads the kubeconfig and
// holds the tunnel. An option given here wins over the user's configuration.
func sshArgs(host, address string) []string {
	return []string{
		"-o", "StrictHostKeyChecking=yes",
		// A DNS record must not vouch for a host that the manifest names.
		"-o", "VerifyHostKeyDNS=no",
		// A shared connection may have been opened without checking the host key, and
		// its tunnel would outlive this process.
		"-o", "ControlPath=none",
		"-o", "ExitOnForwardFailure=yes",
		// sshError reads the errors, which a quieter level in the user's configuration
		// hides.
		"-o", "LogLevel=ERROR",
		"-T",
		"-L", address + ":" + apiAddress,
		"--", host, remoteCommand,
	}
}

// freeAddress returns a loopback address whose port is free. Another program can
// still take the port first; ssh then exits with an error.
func freeAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	return l.Addr().String(), l.Close()
}

// readKubeconfig reads up to kubeconfigEnd, and reports whether it got there.
func readKubeconfig(r io.Reader) ([]byte, bool) {
	var out []byte
	for lines := bufio.NewReader(r); ; {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return nil, false
		}
		if string(bytes.TrimSpace(line)) == kubeconfigEnd {
			return out, true
		}
		out = append(out, line...)
	}
}

// sshError explains why ssh ended before it printed the kubeconfig.
func sshError(host string, exitCode int, stderr string) error {
	var message string
	switch {
	case strings.Contains(stderr, "host key is known for"):
		message = fmt.Sprintf("the host key of %s is unknown: run `ssh %s` once, check the key and accept it", host, host)
	// ssh's own failures exit with 255, and other codes are the remote command's.
	case exitCode == 255:
		message = "connect to " + host + " with ssh"
	default:
		message = fmt.Sprintf("read %s on %s: log in as root, or as a user who may run `sudo -n cat` on it", kubeconfigPath, host)
	}
	if stderr == "" {
		stderr = "ssh exited with code " + strconv.Itoa(exitCode)
	}
	return fmt.Errorf("%s: %s", message, stderr)
}

// kubeconfig is the whole of what k3s writes. The node supplies the file, and
// decoding refuses any other field: one that runs a program, reads a local file,
// names a proxy or turns off the check of the server's certificate.
type kubeconfig struct {
	APIVersion     string         `yaml:"apiVersion"`
	Kind           string         `yaml:"kind"`
	Preferences    map[string]any `yaml:"preferences"`
	CurrentContext string         `yaml:"current-context"`
	Contexts       []any          `yaml:"contexts"`
	Clusters       []namedCluster `yaml:"clusters"`
	Users          []namedUser    `yaml:"users"`
}

type namedCluster struct {
	Name    string  `yaml:"name"`
	Cluster cluster `yaml:"cluster"`
}

type cluster struct {
	Server string `yaml:"server"` // unused: the tunnel is the way in
	CA     string `yaml:"certificate-authority-data"`
}

type namedUser struct {
	Name string `yaml:"name"`
	User user   `yaml:"user"`
}

type user struct {
	Cert string `yaml:"client-certificate-data"`
	Key  string `yaml:"client-key-data"`
}

// restConfig returns the configuration of a client of the API at address, with
// the certificates of the kubeconfig in content.
func restConfig(content []byte, address string) (*rest.Config, error) {
	doc, err := yamldoc.Parse(kubeconfigPath, content)
	if err != nil {
		return nil, err
	}
	var k kubeconfig
	if err := doc.DecodeStrict(&k); err != nil {
		return nil, err
	}
	if len(k.Clusters) != 1 || len(k.Users) != 1 {
		return nil, errors.New("want one cluster and one user")
	}
	config := &rest.Config{Host: "https://" + address}
	for _, f := range []struct {
		name, value string
		to          *[]byte
	}{
		// With no CA the client would trust every authority the system does.
		{"certificate-authority-data", k.Clusters[0].Cluster.CA, &config.CAData},
		{"client-certificate-data", k.Users[0].User.Cert, &config.CertData},
		{"client-key-data", k.Users[0].User.Key, &config.KeyData},
	} {
		if *f.to, err = base64.StdEncoding.DecodeString(f.value); err != nil || len(*f.to) == 0 {
			return nil, fmt.Errorf("%s: want base64 data", f.name)
		}
	}
	return config, nil
}
