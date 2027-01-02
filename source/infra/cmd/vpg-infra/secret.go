package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"go.vipengele.org/cli/spec"
	"golang.org/x/term"

	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/secretstore"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// secretKeyPattern is the names every shell can read.
var secretKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// maxPromptedValue is the length in bytes from which an answer at the prompt is
// refused. A terminal holds a limited amount of unread input, 4095 bytes on Linux
// and about 1024 on macOS, and can drop the rest without an error, so a longer
// value could be stored in part.
const maxPromptedValue = 1000

// interruptWait is how long the end of a piped value waits for an interrupt to
// cancel the context.
const interruptWait = 100 * time.Millisecond

// pasteWait is how long the prompt waits, once the line has ended, for more input of
// the same paste. It decides only for input that the terminal does not mark as
// pasted: the rest of an unmarked paste that pauses for longer is missed.
const pasteWait = 100 * time.Millisecond

// newSecret returns the "secret" command and its subcommands. They work on the
// files of a manifest alone: only "set" sees a value, and none reads a private key.
//
// No error quotes an argument that is not a well-formed name, because a value may
// be typed in its place.
func newSecret() *spec.Command {
	return &spec.Command{
		Name:     "secret",
		Summary:  "Manage the vaults of a manifest",
		Commands: []*spec.Command{newSecretInit(), newSecretSet(), newSecretLs(), newSecretRm()},
	}
}

func newSecretInit() *spec.Command {
	file := fileFlag()
	output := spec.StringFlag("output", "the new file, relative to the manifest's folder (default vault-<namespace>.yaml)", spec.Shorthand("o"))
	return &spec.Command{
		Name:    "init",
		Summary: "Create the vault of a namespace and print its private key",
		Description: "init <namespace>\n\n" +
			"Writes a new file that the manifest must include. The private key is the only\n" +
			"thing written to the standard output, and it is stored nowhere.",
		Args:        spec.ExactArgs(1),
		Flags:       []spec.Flag{file, output},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(_ context.Context, inv *spec.Invocation) error {
			return initVault(inv, file.Get(inv), inv.Args[0], output.Get(inv))
		},
	}
}

func initVault(inv *spec.Invocation, file, namespace, name string) error {
	identity, recipient, err := secretstore.GenerateIdentity()
	if err != nil {
		return err
	}
	content := []byte("kind: vault\nnamespace: " + namespace + "\n" +
		"# The public key the secrets are encrypted to. The private key is not in these files.\n" +
		"recipient: " + recipient + "\nsecrets: {}\n")
	docs, err := yamldoc.ParseAll("vault", content)
	if err != nil || len(docs) != 1 {
		return errors.New("the namespace is not a valid name")
	}
	set, err := resource.Parse([]manifest.Resource{{Kind: resource.KindVault, File: "vault", Line: docs[0].Line(), Doc: docs[0]}})
	if err != nil || set.Vaults[0].Namespace != namespace {
		return errors.New("the namespace is not a valid name")
	}

	// A value typed as -o<value> becomes the name, so no error shows a name that
	// --output gave.
	shown := "the new file (--output)"
	if name == "" {
		name = "vault-" + namespace + ".yaml"
		shown = filepath.Join(filepath.Dir(file), name)
	}
	name = filepath.Clean(name)
	root, err := openFolder(file)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := createFile(root, name, content); err != nil {
		return newFileError(shown, "created", err)
	}

	// The manifest is loaded with the file in place, because a new manifest has
	// nothing else to include.
	path := filepath.Join(filepath.Dir(file), name)
	err = onlyVault(file, namespace, path, shown)
	if err == nil {
		// A write to a closed pipe on the standard output or error kills the
		// process with SIGPIPE, which leaves a vault whose key nobody has. With the
		// signal ignored the write fails instead, and the file is removed.
		signal.Ignore(syscall.SIGPIPE)
		inv.Info("the private key of the vault follows; it is shown once, and without it the secrets cannot be read")
		err = inv.Data("%s\n", identity)
	}
	if err != nil {
		return errors.Join(err, newFileError(shown, "removed", root.Remove(name)))
	}
	inv.Success("created %s", path)
	return nil
}

// newFileError describes err, met when the new file could not be created or removed,
// without the name that err carries. It is nil when err is.
func newFileError(shown, action string, err error) error {
	if err == nil {
		return nil
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s cannot be %s: %w", shown, action, pe.Err)
	}
	// The error for a symlink is text that holds the name.
	return fmt.Errorf("%s cannot be %s", shown, action)
}

// onlyVault is an error unless path holds the one vault of namespace. The error
// calls that file shown.
func onlyVault(file, namespace, path, shown string) error {
	vaults, err := vaultsOf(file, namespace)
	if err != nil {
		return err
	}
	for _, r := range vaults {
		if r.File != path {
			return fmt.Errorf("the namespace already has a vault, at %s:%d", r.File, r.Line)
		}
	}
	if len(vaults) == 0 {
		return fmt.Errorf("%s does not include %s; add it to include first", file, shown)
	}
	return nil
}

func newSecretSet() *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:    "set",
		Summary: "Encrypt a secret into the vault of a namespace, adding or replacing it",
		Description: "set <namespace> <KEY>\n\n" +
			"Reads the value from the standard input, without one newline at its end. At a\n" +
			"terminal it asks for a single line and does not show it; pipe a value of more lines,\n" +
			"or of " + strconv.Itoa(maxPromptedValue) + " bytes or more.",
		Args:        spec.ExactArgs(2),
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(ctx context.Context, inv *spec.Invocation) error {
			namespace, key := inv.Args[0], inv.Args[1]
			if !secretKeyPattern.MatchString(key) {
				return errors.New("the KEY is not valid: want letters, digits and _, not starting with a digit")
			}
			v, err := findVault(file.Get(inv), namespace)
			if err != nil {
				return err
			}
			// The key comes from the checkout, so it is shown before the value is read. It
			// and the file name are quoted, so their control characters cannot redraw
			// the line.
			inv.Info("encrypting to %q, the recipient in %q", v.Recipient, v.File)
			value, err := readValue(ctx, inv, "Value of "+key+" (not shown): ")
			if err != nil {
				return err
			}
			armored, err := secretstore.Encrypt(value, v.Recipient)
			if err != nil {
				return err
			}
			content, err := v.Doc.SetEntry("secrets", key, armored)
			if err != nil {
				return err
			}
			// Ctrl-C on a pipeline can deliver the end of the input before it cancels
			// ctx, so the check in readValue alone can let part of a value through.
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := v.replace(file.Get(inv), content); err != nil {
				return err
			}
			inv.Success("set %s in %q, encrypted to %q", key, v.File, v.Recipient)
			return nil
		},
	}
}

func newSecretLs() *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:        "ls",
		Summary:     "List the names of the secrets in the vault of a namespace",
		Description: "ls <namespace>",
		Args:        spec.ExactArgs(1),
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(_ context.Context, inv *spec.Invocation) error {
			v, err := findVault(file.Get(inv), inv.Args[0])
			if err != nil {
				return err
			}
			for _, key := range slices.Sorted(maps.Keys(v.Secrets)) {
				// An entry name comes from the checkout, so its control characters must
				// not hide or invent lines of the list.
				if !secretKeyPattern.MatchString(key) {
					key = strconv.Quote(key)
				}
				if err := inv.Data("%s\n", key); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func newSecretRm() *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:        "rm",
		Summary:     "Remove a secret from the vault of a namespace",
		Description: "rm <namespace> <KEY>",
		Args:        spec.ExactArgs(2),
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(_ context.Context, inv *spec.Invocation) error {
			v, err := findVault(file.Get(inv), inv.Args[0])
			if err != nil {
				return err
			}
			key := inv.Args[1]
			if _, ok := v.Secrets[key]; !ok {
				return fmt.Errorf("%s:%d: the vault has no such entry", v.File, v.Line)
			}
			content, err := v.Doc.RemoveEntry("secrets", key)
			if err != nil {
				return err
			}
			if err := v.replace(file.Get(inv), content); err != nil {
				return err
			}
			shown := key
			if !secretKeyPattern.MatchString(key) {
				shown = strconv.Quote(key)
			}
			inv.Success("removed %s from %s", shown, v.File)
			return nil
		},
	}
}

// vault is the vault of one namespace. Its entries are not checked, so that a
// malformed one can be set again or removed.
type vault struct{ resource.Vault }

// vaultsOf returns the vault documents of namespace in the manifest at file.
func vaultsOf(file, namespace string) ([]manifest.Resource, error) {
	if err := statEntry(file); err != nil {
		return nil, err
	}
	m, err := manifest.Load(file)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(m.Resources, func(r manifest.Resource) bool {
		at, ok := r.Doc.At("namespace")
		return r.Kind != resource.KindVault || !ok || at.Literal() != namespace
	}), nil
}

// statEntry is an error, which does not show file, when file cannot be opened. A
// value typed as -f<value> becomes the path, and the errors of manifest.Load show
// it.
func statEntry(file string) error {
	if _, err := os.Stat(file); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return fmt.Errorf("the manifest's entry file (--file) cannot be opened: %w", err)
	}
	return nil
}

func findVault(file, namespace string) (vault, error) {
	found, err := vaultsOf(file, namespace)
	if err != nil {
		return vault{}, err
	}
	if len(found) == 0 {
		return vault{}, fmt.Errorf("%s: the manifest has no vault for this namespace; create one with `vpg-infra secret init`", file)
	}
	r := found[0]
	if len(found) > 1 {
		return vault{}, fmt.Errorf("%s:%d: a second vault of the namespace; the first is at %s:%d", found[1].File, found[1].Line, r.File, r.Line)
	}
	var v vault
	if err := r.Doc.DecodeStrict(&v.Vault); err != nil {
		return vault{}, err
	}
	v.Source = resource.Source{File: r.File, Line: r.Line, Doc: r.Doc}
	// The parse error is dropped: it may quote a private key pasted here.
	if secretstore.ParseRecipient(v.Recipient) != nil {
		return vault{}, fmt.Errorf("%s:%d: recipient: want an age public key (age1...)", v.File, v.LineOf("recipient"))
	}
	return v, nil
}

// replace writes content over the vault's file, which is in the folder of the
// manifest at file.
func (v vault) replace(file string, content []byte) error {
	name, err := filepath.Rel(filepath.Dir(file), v.File)
	if err != nil {
		return err
	}
	root, err := openFolder(file)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return replaceFile(root, name, v.Doc.Bytes(), content)
}

// readValue reads a secret from the standard input. At a terminal it asks for one
// line, which is not shown.
func readValue(ctx context.Context, inv *spec.Invocation, question string) ([]byte, error) {
	var value []byte
	var err error
	if inv.Env.IsTerminal(spec.Stdin) {
		value, err = readHidden(ctx, inv, question)
	} else {
		value, err = readPiped(ctx, readChunks(inv.Env.Stdin))
		// A "\r" with no "\n" after it is part of the value.
		if v, ok := bytes.CutSuffix(value, []byte("\n")); ok {
			value = bytes.TrimSuffix(v, []byte("\r"))
		}
	}
	if err != nil {
		return nil, err
	}
	if len(value) == 0 {
		return nil, errors.New("the value is empty")
	}
	return value, nil
}

// chunk is the result of one read of the standard input.
type chunk struct {
	data []byte
	err  error
}

// readChunks reads r until an error, io.EOF included, so that a caller can stop
// waiting for input when its context is canceled. The last read or send stays
// blocked when the caller stops first, and ends with the process.
func readChunks(r io.Reader) <-chan chunk {
	input := make(chan chunk)
	go func() {
		for {
			buf := make([]byte, 256)
			n, err := r.Read(buf)
			input <- chunk{buf[:n], err}
			if err != nil {
				return
			}
		}
	}()
	return input
}

// readPiped returns everything that input holds up to its end.
func readPiped(ctx context.Context, input <-chan chunk) ([]byte, error) {
	var value []byte
	for {
		var c chunk
		select {
		case c = <-input:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		value = append(value, c.data...)
		if c.err == nil {
			continue
		}
		// An interrupt that ends the program writing to the pipe leaves part of the
		// value. The cancellation is asynchronous and can follow the end of the
		// input, so it is waited for. An interrupt that takes longer than the wait is
		// missed.
		select {
		case <-ctx.Done():
		case <-time.After(interruptWait):
		}
		err := ctx.Err()
		if !errors.Is(c.err, io.EOF) {
			err = errors.Join(err, c.err)
		}
		if err != nil {
			return nil, err
		}
		return value, nil
	}
}

// errInterrupt reports a Ctrl-C that arrived as a byte. A terminal in raw mode
// sends no signal for it.
var errInterrupt = errors.New("interrupted")

// readHidden asks question at the terminal and reads the line typed in answer,
// without showing it.
func readHidden(ctx context.Context, inv *spec.Invocation, question string) ([]byte, error) {
	stdin, ok := inv.Env.Stdin.(terminalInput)
	if !ok {
		return nil, errors.New("the terminal cannot hide what is typed; pipe the value instead")
	}
	value, err := askRaw(ctx, stdin, inv.Env.Stderr, question)
	_, _ = fmt.Fprintln(inv.Env.Stderr)
	if errors.Is(err, errInterrupt) {
		// The signal the terminal would have sent, so that the command ends as it does
		// on any other interrupt.
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			return nil, err
		}
		if err := self.Signal(os.Interrupt); err != nil {
			return nil, err
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return checkPrompted(value)
}

// terminalInput is a standard input that can be a terminal.
type terminalInput interface {
	io.ReadWriter
	Fd() uintptr
}

// askRaw prints question and reads the answer with the terminal in raw mode from
// before the question until it returns, so that nothing typed or pasted is shown. It
// has the terminal mark pastes for that time; one that cannot ignores the request.
// The request goes to the terminal itself, because out can be redirected.
func askRaw(ctx context.Context, stdin terminalInput, out io.Writer, question string) (value []byte, err error) {
	fd := int(stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer func() {
		writeTerminal(stdin, pasteMarksOff)
		err = errors.Join(err, term.Restore(fd, state))
	}()
	writeTerminal(stdin, pasteMarksOn)
	_, _ = fmt.Fprint(out, question)

	// A read still blocked when readLine returns does not touch the state of the
	// terminal.
	return readLine(ctx, readChunks(stdin))
}

// writeTerminal writes sequence to the terminal that stdin reads. Stdin can be open
// for reading only, as "< /dev/tty" leaves it, so a failed write goes to the
// controlling terminal instead. When that fails too, pastes are not marked. A
// read-only stdin on a terminal other than the controlling one is not reached.
func writeTerminal(stdin terminalInput, sequence string) {
	if _, err := io.WriteString(stdin, sequence); err == nil {
		return
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = tty.Close() }()
	_, _ = io.WriteString(tty, sequence)
}

// The bytes a terminal in raw mode sends for the keys that edit or end a line.
const (
	keyCtrlC     = 0x03
	keyCtrlD     = 0x04
	keyBackspace = '\b'
	keyCtrlU     = 0x15
	keyEscape    = 0x1b
	keyDelete    = 0x7f
)

// The sequences of bracketed paste: the two that turn it on and off, and the two
// that the terminal then sends around a paste.
const (
	pasteMarksOn  = "\x1b[?2004h"
	pasteMarksOff = "\x1b[?2004l"
	pasteStart    = "\x1b[200~"
	pasteEnd      = "\x1b[201~"
)

// readLine returns the line that input, the bytes of a terminal in raw mode, holds
// up to its first line break: "\r", "\n" or "\r\n". It refuses the line when anything
// follows the break, because storing the first line of a pasted key would lose the
// rest. It then discards the input until none arrives for pasteWait, so that the
// shell does not run it.
//
// Between pasteStart and pasteEnd, which are not part of the value, it waits for the
// end however long that takes. A break there ends the line as a typed one does, so a
// paste that ends in one needs no Enter.
func readLine(ctx context.Context, input <-chan chunk) ([]byte, error) {
	var line promptedLine
	var quiet <-chan time.Time // nil, which never fires, until the line ends outside a paste
	for {
		var c chunk
		select {
		case c = <-input:
		case <-quiet:
			if line.more || line.mark != "" {
				return nil, errors.New("a value of more than one line cannot be typed or pasted here; pipe it instead")
			}
			return line.value, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		for _, b := range c.data {
			if err := line.add(b); err != nil {
				return nil, err
			}
		}
		if c.err != nil {
			return nil, c.err
		}
		quiet = nil
		if line.ended && !line.pasting {
			quiet = time.After(pasteWait)
		}
	}
}

// promptedLine is the line readLine has read so far.
type promptedLine struct {
	value   []byte
	ended   bool   // a break ended the line
	more    bool   // input followed that break
	pasting bool   // between pasteStart and pasteEnd
	last    byte   // the last byte that is not part of a paste marker
	mark    string // the start of a paste marker, held until the rest arrives
}

// add takes the next byte of the input.
func (l *promptedLine) add(b byte) error {
	if l.hold(b) {
		return nil
	}
	last := l.last
	l.last = b
	switch {
	case b == keyCtrlC:
		return errInterrupt
	case l.ended:
		// Only the "\n" of a "\r\n" belongs to the break that ended the line.
		l.more = l.more || last != '\r' || b != '\n'
	case b == '\r' || b == '\n':
		l.ended = true
	case l.pasting:
		// An editing key in a paste is content, which checkPrompted refuses.
		l.value = append(l.value, b)
	default:
		return l.edit(b)
	}
	return nil
}

// hold reports whether b is part of what may be a paste marker, and applies the
// marker once it is whole. When b shows that the bytes held are another sequence, it
// releases them as input like any other.
func (l *promptedLine) hold(b byte) bool {
	if next := l.mark + string(rune(b)); strings.HasPrefix(pasteStart, next) || strings.HasPrefix(pasteEnd, next) {
		l.mark = next
		if next == pasteStart || next == pasteEnd {
			l.pasting, l.mark = next == pasteStart, ""
		}
		return true
	}
	if l.mark == "" {
		return false
	}
	if l.ended {
		l.more = true
	} else {
		l.value = append(l.value, l.mark...)
	}
	l.mark = ""
	if b == keyEscape {
		l.mark = string(rune(b))
		return true
	}
	return false
}

// edit applies a typed byte to a line that has not ended.
func (l *promptedLine) edit(b byte) error {
	switch b {
	case keyBackspace, keyDelete:
		_, size := utf8.DecodeLastRune(l.value)
		l.value = l.value[:len(l.value)-size]
	case keyCtrlU:
		l.value = nil
	case keyCtrlD:
		if len(l.value) == 0 {
			return io.EOF
		}
	default:
		l.value = append(l.value, b)
	}
	return nil
}

// checkPrompted refuses an answer that the terminal may have cut, and one with a
// control character other than a tab: in raw mode a key such as Ctrl-Z or an arrow
// puts one in the value, and nothing on the screen shows it.
func checkPrompted(value []byte) ([]byte, error) {
	if len(value) >= maxPromptedValue {
		return nil, fmt.Errorf("a value of %d bytes or more cannot be typed or pasted here; pipe it instead", maxPromptedValue)
	}
	if slices.ContainsFunc(value, func(b byte) bool { return b < ' ' && b != '\t' || b == keyDelete }) {
		return nil, errors.New("a value with a control character, such as an arrow key sends, cannot be typed or pasted here; pipe it instead")
	}
	return value, nil
}
