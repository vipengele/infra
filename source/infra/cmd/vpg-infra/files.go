package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// createFile writes a new file, and is an error when name exists, as a symlink
// too. name is relative to root and cannot leave it.
func createFile(root *os.Root, name string, content []byte) error {
	if err := noSymlink(root, filepath.Dir(name)); err != nil {
		return err
	}
	return writeNew(root, name, content, 0o644)
}

// replaceFile swaps the content of the file name from before to after. The new
// content is complete on disk before it takes the name, so a failure leaves the
// file as it was. A file that no longer holds before is an error.
func replaceFile(root *os.Root, name string, before, after []byte) error {
	if err := noSymlink(root, name); err != nil {
		return err
	}
	info, err := root.Stat(name)
	if err != nil {
		return err
	}
	temp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+rand.Text()+".tmp")
	if err := writeNew(root, temp, after, info.Mode().Perm()); err != nil {
		return err
	}
	current, err := root.ReadFile(name)
	if err == nil && !bytes.Equal(current, before) {
		err = fmt.Errorf("%s changed while the command ran; run it again", name)
	}
	if err == nil {
		err = root.Rename(temp, name)
	}
	if err != nil {
		return errors.Join(err, root.Remove(temp))
	}
	return nil
}

// writeNew creates name with exactly mode and syncs it. It removes what it
// created when it fails.
func writeNew(root *os.Root, name string, content []byte, mode fs.FileMode) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

// noSymlink is an error when name, or a folder on the way to it, is a symlink.
func noSymlink(root *os.Root, name string) error {
	at := ""
	for segment := range strings.SplitSeq(filepath.Clean(name), string(filepath.Separator)) {
		at = filepath.Join(at, segment)
		info, err := root.Lstat(at)
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink, which is not written through", at)
		}
	}
	return nil
}
