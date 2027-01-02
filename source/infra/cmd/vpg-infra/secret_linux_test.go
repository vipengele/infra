package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
