package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/cli/spec"
	"go.vipengele.org/update"
	"golang.org/x/term"

	"go.vipengele.org/infra/v6/internal/secretstore"
)

// openPTY returns the two ends of a new pseudo-terminal: screen shows what is written
// to terminal and types what it reads.
func openPTY(t *testing.T) (screen, terminal *os.File) {
	t.Helper()
	screen, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = screen.Close() })
	var unlock, number int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, screen.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock)))
	require.Zero(t, errno)
	_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, screen.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number)))
	require.Zero(t, errno)
	terminal, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = terminal.Close() })
	return screen, terminal
}

func TestAskRawMarksPastesWhenTheStandardErrorIsRedirected(t *testing.T) {
	screen, terminal := openPTY(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shown := make([]byte, len(pasteMarksOn))
	typed := make(chan error, 1)
	go func() {
		_, err := screen.Read(shown)
		for _, part := range []string{pasteStart + "first\r", "second" + pasteEnd} {
			if err == nil {
				_, err = screen.WriteString(part)
			}
			time.Sleep(2 * pasteWait)
		}
		typed <- err
	}()
	var stderr bytes.Buffer

	value, err := askRaw(ctx, terminal, &stderr, "Value: ")

	require.ErrorContains(t, err, "more than one line")
	assert.Nil(t, value)
	require.NoError(t, <-typed)
	assert.Equal(t, pasteMarksOn, string(shown))
	rest := make([]byte, 256)
	n, err := screen.Read(rest)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(string(rest[:n]), pasteMarksOff), "%q", rest[:n])
	assert.Equal(t, "Value: ", stderr.String())
}

// readUntil returns what screen shows up to and including want, and fails the test
// when want does not come.
func readUntil(t *testing.T, screen *os.File, want string) string {
	t.Helper()
	found := make(chan string, 1)
	go func() {
		var shown []byte
		for b := make([]byte, 1); !strings.HasSuffix(string(shown), want); {
			if _, err := screen.Read(b); err != nil {
				break
			}
			shown = append(shown, b[0])
		}
		found <- string(shown)
	}()
	select {
	case shown := <-found:
		require.True(t, strings.HasSuffix(shown, want), "%q", shown)
		return shown
	case <-time.After(10 * time.Second):
		t.Fatalf("the terminal does not show %q", want)
		return ""
	}
}

// runAtTerminal is run with typed entered at the prompt of a terminal on the
// standard input. It fails when the terminal shows any of it or is left in raw mode.
func runAtTerminal(t *testing.T, typed string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	screen, terminal := openPTY(t)
	before, err := term.GetState(int(terminal.Fd()))
	require.NoError(t, err)
	app := newApp(buildInfo{Version: "7.0.0"}, appOptions{
		Update: func(c *update.Config) {
			c.StateDir = t.TempDir()
			c.IsTerminal = func() bool { return false }
		},
	})
	var out, errOut bytes.Buffer
	// ExecuteArgs handles no signal itself, and an unhandled one ends the test binary.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	interrupts := make(chan struct{}, 1)
	go func() {
		select {
		case <-signals:
			interrupts <- struct{}{}
		case <-t.Context().Done():
		}
	}()
	done := make(chan int, 1)
	go func() {
		done <- app.ExecuteArgs(&spec.Env{
			Stdin: terminal, Stdout: &out, Stderr: &errOut,
			Terminal:   func(s spec.Stream) bool { return s == spec.Stdin },
			Interrupts: interrupts,
		}, args)
	}()

	readUntil(t, screen, pasteMarksOn)
	_, err = screen.WriteString(typed)
	require.NoError(t, err)
	select {
	case code = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the command still waits for input")
	}

	assert.Equal(t, pasteMarksOff, readUntil(t, screen, pasteMarksOff), "nothing typed is shown")
	after, err := term.GetState(int(terminal.Fd()))
	require.NoError(t, err)
	assert.Equal(t, before, after, "the terminal has its mode back")
	return code, out.String(), errOut.String()
}

func TestSecretSetAsksForTheValueAtATerminal(t *testing.T) {
	identity, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	content := "kind: vault\nnamespace: shop\nrecipient: " + recipient + "\nsecrets: {}\n"
	for name, tc := range map[string]struct {
		typed string
		code  int
		err   string
	}{
		"one line":          {"s3cret\r", 0, ""},
		"two lines":         {"s3cret\rs3cret\r", 1, "more than one line"},
		"control character": {"s3cret\x1a\r", 1, "control character"},
		"empty line":        {"\r", 1, "the value is empty"},
		"Ctrl-C":            {"s3cret\x03", 130, ""},
	} {
		t.Run(name, func(t *testing.T) {
			entry := newManifest(t, map[string]string{"v.yaml": content})

			code, stdout, stderr := runAtTerminal(t, tc.typed, "secret", "set", "shop", "A", "-f", entry)

			assert.Empty(t, stdout)
			assert.Contains(t, stderr, "Value of A (not shown): \n")
			assert.NotContains(t, stderr, "s3cret")
			require.Equal(t, tc.code, code, stderr)
			if code != 0 {
				assert.Contains(t, stderr, tc.err)
				assert.Equal(t, content, read(t, filepath.Join(filepath.Dir(entry), "v.yaml")))
				return
			}
			v, err := findVault(entry, "shop")
			require.NoError(t, err)
			value, err := secretstore.Decrypt(v.Secrets["A"], identity)
			require.NoError(t, err)
			assert.Equal(t, "s3cret", string(value))
		})
	}
}

// The test runs itself as a subprocess, because a controlling terminal belongs to a
// session and the test's own session may have none.
func TestAskRawMarksPastesOnTheControllingTerminalWhenStdinIsReadOnly(t *testing.T) {
	if os.Getenv("VPG_INFRA_TEST_ASK") != "" {
		value, err := askRaw(context.Background(), os.Stdin, io.Discard, "")
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		fmt.Printf("%s", value)
		os.Exit(0)
	}
	screen, terminal := openPTY(t)
	stdin, err := os.OpenFile(terminal.Name(), os.O_RDONLY|syscall.O_NOCTTY, 0)
	require.NoError(t, err)
	defer func() { _ = stdin.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "VPG_INFRA_TEST_ASK=1")
	cmd.Stdin = stdin
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	require.NoError(t, cmd.Start())

	assert.Equal(t, pasteMarksOn, readUntil(t, screen, pasteMarksOn))
	_, err = screen.WriteString(pasteStart + "s3cret" + pasteEnd + "\r")
	require.NoError(t, err)

	require.NoError(t, cmd.Wait(), stdout.String())
	assert.Equal(t, "s3cret", stdout.String())
	assert.Equal(t, pasteMarksOff, readUntil(t, screen, pasteMarksOff))
}
