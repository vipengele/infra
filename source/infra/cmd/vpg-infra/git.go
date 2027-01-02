package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// maxClockSkew is how far ahead of this machine's clock the clock that dated a
// commit can be.
const maxClockSkew = 5 * time.Minute

// commitTime returns the committer time of HEAD of the git checkout that holds
// the manifest at entry, whose included files are files. That time must describe
// what is deployed, so it refuses a manifest's folder with uncommitted or
// untracked changes, and a file that git does not track, as an ignored one. The
// whole folder counts, because a deleted file leaves no name among files. It
// refuses a commit dated in the future: a deploy records the time and refuses
// earlier ones, so that commit would block every later deploy.
func commitTime(ctx context.Context, entry string, files []string) (time.Time, error) {
	dir, err := filepath.Abs(filepath.Dir(entry))
	if err != nil {
		return time.Time{}, err
	}
	// git knows a file by where it is, not by the symlinks that lead there.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return time.Time{}, err
	}
	notInCheckout := errors.New("the manifest is not in a git checkout: deploy from one, which tells which commit is deployed")
	// git runs only in the folder that holds .git. Left to discover a repository from
	// the manifest's folder, it can take one that tracked files form.
	root := real
	for {
		// .git is a file in a worktree.
		if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
			break
		}
		if root == filepath.Dir(root) {
			return time.Time{}, notInCheckout
		}
		root = filepath.Dir(root)
	}
	if out, err := git(ctx, root, "rev-parse", "--is-inside-work-tree"); err != nil || out != "true\n" {
		return time.Time{}, errors.Join(notInCheckout, err)
	}
	folder, err := filepath.Rel(root, real)
	if err != nil {
		return time.Time{}, err
	}
	changed, err := git(ctx, root, "status", "--porcelain", "--untracked-files=all", "--", folder)
	if err != nil {
		return time.Time{}, err
	}
	if changed != "" {
		return time.Time{}, fmt.Errorf("the manifest's folder has uncommitted or untracked files; commit them first:\n%s", strings.TrimSuffix(changed, "\n"))
	}
	args := []string{"ls-files", "--error-unmatch", "--"}
	for _, f := range append([]string{entry}, files...) {
		name, err := filepath.Rel(filepath.Dir(entry), f)
		if err != nil {
			return time.Time{}, err
		}
		target, err := filepath.EvalSymlinks(filepath.Join(real, name))
		if err != nil {
			return time.Time{}, err
		}
		if name, err = filepath.Rel(root, target); err != nil {
			return time.Time{}, err
		}
		args = append(args, name)
	}
	if _, err := git(ctx, root, args...); err != nil {
		return time.Time{}, fmt.Errorf("a file of the manifest is not committed: %w", err)
	}
	out, err := git(ctx, root, "log", "--no-show-signature", "-1", "--format=%ct", "HEAD")
	if err != nil {
		return time.Time{}, fmt.Errorf("read the commit of the manifest: %w", err)
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the commit time of the manifest: %w", err)
	}
	// The seconds are compared as an integer: time.Unix wraps a value near
	// MaxInt64 into the past.
	if seconds > time.Now().Add(maxClockSkew).Unix() {
		return time.Time{}, fmt.Errorf("the commit of the manifest is dated in the future, %d seconds after 1970: fix the clock and commit again", seconds)
	}
	committed := time.Unix(seconds, 0)
	return committed, nil
}

// git runs git in dir, which holds .git, and returns its output. It writes nothing
// to the checkout. Tracked files can form a bare repository whose config names
// programs to run: no commit can contain .git, so git never uses one from dir. It
// runs no file system monitor either.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		"-C", dir, "--no-optional-locks", "--literal-pathspecs",
		"-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false",
	}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
