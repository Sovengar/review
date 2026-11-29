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
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"reviewcli.dev/review/internal/bundle"
	"reviewcli.dev/review/internal/gitx"
	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/rpc"
	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/store"
	"reviewcli.dev/review/internal/tui"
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
		return runTUIEntry(nil, stdout, stderr)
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
	case "scope":
		return runScope(args[1:], stdout, stderr)
	case "tree":
		return runTree(args[1:], stdout, stderr)
	case "file":
		return runFile(args[1:], stdout, stderr)
	case "comment":
		return runComment(args[1:], stdout, stderr)
	case "bundle":
		return runBundle(args[1:], stdout, stderr)
	case "coverage":
		return runCoverage(args[1:], stdout, stderr)
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "api":
		return runAPI(args[1:], stdout, stderr)
	case "tui":
		return runTUI(args[1:], stdout, stderr)
	case "rpc":
		return runRPC(args[1:], stdout, stderr)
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
	kind := fs.String("kind", "turn", "turn or workingtree (workspace alias)")
	turnStart := fs.Bool("turn-start", false, "mark the snapshot as the start of the current turn")
	turnEnd := fs.Bool("turn-end", false, "mark the current turn as settled")
	if err := fs.Parse(args); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	*kind = canonicalScope(*kind)
	if *turnStart && *turnEnd {
		return report(stdout, stderr, nil, usage("--turn-start and --turn-end are exclusive"))
	}
	if (*turnStart || *turnEnd) && *kind != snapshot.ScopeTurn {
		return report(stdout, stderr, nil, usage("--turn-start/--turn-end only apply to the turn kind"))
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
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	if *turnStart || *turnEnd {
		// The turn boundary is a pointer, not a snapshot: record the current
		// snapshot even when the capture itself was skipped, so an unchanged
		// turn resolves to an empty diff instead of the previous one.
		st := store.Open(repo.Root)
		var err error
		if *turnStart {
			err = st.SaveTurnStart(*session, snap.Ref)
		} else {
			err = st.SaveTurnEnd(*session)
		}
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
	}
	return report(stdout, stderr, snap, nil)
}

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, name := range names {
			if a == name || strings.HasPrefix(a, name+"=") {
				return true
			}
		}
	}
	return false
}

func canonicalScope(scope string) string {
	switch scope {
	case snapshot.ScopeWorkspace, snapshot.ScopeWorkingTree:
		return snapshot.ScopeWorkingTree
	default:
		return scope
	}
}

// scopeFromFlags validates the revision flags for one scope kind and builds
// the parameterised scope the service resolves.
func scopeFromFlags(kind, rev, from, to string) (review.Scope, error) {
	sp := review.Scope{Kind: canonicalScope(kind), Rev: rev, From: from, To: to}
	switch sp.Kind {
	case snapshot.ScopeCommit:
		if strings.TrimSpace(rev) == "" {
			return sp, usage("commit scope needs --rev REV")
		}
		if from != "" || to != "" {
			return sp, usage("--from and --to only apply to the commits scope")
		}
	case snapshot.ScopeCommits:
		if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
			return sp, usage("commits scope needs --from REV and --to REV")
		}
		if rev != "" {
			return sp, usage("--rev only applies to the commit scope")
		}
	case snapshot.ScopeTurn, snapshot.ScopeSession, snapshot.ScopeWorkingTree:
		if rev != "" || from != "" || to != "" {
			return sp, usage("--rev/--from/--to only apply to the commit and commits scopes")
		}
	default:
		return sp, usage("unknown scope %q (want turn, session, workingtree, commit or commits)", kind)
	}
	return sp, nil
}

func reorderArgs(args []string, valueFlags map[string]bool) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, a)
	}
	return append(flags, positional...)
}

func newService(session string) (*review.Service, error) {
	repo, err := openRepo()
	if err != nil {
		return nil, err
	}
	if session == "" {
		session = resolveSession(repo)
	}
	return review.New(repo, session)
}

// resolveSession derives the current session from the environment, then falls
// back to the most recent session that owns snapshots in this repository.
func resolveSession(repo *gitx.Repo) string {
	for _, candidate := range []string{os.Getenv("REVIEW_SESSION"), os.Getenv("PI_SESSION_ID")} {
		if c := sanitizeSession(candidate); c != "" {
			return c
		}
	}
	if file := os.Getenv("PI_SESSION_FILE"); file != "" {
		base := filepath.Base(file)
		if i := strings.LastIndexByte(base, '.'); i > 0 {
			base = base[:i]
		}
		if c := sanitizeSession(base); c != "" {
			return c
		}
	}
	sessions, err := snapshot.SessionsWithSnapshots(repo)
	if err == nil {
		if best := snapshot.MostRecentSession(repo, sessions); best != "" {
			return best
		}
	}
	return "default"
}

func sanitizeSession(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func runScope(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("scope", stderr)
	session := addSessionFlag(fs, "default")
	rev := fs.String("rev", "", "commit revision for the commit scope")
	from := fs.String("from", "", "oldest revision for the commits scope")
	to := fs.String("to", "", "newest revision for the commits scope")
	if err := fs.Parse(reorderArgs(args, map[string]bool{
		"--session": true, "-session": true, "--rev": true, "-rev": true,
		"--from": true, "-from": true, "--to": true, "-to": true,
	})); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if fs.NArg() != 1 {
		return report(stdout, stderr, nil, usage("scope needs exactly one of turn|session|workingtree|commit|commits"))
	}
	sp, err := scopeFromFlags(fs.Arg(0), *rev, *from, *to)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	view, err := svc.OpenScopeSpec(sp)
	return report(stdout, stderr, view, err)
}

func runTree(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("tree", stderr)
	ref := fs.String("at", "", "immutable ref")
	if err := fs.Parse(args); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if *ref == "" {
		return report(stdout, stderr, nil, usage("tree needs --at REF"))
	}
	svc, err := newService("default")
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	tree, err := svc.ListTree(*ref)
	return report(stdout, stderr, tree, err)
}

func runFile(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("file", stderr)
	at := fs.String("at", "", "immutable ref")
	side := fs.String("side", wire.SideNew, "new or old")
	if err := fs.Parse(reorderArgs(args, map[string]bool{"--at": true, "-at": true, "--side": true, "-side": true})); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if fs.NArg() != 1 || *at == "" {
		return report(stdout, stderr, nil, usage("file needs PATH and --at REF"))
	}
	svc, err := newService("default")
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	file, err := svc.OpenFile(*at, fs.Arg(0), *side)
	return report(stdout, stderr, file, err)
}

func runRPC(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("rpc", stderr)
	session := addSessionFlag(fs, "default")
	stdio := fs.Bool("stdio", false, "serve JSONL on stdin/stdout")
	if err := fs.Parse(args); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if !*stdio {
		return report(stdout, stderr, nil, usage("rpc needs --stdio"))
	}
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	if err := rpc.Serve(os.Stdin, stdout, svc, *session); err != nil {
		fmt.Fprintln(stderr, "review rpc:", err)
		return 1
	}
	return 0
}

func runBundle(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "build" {
		return report(stdout, stderr, nil, usage("bundle needs build"))
	}
	fs := newFlagSet("bundle build", stderr)
	session := addSessionFlag(fs, "default")
	scope := fs.String("scope", "turn", "turn, session, workingtree (workspace alias), commit or commits")
	rev := fs.String("rev", "", "commit revision for the commit scope")
	from := fs.String("from", "", "oldest revision for the commits scope")
	to := fs.String("to", "", "newest revision for the commits scope")
	task := fs.String("task", "", "tsk task id: append its requirement coverage matrix")
	if err := fs.Parse(args[1:]); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	sp, err := scopeFromFlags(*scope, *rev, *from, *to)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	if *task != "" {
		if sp.Kind == review.ScopeCommit || sp.Kind == review.ScopeCommits {
			return report(stdout, stderr, nil, usage("--task does not support commit scopes"))
		}
		cov, err := svc.CoverageTask(sp.Kind, *task, nil)
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		b, err := svc.BuildBundleWithCoverage(sp.Kind, &cov)
		return report(stdout, stderr, b, err)
	}
	b, err := svc.BuildBundleScope(sp)
	return report(stdout, stderr, b, err)
}

// runDiff prints the raw unified patch for a scope. It deliberately emits no
// JSON and no colour so the caller can pipe it to any pager:
//
//	review diff --scope turn | delta
func runDiff(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("diff", stderr)
	session := addSessionFlag(fs, "")
	scope := fs.String("scope", "turn", "turn, session, workingtree (workspace alias), commit or commits")
	rev := fs.String("rev", "", "commit revision for the commit scope")
	from := fs.String("from", "", "oldest revision for the commits scope")
	to := fs.String("to", "", "newest revision for the commits scope")
	if err := fs.Parse(reorderArgs(args, map[string]bool{
		"--session": true, "-session": true, "--scope": true, "-scope": true,
		"--rev": true, "-rev": true, "--from": true, "-from": true, "--to": true, "-to": true,
	})); err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 2
	}
	sp, err := scopeFromFlags(*scope, *rev, *from, *to)
	if err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 2
	}
	svc, err := newService(*session)
	if err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 1
	}
	patch, err := svc.RawDiffScope(sp)
	if err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 1
	}
	if _, err := io.WriteString(stdout, patch); err != nil {
		fmt.Fprintln(stderr, "review:", err)
		return 1
	}
	return 0
}

// runAPI prints the API contract report for one scope. It never changes the
// exit code: a breaking change is a review signal, not a gate.
func runAPI(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("api", stderr)
	session := addSessionFlag(fs, "")
	scope := fs.String("scope", "turn", "turn, session or workingtree (workspace alias)")
	if err := fs.Parse(reorderArgs(args, map[string]bool{
		"--session": true, "-session": true, "--scope": true, "-scope": true,
	})); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	*scope = canonicalScope(*scope)
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	rec, err := svc.APIContracts(*scope)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	return report(stdout, stderr, rec, nil)
}

func runTUI(args []string, stdout, stderr io.Writer) int {
	return runTUIEntry(args, stdout, stderr)
}

func runTUIEntry(args []string, stdout, stderr io.Writer) int {
	explicitScope := hasFlag(args, "--scope", "-scope")
	explicitSession := hasFlag(args, "--session", "-session")
	fs := newFlagSet("tui", stderr)
	session := fs.String("session", "", "review session id (default when omitted)")
	scope := fs.String("scope", snapshot.ScopeWorkingTree, "turn, session, workingtree (workspace alias), commit or commits")
	rev := fs.String("rev", "", "commit revision for the commit scope")
	from := fs.String("from", "", "oldest revision for the commits scope")
	to := fs.String("to", "", "newest revision for the commits scope")
	handoff := fs.String("handoff", "", "handoff file path (optional outside Pi)")
	headless := fs.Bool("headless", false, "run without a terminal")
	action := fs.String("action", "none", "headless action: send, cancel or none")
	delivery := fs.String("delivery", wire.DeliverySend, "send, steer or followUp")
	watch := fs.Bool("watch", false, "reload workingtree scope when the worktree changes")
	keepOpen := fs.Bool("keep-open", false, "keep the cockpit open after send (side-pane mode)")
	task := fs.String("task", "", "tsk task id: enables the T requirement-coverage overlay")
	fs.Usage = func() { fmt.Fprint(stderr, tuiHelpText()) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if !explicitSession {
		*session = "default"
	}
	sp, err := scopeFromFlags(*scope, *rev, *from, *to)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	if *watch {
		if explicitScope && sp.Kind != snapshot.ScopeWorkingTree {
			return report(stdout, stderr, nil, usage("--watch only supports workingtree scope"))
		}
		sp = review.ScopeOf(snapshot.ScopeWorkingTree)
	}
	*scope = sp.Kind
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	if *scope == snapshot.ScopeTurn {
		turns, err := svc.Snapshots.TurnSnapshots()
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		if len(turns) == 0 {
			return report(stdout, stderr, nil, fmt.Errorf("no turn snapshots yet: run the agent once, or use --scope workingtree"))
		}
	}
	if *headless && *action == "none" {
		return report(stdout, stderr, wire.Ack{OK: true, Message: "no handoff written"}, nil)
	}
	if !*headless {
		finished := ""
		opts := []tui.Option{tui.WithTask(*task)}
		if *keepOpen {
			opts = append(opts, tui.WithKeepOpen())
		}
		err := tui.RunWithEditorWatch(svc, svc.Session, sp, *handoff, *delivery, func(a string, active review.Scope) error {
			finished = a
			// The cockpit may have fallen back to another scope (an empty
			// session, for example), so the handoff follows the active one.
			sp = active
			if *handoff != "" {
				_, err := finishHandoff(svc, sp, *handoff, a, *delivery)
				return err
			}
			return nil
		}, func(path string, line int) error {
			return openEditor(svc.Repo.Root, path, line)
		}, *watch, opts...)
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		if *handoff == "" && finished == wire.ActionSend {
			b, err := svc.BuildBundleScope(sp)
			if err != nil {
				return report(stdout, stderr, nil, err)
			}
			ids := make([]string, 0, len(b.Comments))
			for _, c := range b.Comments {
				ids = append(ids, c.ID)
			}
			if err := svc.MarkSent(ids); err != nil {
				return report(stdout, stderr, nil, err)
			}
			fmt.Fprint(stdout, b.Markdown)
		}
		return 0
	}
	if *handoff == "" {
		return report(stdout, stderr, nil, usage("headless tui needs --handoff FILE"))
	}
	h, err := finishHandoff(svc, sp, *handoff, *action, *delivery)
	return report(stdout, stderr, h, err)
}

func openEditor(dir, path string, line int) error {
	editor := os.Getenv("EDITOR")
	if strings.TrimSpace(editor) == "" {
		editor = "nvim"
	}
	args := []string{path}
	switch filepath.Base(editor) {
	case "nvim", "vim", "vi", "nano", "emacs", "hx", "helix":
		args = []string{"+" + strconv.Itoa(line), path}
	}
	cmd := exec.Command(editor, args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func finishHandoff(svc *review.Service, sp review.Scope, path, action, delivery string) (wire.Handoff, error) {
	b, err := svc.BuildBundleScope(sp)
	if err != nil && action == wire.ActionSend {
		return wire.Handoff{}, err
	}
	if err != nil {
		b = wire.Bundle{}
	}
	h, err := bundle.NewHandoff(action, delivery, b)
	if err != nil {
		return wire.Handoff{}, err
	}
	if err := bundle.WriteHandoff(path, h); err != nil {
		return wire.Handoff{}, err
	}
	if h.Action == wire.ActionSend {
		ids := make([]string, 0, len(b.Comments))
		for _, c := range b.Comments {
			ids = append(ids, c.ID)
		}
		if err := svc.MarkSent(ids); err != nil {
			return wire.Handoff{}, err
		}
	}
	return h, nil
}

func runComment(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return report(stdout, stderr, nil, usage("comment needs add|list|update|delete"))
	}
	sub := args[0]
	args = args[1:]
	switch sub {
	case "add":
		fs := newFlagSet("comment add", stderr)
		session := addSessionFlag(fs, "default")
		path := fs.String("path", "", "file path")
		ref := fs.String("ref", "", "snapshot ref")
		side := fs.String("side", wire.SideNew, "new or old")
		scope := fs.String("scope", wire.ScopeLine, "line, hunk or file")
		start := fs.Int("start", 0, "start line")
		end := fs.Int("end", 0, "end line")
		body := fs.String("body", "", "comment body")
		author := fs.String("author", wire.AuthorUser, "user or agent")
		parent := fs.String("parent", "", "parent comment id for a reply")
		fp := fs.String("hunk-fingerprint", "", "hunk fingerprint")
		before := fs.String("context-before", "", "context before")
		selected := fs.String("selected-text", "", "selected text")
		after := fs.String("context-after", "", "context after")
		if err := fs.Parse(args); err != nil {
			writeError(stdout, "usage", err.Error(), "")
			return 2
		}
		svc, err := newService(*session)
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		c, err := svc.AddComment(review.CommentInput{
			Path: *path, Side: *side, Scope: *scope, StartLine: *start, EndLine: *end,
			SnapshotRef: *ref, HunkFingerprint: *fp, ContextBefore: *before,
			SelectedText: *selected, ContextAfter: *after, Body: *body,
			Author: *author, ParentID: *parent,
		})
		return report(stdout, stderr, c, err)
	case "list":
		fs := newFlagSet("comment list", stderr)
		session := addSessionFlag(fs, "default")
		at := fs.String("at", "", "ref used to project stale comments")
		author := fs.String("author", "", "filter by user or agent")
		scopeFilter := fs.String("scope", "", "filter by line, hunk or file")
		_ = fs.Bool("json", false, "machine-readable output (always on)")
		if err := fs.Parse(args); err != nil {
			writeError(stdout, "usage", err.Error(), "")
			return 2
		}
		svc, err := newService(*session)
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		ref := *at
		if ref == "" {
			turns, err := svc.Snapshots.TurnSnapshots()
			if err != nil {
				return report(stdout, stderr, nil, err)
			}
			if len(turns) > 0 {
				ref = turns[len(turns)-1].Ref
			}
		}
		comments, err := svc.ListComments(ref)
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		if *author != "" || *scopeFilter != "" {
			filtered := make([]wire.Comment, 0, len(comments))
			for _, c := range comments {
				a := c.Author
				if a == "" {
					a = wire.AuthorUser
				}
				sc := c.Scope
				if sc == "" {
					sc = wire.ScopeLine
				}
				if *author != "" && a != *author {
					continue
				}
				if *scopeFilter != "" && sc != *scopeFilter {
					continue
				}
				filtered = append(filtered, c)
			}
			comments = filtered
		}
		return report(stdout, stderr, wire.Ack{OK: true, Message: fmt.Sprintf("%d comments", len(comments)), Comments: comments}, nil)
	case "update":
		fs := newFlagSet("comment update", stderr)
		id := fs.String("id", "", "comment id")
		body := fs.String("body", "", "new body")
		state := fs.String("state", "", "new state")
		if err := fs.Parse(reorderArgs(args, map[string]bool{"--id": true, "-id": true, "--body": true, "-body": true, "--state": true, "-state": true})); err != nil {
			writeError(stdout, "usage", err.Error(), "")
			return 2
		}
		if fs.NArg() > 0 && *id == "" {
			*id = fs.Arg(0)
		}
		svc, err := newService("default")
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		c, err := svc.UpdateComment(*id, *body, *state)
		return report(stdout, stderr, c, err)
	case "delete":
		fs := newFlagSet("comment delete", stderr)
		id := fs.String("id", "", "comment id")
		if err := fs.Parse(reorderArgs(args, map[string]bool{"--id": true, "-id": true})); err != nil {
			writeError(stdout, "usage", err.Error(), "")
			return 2
		}
		if fs.NArg() > 0 && *id == "" {
			*id = fs.Arg(0)
		}
		svc, err := newService("default")
		if err != nil {
			return report(stdout, stderr, nil, err)
		}
		if err := svc.DeleteComment(*id); err != nil {
			return report(stdout, stderr, nil, err)
		}
		return report(stdout, stderr, wire.Ack{OK: true, Message: "comment deleted"}, nil)
	default:
		return report(stdout, stderr, nil, usage("unknown comment subcommand %q", sub))
	}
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

func tuiHelpText() string {
	return `review [--scope turn|session|workingtree] [--session S] [--handoff FILE]
review [--scope commit --rev REV | --scope commits --from REV --to REV] [...]

Open the review cockpit. With no arguments it opens workingtree scope with the
local session id "default"; it never derives a session from the environment.
--handoff is optional: with Pi the extension passes it; without it, pressing s
prints the bundle markdown to stdout.

Options:
  --scope     turn | session | workingtree (workspace alias) | commit | commits
              (default workingtree)
  --rev       commit revision for the commit scope
  --from      oldest revision for the commits scope (inclusive)
  --to        newest revision for the commits scope (inclusive)
  --session   review session id (default when omitted)
  --handoff   write the handoff JSON atomically instead of printing markdown
  --delivery  send | steer | followUp (default send)
  --watch     reload workingtree scope when the worktree changes (debounced)
              (turn and session scopes follow new snapshots on their own)
  --keep-open keep the cockpit open after send (side-pane mode: the handoff
              is delivered by a file poller, not by the exit code)

The cockpit commit picker (ctrl-c) lists the newest commits first: enter reviews one
commit, space marks a range endpoint and enter reviews the inclusive range.
`
}

func helpText() string {
	return `review - review agent-authored changes

Queries (read-only, safe to pipe):
  review [turn|session|workingtree] [--session S] [--handoff FILE]        cockpit
  review commit REV [flags]                                              cockpit on one commit
  review commits FROM TO [flags]                                         cockpit on a contiguous range
  review show [SCOPE] [--json]                                           the change: raw patch, JSON view with --json
  review show verdict [--session S]                                      the latest recorded verdict
  review show comment ID                                                 one comment
  review show tree REF                                                   one snapshot tree
  review show file PATH --at REF [--side new|old]                        one file at a ref
  review show bundle [SCOPE] [--task ID]                                 the delivery markdown
  review list comments|verdicts|snapshots [--session S]
  review coverage task ID [--markdown]
  review coverage spec PATH [--from BASE --to HEAD] [--markdown]
  review coverage issue REF [--markdown]
  review coverage text PATH [--markdown]
  review contracts [turn|session|workingtree] [--session S]              OpenAPI contract diff
  review version

Mutations (they write .review/ and snapshot refs):
  review save snapshot [--kind turn|workingtree] [--session S]
  review start turn [--session S]                                        open the turn boundary
  review end turn [--session S]                                          close the turn boundary
  review add comment --path P --ref REF --start N --body T [--author user|agent]
  review update comment ID --body T
  review delete comment ID
  review save verdict --decision pass|fix [--summary T] [--severity-json S]
                    [--scope turn|session|workingtree|commit|commits] [--rev REV | --from REV --to REV]
  review prune [--session S]

SCOPE = turn | session | workingtree | commit REV | commits FROM TO
  commit REV     first parent of REV -> REV (root commits diff against the empty tree)
  commits F T    first parent of FROM -> TO; inclusive, first-parent semantics
                 (the range must be contiguous: FROM must be an ancestor of TO)

Every query writes one JSON document to stdout, except:
  review show [SCOPE] without --json writes the raw unified patch;
  review coverage --markdown writes the markdown matrix.
Diagnostics go to stderr. Exit codes: 0 ok, 1 error, 2 usage.
The cockpit is the only interactive surface; its handoff file is the Pi contract.

Transport (internal): review rpc --stdio

Legacy aliases (hidden, one release): snapshot clean scope diff api tree file
comment verdict bundle tui

Cockpit keys:
  tab            cycle scope turn -> session -> workingtree -> turn
  ctrl-c         open the commit hashes picker (enter one commit, space+enter a range)
  j/k            move down/up (files, content or queue)
  pgup/pgdn      move ten lines in the content pane
  esc            close the open overlay, or go back to the diff pane
  J/K            next/previous hunk, and ctrl+down/ctrl+up do the same
  {/}            previous/next changed file
  g/G            first/last line of the content
  /              search the scope; enter jumps, n/N move, esc clears
  [ / ]          previous/next comment
  enter          open the selected file and focus the diff pane
  a              toggle agent replies (hidden by default)
  space          expand thread (comments overlay)
  v              cycle the layout stacked -> split -> none (file) -> auto
  c              open the comment menu: c line/hunk, f file, x expand, esc cancel
                 (from the explorer c comments the whole file at once)
  cx             expand the comment under the cursor; repeat to walk the
                 file-level comments, the diff footer shows the position
  C              toggle the floating comments overlay
  e              toggle the explorer pane
  E              open $EDITOR at the current file and line
  T              toggle the requirement coverage overlay (needs --task ID)
  x              delete the selected queued comment
  s              send (or print the bundle when there is no handoff file)
  q              cancel`
}

var _ = json.Valid
