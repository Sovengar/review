// Package cli is the composition root: flags, JSON on stdout, diagnostics on
// stderr, and the only place that maps errors to process exit codes.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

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
	default:
		err := fmt.Errorf("unknown command %q", cmd)
		writeError(stdout, "usage", err.Error(), "")
		fmt.Fprintln(stderr, "review:", err)
		return 2
	}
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
