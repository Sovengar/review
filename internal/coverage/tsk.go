package coverage

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// Task is the read-only view of a tsk task used as the requirement source.
type Task struct {
	ID          string
	Title       string
	Description string
	Project     string
}

// LoadTask reads a task through `tsk show <id>` (JSON on stdout). The tsk
// database is never opened or modified by this program.
func LoadTask(id string) (Task, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, fmt.Errorf("empty task id")
	}
	if _, err := exec.LookPath("tsk"); err != nil {
		return Task{}, fmt.Errorf("tsk not found in PATH; pass the task text with --text-file instead")
	}
	out, err := exec.Command("tsk", "show", id).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			msg := strings.TrimSpace(string(ee.Stderr))
			if msg == "" {
				msg = strings.TrimSpace(string(out))
			}
			return Task{}, fmt.Errorf("unknown task id %q: %s", id, firstLine(msg))
		}
		return Task{}, fmt.Errorf("read task %q: %w", id, err)
	}
	var payload struct {
		Task struct {
			ID          any    `json:"id"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Project     string `json:"project"`
		} `json:"task"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return Task{}, fmt.Errorf("task %q: tsk show returned unexpected JSON: %w", id, err)
	}
	return Task{
		ID:          fmt.Sprint(payload.Task.ID),
		Title:       payload.Task.Title,
		Description: payload.Task.Description,
		Project:     payload.Task.Project,
	}, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
