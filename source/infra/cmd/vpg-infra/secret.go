package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"syscall"
	"time"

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
// refused. A terminal cuts a line off without an error, at 4095 bytes on Linux
// and about 1024 on macOS, so a longer value would be stored in part.
const maxPromptedValue = 1000

// interruptWait is how long the end of a piped value waits for an interrupt to
// cancel the context.
const interruptWait = 100 * time.Millisecond

// pasteWait is how long the prompt waits, after each line, for another line of the
// same paste.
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

	if name == "" {
		name = "vault-" + namespace + ".yaml"
	}
	name = filepath.Clean(name)
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := createFile(root, name, content); err != nil {
		return err
	}

	// The manifest is loaded with the file in place, because a new manifest has
	// nothing else to include.
	path := filepath.Join(filepath.Dir(file), name)
	err = onlyVault(file, namespace, path)
	if err == nil {
		// A write to a closed pipe on the standard output or error kills the
		// process with SIGPIPE, which leaves a vault whose key nobody has. With the
		// signal ignored the write fails instead, and the file is removed.
		signal.Ignore(syscall.SIGPIPE)
		inv.Info("the private key of the vault follows; it is shown once, and without it the secrets cannot be read")
		err = inv.Data("%s\n", identity)
	}
	if err != nil {
		return errors.Join(err, root.Remove(name))
	}
	inv.Success("created %s", path)
	return nil
}

// onlyVault is an error unless path holds the one vault of namespace.
func onlyVault(file, namespace, path string) error {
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
		return fmt.Errorf("%s does not include %s; add it to include first", file, path)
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
			inv.Success("removed %s from %s", key, v.File)
			return nil
		},
	}
}

// vault is the vault of one namespace. Its entries are not checked, so that a
// malformed one can be set again or removed.
type vault struct{ resource.Vault }

// vaultsOf returns the vault documents of namespace in the manifest at file.
func vaultsOf(file, namespace string) ([]manifest.Resource, error) {
	m, err := manifest.Load(file)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(m.Resources, func(r manifest.Resource) bool {
		at, ok := r.Doc.At("namespace")
		return r.Kind != resource.KindVault || !ok || at.Literal() != namespace
	}), nil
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
	dir := filepath.Dir(file)
	name, err := filepath.Rel(dir, v.File)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return replaceFile(root, name, v.Doc.Bytes(), content)
}

// readValue reads a secret from the standard input. At a terminal it asks for one
// line, with the echo off.
func readValue(ctx context.Context, inv *spec.Invocation, question string) ([]byte, error) {
	var value []byte
	var err error
	if inv.Env.IsTerminal(spec.Stdin) {
		value, err = readHidden(ctx, inv, question)
	} else {
		value, err = io.ReadAll(inv.Env.Stdin)
		// An interrupt cancels ctx without failing the read, and one that ends the
		// program writing to the pipe leaves part of the value. The cancellation is
		// asynchronous and can follow the end of the input, so it is waited for. An
		// interrupt that takes longer than the wait is missed.
		select {
		case <-ctx.Done():
		case <-time.After(interruptWait):
		}
		err = errors.Join(ctx.Err(), err)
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

func readHidden(ctx context.Context, inv *spec.Invocation, question string) ([]byte, error) {
	stdin, ok := inv.Env.Stdin.(interface{ Fd() uintptr })
	if !ok {
		return nil, errors.New("the terminal cannot hide what is typed; pipe the value instead")
	}
	fd := int(stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprint(inv.Env.Stderr, question)
	defer func() { _, _ = fmt.Fprintln(inv.Env.Stderr) }()

	value, err := readOnlyLine(ctx, func() <-chan answer {
		answered := make(chan answer, 1)
		go func() {
			value, err := term.ReadPassword(fd)
			answered <- answer{value, err}
		}()
		return answered
	})
	// A read can still be blocked, with the echo off, so the echo is restored here.
	// That read ends with the process. If a line ends it first, it restores the same state.
	if err := errors.Join(err, term.Restore(fd, state)); err != nil {
		return nil, err
	}
	return checkPrompted(value)
}

// answer is the result of reading one line at the prompt.
type answer struct {
	value []byte
	err   error
}

// readOnlyLine returns the first line, and refuses it when more lines follow within
// pasteWait of each other: storing the first line of a pasted key would lose the
// rest. It discards those lines, so that the shell does not run them. Each call of
// next starts the read of one line, and the last one can be left unanswered.
//
// The terminal hands over a line only at its newline, so a last line without one is
// neither seen nor discarded: a paste of two lines that does not end in a newline is
// taken as its first line.
func readOnlyLine(ctx context.Context, next func() <-chan answer) ([]byte, error) {
	var first answer
	select {
	case first = <-next():
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if first.err != nil {
		return nil, first.err
	}

	var refused error
	for {
		select {
		case a := <-next():
			if errors.Is(a.err, io.EOF) {
				return first.value, refused
			}
			if a.err != nil {
				return nil, errors.Join(refused, a.err)
			}
			first.value = nil
			refused = errors.New("a value of more than one line cannot be typed or pasted here; pipe it instead")
		case <-time.After(pasteWait):
			return first.value, refused
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// checkPrompted refuses an answer long enough that the terminal may have cut it.
func checkPrompted(value []byte) ([]byte, error) {
	if len(value) >= maxPromptedValue {
		return nil, fmt.Errorf("a value of %d bytes or more cannot be typed or pasted here; pipe it instead", maxPromptedValue)
	}
	return value, nil
}
