package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"go.vipengele.org/cli/spec"
)

// manifestTemplate takes the manifest's id. The glob matches nothing until the
// first resource file is there, which the loader reports as an error.
const manifestTemplate = `# The entry file of this manifest: it lists the files that declare its resources.
kind: manifest

# What the cluster knows this manifest by. Keep it when the files move, and never
# copy it into another manifest.
id: %s

# File names or globs, relative to this file's folder. Each must match a file.
include:
  - "*.yaml"
`

// newInit returns the "init" command.
func newInit() *spec.Command {
	file := fileFlag()
	return &spec.Command{
		Name:        "init",
		Summary:     "Create a manifest's entry file with a new id",
		Flags:       []spec.Flag{file},
		Annotations: map[string]string{spec.SkipUpdateCheck: ""},
		Run: func(_ context.Context, inv *spec.Invocation) error {
			path := file.Get(inv)
			// filepath.Dir and filepath.Base both name the folder in "infra/", so the
			// file would go inside it under the folder's own name.
			if strings.HasSuffix(path, string(filepath.Separator)) {
				return errors.New("--file must name a file, not a folder: it ends in a path separator")
			}
			root, err := openFolder(path)
			if err != nil {
				return err
			}
			defer func() { _ = root.Close() }()
			if err := createFile(root, filepath.Base(path), fmt.Appendf(nil, manifestTemplate, newULID(time.Now()))); err != nil {
				return err
			}
			inv.Success("created %s", path)
			inv.Info("it includes every *.yaml file beside it, and is valid once there is one that declares a resource")
			return nil
		},
	}
}

// newULID returns a ULID: 48 bits of milliseconds, then 80 random bits, in
// Crockford's base 32.
func newULID(now time.Time) string {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var random [10]byte
	_, _ = rand.Read(random[:]) // never returns an error
	high := uint64(now.UnixMilli())<<16 | uint64(binary.BigEndian.Uint16(random[:2]))
	low := binary.BigEndian.Uint64(random[2:])
	var out [26]byte
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = alphabet[low&31]
		low = low>>5 | high<<59
		high >>= 5
	}
	return string(out[:])
}
