package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"reviewcli.dev/review/internal/coverage"
	"reviewcli.dev/review/internal/wire"
)

// runCoverage prints the semantic coverage matrix of one task against the
// current review scope. The tsk database is read through `tsk show` only.
func runCoverage(args []string, stdout, stderr io.Writer) int {
	// New grammar: coverage <mode> <arg> - task ID, spec PATH, issue REF or
	// text PATH - mapped onto the flag form the parser below already knows.
	if len(args) > 0 {
		switch args[0] {
		case "task", "spec", "issue", "text":
			if len(args) < 2 || strings.HasPrefix(args[1], "-") {
				writeError(stdout, "usage", "coverage "+args[0]+" needs its argument", "")
				return 2
			}
			mapped := "--text-file"
			switch args[0] {
			case "task":
				mapped = "--task"
			case "spec":
				mapped = "--spec"
			case "issue":
				mapped = "--issue"
			}
			args = append([]string{mapped, args[1]}, args[2:]...)
		}
	}
	fs := newFlagSet("coverage", stderr)
	session := addSessionFlag(fs, "default")
	scope := fs.String("scope", "turn", "turn, session or workingtree (workspace alias)")
	taskID := fs.String("task", "", "tsk task id")
	textFile := fs.String("text-file", "", "file with the task description (- reads stdin)")
	issue := fs.String("issue", "", "issue ref: gh:N, gh:owner/repo#N, GitLab URL, or cmd:<command>")
	spec := fs.String("spec", "", "swe-workflow spec: behavior.feature or a planning file/dir")
	from := fs.String("from", "", "explicit base ref (with --to and --spec): the swe pipeline range")
	to := fs.String("to", "", "explicit head ref (with --from and --spec)")
	title := fs.String("title", "", "task title when the text comes from --text-file")
	markdown := fs.Bool("markdown", false, "print the markdown matrix instead of JSON")
	profile := fs.String("coverprofile", "", "Go cover profile reported as a separate line-coverage signal")
	if err := fs.Parse(reorderArgs(args, map[string]bool{
		"--session": true, "-session": true, "--scope": true, "-scope": true,
		"--task": true, "-task": true, "--text-file": true, "-text-file": true,
		"--issue": true, "-issue": true, "--spec": true, "-spec": true,
		"--from": true, "-from": true, "--to": true, "-to": true,
		"--title": true, "-title": true, "--coverprofile": true, "-coverprofile": true,
	})); err != nil {
		writeError(stdout, "usage", err.Error(), "")
		return 2
	}
	if fs.NArg() != 0 {
		return report(stdout, stderr, nil, usage("coverage takes flags only, no positional arguments"))
	}
	sources := 0
	for _, s := range []string{*taskID, *textFile, *issue, *spec} {
		if s != "" {
			sources++
		}
	}
	if sources == 0 {
		return report(stdout, stderr, nil, usage("coverage needs --task ID, --issue REF, --spec PATH or --text-file PATH"))
	}
	if sources > 1 {
		return report(stdout, stderr, nil, usage("coverage takes one source: --task, --issue, --spec or --text-file"))
	}
	if (*from == "") != (*to == "") {
		return report(stdout, stderr, nil, usage("--from and --to go together"))
	}
	if *from != "" && *spec == "" {
		return report(stdout, stderr, nil, usage("--from/--to need --spec"))
	}
	var profileData []byte
	if *profile != "" {
		data, err := os.ReadFile(*profile)
		if err != nil {
			return report(stdout, stderr, nil, fmt.Errorf("read cover profile: %w", err))
		}
		profileData = data
	}
	svc, err := newService(*session)
	if err != nil {
		return report(stdout, stderr, nil, err)
	}
	var rep wire.CoverageReport
	switch {
	case *taskID != "":
		rep, err = svc.CoverageTask(*scope, *taskID, profileData)
	case *spec != "":
		text, source, serr := readSpec(*spec)
		if serr != nil {
			return report(stdout, stderr, nil, serr)
		}
		title := *title
		if title == "" {
			title = source
		}
		if *from != "" {
			rep, err = svc.CoverageSpecRefs(*from, *to, source, title, text, profileData)
		} else {
			rep, err = svc.CoverageSpec(*scope, source, title, text, profileData)
		}
	case *issue != "":
		iss, ierr := coverage.LoadIssue(*issue)
		if ierr != nil {
			return report(stdout, stderr, nil, ierr)
		}
		title := *title
		if title == "" {
			title = iss.Title
		}
		rep, err = svc.CoverageText(*scope, iss.Source, title, iss.Body, profileData)
	default:
		text, rerr := readTaskText(*textFile)
		if rerr != nil {
			return report(stdout, stderr, nil, rerr)
		}
		rep, err = svc.CoverageText(*scope, "", *title, text, profileData)
	}
	if err != nil {
		return report(stdout, stderr, rep, err)
	}
	if *markdown {
		if _, werr := io.WriteString(stdout, coverage.Markdown(rep)); werr != nil {
			fmt.Fprintln(stderr, "review:", werr)
			return 1
		}
		return 0
	}
	return report(stdout, stderr, rep, nil)
}

// readSpec accepts a behavior.feature, a planning file, or a planning
// directory (where behavior.feature wins over plan.md).
func readSpec(path string) (text, name string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", fmt.Errorf("read spec: %w", err)
	}
	target := path
	if info.IsDir() {
		target, err = findSpec(path)
		if err != nil {
			return "", "", err
		}
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", "", fmt.Errorf("read spec: %w", err)
	}
	return string(data), filepath.Base(target), nil
}

func findSpec(dir string) (string, error) {
	var feature, plan string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		switch filepath.Base(path) {
		case "behavior.feature":
			if feature == "" {
				feature = path
			}
		case "plan.md":
			if plan == "" {
				plan = path
			}
		}
		return nil
	})
	if feature != "" {
		return feature, nil
	}
	if plan != "" {
		return plan, nil
	}
	return "", fmt.Errorf("no behavior.feature or plan.md under %s", dir)
}

func readTaskText(path string) (string, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", fmt.Errorf("read task text: %w", err)
	}
	return strings.TrimSpace(string(data)) + "\n", nil
}
