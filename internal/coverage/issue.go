package coverage

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
)

// Issue is the requirement source when it does not come from tsk: a GitHub,
// GitLab or any other tracker issue reduced to a title and a markdown body.
type Issue struct {
	Source string
	Title  string
	Body   string
}

var issueNumberRe = regexp.MustCompile(`\d+`)
var ghRepoIssueRe = regexp.MustCompile(`^([\w.-]+/[\w.-]+)#(\d+)$`)

// LoadIssue resolves an issue reference into text. Supported forms:
//
//	gh:123                      GitHub issue of the current repository
//	gh:owner/repo#123           GitHub issue of another repository
//	github:123, https://github.com/owner/repo/issues/123
//	glab:123                    GitLab issue of the current project
//	glab:group/project#123, https://gitlab.com/group/project/-/issues/123
//	cmd:<shell command>         anything else: Jira, Linear, a curl call
//
// The command must print the issue body as markdown. `--text-file` remains the
// escape hatch when no CLI is installed.
func LoadIssue(ref string) (Issue, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Issue{}, fmt.Errorf("empty issue reference")
	}
	if strings.HasPrefix(ref, "cmd:") {
		return runIssueCommand(strings.TrimPrefix(ref, "cmd:"))
	}
	provider, number, repo, err := parseIssueRef(ref)
	if err != nil {
		return Issue{}, err
	}
	switch provider {
	case "github":
		if _, err := exec.LookPath("gh"); err != nil {
			return Issue{}, fmt.Errorf("gh not found in PATH; use --text-file or --issue cmd:<command>")
		}
		args := []string{"issue", "view", number, "--json", "title,body"}
		if repo != "" {
			args = append(args, "-R", repo)
		}
		return runIssueJSON("gh", args, "body", "github:"+number)
	default:
		if _, err := exec.LookPath("glab"); err != nil {
			return Issue{}, fmt.Errorf("glab not found in PATH; use --text-file or --issue cmd:<command>")
		}
		args := []string{"issue", "view", number, "-F", "json"}
		if repo != "" {
			args = append(args, "-R", repo)
		}
		return runIssueJSON("glab", args, "description", "gitlab:"+number)
	}
}

func parseIssueRef(ref string) (provider, number, repo string, err error) {
	if u, uerr := url.Parse(ref); uerr == nil && u.Host != "" {
		return parseIssueURL(u)
	}
	for _, prefix := range []struct{ p, name string }{{"gh:", "github"}, {"github:", "github"}, {"glab:", "gitlab"}, {"gitlab:", "gitlab"}} {
		if !strings.HasPrefix(ref, prefix.p) {
			continue
		}
		rest := strings.TrimPrefix(ref, prefix.p)
		if m := ghRepoIssueRe.FindStringSubmatch(rest); m != nil {
			return prefix.name, m[2], m[1], nil
		}
		if n := issueNumberRe.FindString(rest); n != "" {
			return prefix.name, n, "", nil
		}
		return "", "", "", fmt.Errorf("issue reference %q needs a number", ref)
	}
	if n := issueNumberRe.FindString(ref); n != "" && n == strings.TrimSpace(ref) {
		return "github", n, "", nil
	}
	return "", "", "", fmt.Errorf("unsupported issue reference %q: use gh:N, glab:N, a GitHub/GitLab URL, or cmd:<command>", ref)
}

func parseIssueURL(u *url.URL) (provider, number, repo string, err error) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case strings.Contains(u.Host, "github.com") || strings.HasSuffix(u.Host, "github.com"):
		// owner/repo/issues/N
		if len(parts) >= 4 && parts[2] == "issues" {
			return "github", parts[3], parts[0] + "/" + parts[1], nil
		}
	case strings.Contains(u.Host, "gitlab"):
		// group/project/-/issues/N
		for i, p := range parts {
			if p == "issues" && i > 0 && i+1 < len(parts) {
				repo := strings.Join(parts[:i], "/")
				repo = strings.TrimSuffix(repo, "/-")
				return "gitlab", parts[i+1], repo, nil
			}
		}
	}
	return "", "", "", fmt.Errorf("cannot read an issue number from %q", u.String())
}

func runIssueJSON(command string, args []string, bodyField, source string) (Issue, error) {
	out, err := exec.Command(command, args...).Output()
	if err != nil {
		return Issue{}, commandError(command, err, out)
	}
	var payload map[string]any
	if err := json.Unmarshal(out, &payload); err != nil {
		return Issue{}, fmt.Errorf("%s returned unexpected JSON: %w", command, err)
	}
	body, _ := payload[bodyField].(string)
	title, _ := payload["title"].(string)
	if strings.TrimSpace(body) == "" {
		return Issue{}, fmt.Errorf("%s returned an empty issue body for %s", command, source)
	}
	return Issue{Source: source, Title: title, Body: body}, nil
}

func runIssueCommand(cmdline string) (Issue, error) {
	cmdline = strings.TrimSpace(cmdline)
	if cmdline == "" {
		return Issue{}, fmt.Errorf("cmd: needs a shell command")
	}
	out, err := exec.Command("sh", "-c", cmdline).Output()
	if err != nil {
		return Issue{}, commandError("issue command", err, out)
	}
	body := strings.TrimSpace(string(out))
	if body == "" {
		return Issue{}, fmt.Errorf("issue command printed nothing")
	}
	return Issue{Source: "cmd", Body: body + "\n"}, nil
}

func commandError(what string, err error, out []byte) error {
	if ee, ok := err.(*exec.ExitError); ok {
		msg := strings.TrimSpace(string(ee.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		return fmt.Errorf("%s failed: %s", what, firstLine(msg))
	}
	return fmt.Errorf("%s: %w", what, err)
}
