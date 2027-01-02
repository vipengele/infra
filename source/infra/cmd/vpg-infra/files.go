package main

import (
	"bytes"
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
	if err := noSymlink(root.Lstat, filepath.Dir(name)); err != nil {
		return err
	}
	return writeNew(root, name, content, 0o644)
}

// replaceFile swaps the content of the file name from before to after. The new
// content is complete on disk before it takes the name, so a failure leaves the
// file as it was. A file that no longer holds before is an error.
//
// The temporary file is also the lock: its name is fixed per target and only one
// writer can create it, so no other replaceFile runs between the compare and the
// rename, which releases it.
func replaceFile(root *os.Root, name string, before, after []byte) error {
	if err := noSymlink(root.Lstat, name); err != nil {
		return err
	}
	info, err := root.Stat(name)
	if err != nil {
		return err
	}
	temp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".tmp")
	err = writeNew(root, temp, after, info.Mode().Perm())
	if errors.Is(err, fs.ErrExist) {
		// It belongs to another writer, so it is not removed here.
		return fmt.Errorf("another command may be changing %s; if none is running, remove %q and run this again",
			name, filepath.Join(root.Name(), temp))
	}
	if err != nil {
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
// created when it fails, and leaves a file that was already there.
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

// openFolder opens the folder of the manifest at file for writing. It refuses a
// folder that checkFolder refuses.
func openFolder(file string) (*os.Root, error) {
	dir := filepath.Dir(file)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if err := checkFolder(root, dir); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return root, nil
}

// checkFolder is an error when dir, which root has open, is reached through a
// symlink that a checkout can contain: one below the outermost folder on its
// absolute path that holds .git. The outermost counts because a symlink in the
// checkout can lead to a folder with a .git of its own. Symlinks from that folder up
// belong to the system, such as /tmp on macOS. Without a .git only dir itself is
// checked, because nothing shows where the files of someone else start.
func checkFolder(root *os.Root, dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	// The system applies a leading ".." to the real working directory, and Abs to the
	// path it was entered by. Where the two differ, the folder that is open is not the
	// one on the path checked below.
	opened, err := root.Stat(".")
	if err != nil {
		return err
	}
	if named, err := os.Stat(abs); err != nil || !os.SameFile(opened, named) {
		return errors.New("the path of --file leaves the current folder through a symlink, which is not written through; give an absolute path")
	}

	isLink := func(at, shown string) error {
		if name := filepath.Base(shown); name == "." || name == ".." {
			shown = filepath.Base(at)
		}
		return notSymlink(func(string) (fs.FileInfo, error) { return os.Lstat(at) }, shown)
	}
	refused := isLink(abs, dir)
	var below error // the outermost symlink below at
	// shown is at as the user wrote it, so that an error adds no path to theirs.
	for at, shown := abs, dir; ; at, shown = filepath.Dir(at), filepath.Join(shown, "..") {
		// .git is a file in a worktree.
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			refused = below
		}
		if err := isLink(at, shown); err != nil {
			below = err
		}
		if at == filepath.Dir(at) {
			return refused
		}
	}
}

// lstatFunc is os.Lstat or the Lstat of an os.Root.
type lstatFunc func(name string) (fs.FileInfo, error)

// noSymlink is an error when the relative path name, or a folder on the way to
// it, is a symlink.
func noSymlink(lstat lstatFunc, name string) error {
	at := ""
	for segment := range strings.SplitSeq(filepath.Clean(name), string(filepath.Separator)) {
		at = filepath.Join(at, segment)
		if err := notSymlink(lstat, at); err != nil {
			return err
		}
	}
	return nil
}

// notSymlink is an error when name itself is a symlink.
func notSymlink(lstat lstatFunc, name string) error {
	info, err := lstat(name)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink, which is not written through", name)
	}
	return nil
}
