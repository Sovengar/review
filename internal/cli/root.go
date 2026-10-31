// Package cli is the composition root: flags, JSON on stdout, diagnostics on
// stderr, and the only place that maps errors to process exit codes.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

const Version = "0.1.0"

// UsageError marks command-line misuse (exit code 2).
type UsageError struct{ Err error }

func (e UsageError) Error() string { return e.Err.Error() }
func (e UsageError) Unwrap() error { return e.Err }

func usage(format string, args ...any) error {
	return UsageError{Err: fmt.Errorf(format, args...)}
}

// Run executes one CLI invocation and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeError(stdout, "usage", "missing command", "")
		fmt.Fprintln(stderr, "review: missing command")
		return 2
	}
	cmd := args[0]
	switch cmd {
	case "version", "--version", "-v":
		if err := writeJSON(stdout, wire.Ack{OK: true, Message: Version}); err != nil {
			fmt.Fprintln(stderr, "review:", err)
			return 1
		}
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stderr, helpText())
		_ = writeJSON(stdout, wire.Ack{OK: true, Message: "help written to stderr"})
		return 0
	case "snapshot":
		return runSnapshot(args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	default:
		err := fmt.Errorf("unknown command %q", cmd)
		writeError(stdout, "usage", err.Error(), "")
		fmt.Fprintln(stderr, "review:", err)
		return 2
	}
}

func openRepo() (*gitx.Repo, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return gitx.Discover(dir)
}

func addSessionFlag(fs *flag.FlagSet, fallback string) *string {
	s := fs.String("session", fallback, "review session id")
	return s
}

func report(stdout, stderr io.Writer, rec wire.Record, err error) int {
	if err != nil {
		writeError(stdout, "error", err.Error(), "")
		fmt.Fprintln(stderr, "review:", err)
		return exitCode(err)
	}
	if err := writeJSON(stdout, rec); err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 1
	}
	return 0
}

func runSnapshot(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("snapshot", stderr)
	session := addSessionFlag(fs, "default")
	kind := fs.String("kind", "turn", "turn or workspace")
	if err := fs.Parse(args); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	repo, err := openRepo()
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	m, err := snapshot.New(repo, *session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	snap, err := m.Capture(*kind)
	return report(stdout, stderr, snap, err)
}

func runClean(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("clean", stderr)
	session := addSessionFlag(fs, "")
	if err := fs.Parse(args); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	repo, err := openRepo()
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	nrefs, err := repo.PruneReviewRefs(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	ntmp, err := repo.PruneTempIndexes()
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	return report(stdout, stderr, wire.Ack{OK: true, Message: fmt.Sprintf("removed %d refs and %d temp indexes", nrefs, ntmp)}, nil)
}

func writeJSON(w io.Writer, rec wire.Record) error {
	b, err := wire.Encode(rec)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func writeError(w io.Writer, code, message, detail string) {
	_ = writeJSON(w, wire.Error{Code: code, Message: message, Detail: detail})
}

func exitCode(err error) int {
	var ue UsageError
	if errors.As(err, &ue) {
		return 2
	}
	var fe *flag.ErrorHandling
	_ = fe
	if strings.Contains(err.Error(), "flag provided but not defined") {
		return 2
	}
	return 1
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func helpText() string {
	return `review — review agent-authored changes

Usage:
  review version
  review snapshot   [--session S] [--kind turn|workspace]
  review scope      <turn|session|workspace> [--session S]
  review tree       --at REF
  review file       PATH --at REF [--side new|old]
  review comment    add|list|update|delete ...
  review bundle     build --session S [--scope turn|session|workspace]
  review clean      [--session S]
  review rpc        --stdio
  review tui        --scope turn|session|workspace --handoff FILE [--session S]

Every non-interactive command writes one JSON document to stdout.
Diagnostics go to stderr. Exit codes: 0 ok, 1 error, 2 usage.
`
}

var _ = json.Valid
