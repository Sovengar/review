// Package gitx contains git plumbing only. It knows how to build snapshots with
// a temporary index, read objects at a ref, and enumerate/prune review refs. It
// never writes the user's index, worktree, HEAD or user refs.
package gitx

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

type Repo struct {
	Root      string
	GitDir    string
	CommonDir string
}

type RefInfo struct {
	Name   string
	Commit string
	Tree   string
}

func Discover(dir string) (*Repo, error) {
	root, err := runGit(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("not a git repository: %w", err)
	}
	gitDir, err := runGit(dir, nil, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return nil, err
	}
	commonDir, err := runGit(dir, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	return &Repo{Root: strings.TrimSpace(root), GitDir: strings.TrimSpace(gitDir), CommonDir: strings.TrimSpace(commonDir)}, nil
}

func runGit(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

func (r *Repo) Git(args ...string) (string, error) {
	return runGit(r.Root, nil, args...)
}

func (r *Repo) GitEnv(env []string, args ...string) (string, error) {
	return runGit(r.Root, env, args...)
}

func (r *Repo) Head() (string, bool, error) {
	out, err := runGit(r.Root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", false, nil
	}
	return strings.TrimSpace(out), true, nil
}

func (r *Repo) Resolve(ref string) (commit, tree string, err error) {
	commit, err = r.ResolveCommit(ref)
	if err != nil {
		return "", "", err
	}
	tree, err = r.TreeOf(commit)
	if err != nil {
		return "", "", err
	}
	return commit, tree, nil
}

func (r *Repo) ResolveCommit(ref string) (string, error) {
	out, err := runGit(r.Root, nil, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (r *Repo) TreeOf(commit string) (string, error) {
	out, err := runGit(r.Root, nil, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (r *Repo) ParentOf(commit string) (string, bool, error) {
	out, err := runGit(r.Root, nil, "rev-parse", "--verify", commit+"^")
	if err != nil {
		return "", false, nil
	}
	return strings.TrimSpace(out), true, nil
}

func (r *Repo) tempIndex() (string, func(), error) {
	f, err := os.CreateTemp(r.CommonDir, "review-index-*")
	if err != nil {
		return "", nil, err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", nil, err
	}
	cleanup := func() { _ = os.Remove(name) }
	return name, cleanup, nil
}

// TreeFromWorktree stages the worktree into a private temporary index and
// returns the resulting tree. The user's index is never opened.
func (r *Repo) TreeFromWorktree() (string, error) {
	idx, cleanup, err := r.tempIndex()
	if err != nil {
		return "", err
	}
	defer cleanup()
	env := []string{"GIT_INDEX_FILE=" + idx}
	if _, err := runGit(r.Root, env, "read-tree", "--empty"); err != nil {
		return "", err
	}
	if head, ok, _ := r.Head(); ok {
		if _, err := runGit(r.Root, env, "read-tree", head); err != nil {
			return "", err
		}
	}
	if _, err := runGit(r.Root, env, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	out, err := runGit(r.Root, env, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// CommitTree creates a deterministic commit for tree, using ts as the fixed
// author and committer time.
func (r *Repo) CommitTree(tree, parent, label string, ts int64) (string, error) {
	date := "@" + strconv.FormatInt(ts, 10) + " +0000"
	env := []string{
		"GIT_AUTHOR_NAME=review",
		"GIT_AUTHOR_EMAIL=review@localhost",
		"GIT_COMMITTER_NAME=review",
		"GIT_COMMITTER_EMAIL=review@localhost",
		"GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_DATE=" + date,
	}
	args := []string{"commit-tree", tree, "-m", "review snapshot " + label}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	out, err := runGit(r.Root, env, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (r *Repo) UpdateRef(ref, commit string) error {
	_, err := runGit(r.Root, nil, "update-ref", ref, commit)
	return err
}

func (r *Repo) DeleteRef(ref string) error {
	_, err := runGit(r.Root, nil, "update-ref", "-d", ref)
	return err
}

func (r *Repo) ListRefs(prefix string) ([]RefInfo, error) {
	out, err := runGit(r.Root, nil, "for-each-ref", "--format=%(refname)", "--sort=refname", prefix)
	if err != nil {
		return nil, err
	}
	var refs []RefInfo
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		commit, tree, err := r.Resolve(name)
		if err != nil {
			return nil, err
		}
		refs = append(refs, RefInfo{Name: name, Commit: commit, Tree: tree})
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Name < refs[j].Name })
	return refs, nil
}

// PruneReviewRefs deletes refs under refs/review, optionally narrowed to one
// session. No ref outside refs/review is ever touched.
func (r *Repo) PruneReviewRefs(session string) (int, error) {
	prefix := "refs/review/"
	if session != "" {
		prefix = "refs/review/" + session + "/"
	}
	refs, err := r.ListRefs(prefix)
	if err != nil {
		return 0, err
	}
	for _, ref := range refs {
		if _, err := runGit(r.Root, nil, "update-ref", "-d", ref.Name); err != nil {
			return 0, err
		}
	}
	return len(refs), nil
}

// PruneTempIndexes removes private index files leaked by an interrupted
// snapshot. They live in the git common dir and are always prefixed.
func (r *Repo) PruneTempIndexes() (int, error) {
	matches, err := filepath.Glob(filepath.Join(r.CommonDir, "review-index-*"))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range matches {
		if err := os.Remove(name); err == nil {
			n++
		} else if !errors.Is(err, os.ErrNotExist) {
			return n, err
		}
	}
	return n, nil
}

func TreeSHA(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func FixedTime(label string) int64 {
	const base = int64(1700000000)
	n := int64(0)
	for i := len(label) - 1; i >= 0; i-- {
		if label[i] >= '0' && label[i] <= '9' {
			n = n*10 + int64(label[i]-'0')
		}
	}
	// Keep labels distinct while remaining independent of wall-clock time.
	return base + n*60 + int64(len(label))
}

var _ = time.Now
