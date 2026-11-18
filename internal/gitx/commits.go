package gitx

import (
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// CommitInfo is one entry of the repository history, newest first.
type CommitInfo struct {
	Hash    string
	Short   string
	Time    int64
	Subject string
}

// Commits lists at most limit commits reachable from HEAD, newest first. An
// unborn HEAD yields an empty list, never an error.
func (r *Repo) Commits(limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 50
	}
	if _, ok, _ := r.Head(); !ok {
		return nil, nil
	}
	out, err := runGit(r.Root, nil, "log", "--no-color", "-n", strconv.Itoa(limit),
		"--format=%H%x00%h%x00%ct%x00%s", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var commits []CommitInfo
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 4)
		if len(parts) != 4 {
			continue
		}
		ts, _ := strconv.ParseInt(parts[2], 10, 64)
		commits = append(commits, CommitInfo{Hash: parts[0], Short: parts[1], Time: ts, Subject: parts[3]})
	}
	return commits, nil
}

// IsAncestor reports whether ancestor is reachable from descendant. It uses
// git merge-base --is-ancestor: exit 0 means true, exit 1 means false, any
// other status is a real error (for example an unknown object).
func (r *Repo) IsAncestor(ancestor, descendant string) (bool, error) {
	cmd := exec.Command("git", "merge-base", "--is-ancestor", ancestor, descendant)
	cmd.Dir = r.Root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
		return false, nil
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = err.Error()
	}
	return false, fmt.Errorf("git merge-base --is-ancestor: %s", msg)
}
