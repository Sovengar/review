package cli

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestVersionIsMachineReadable(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run([]string{"version"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errb.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout not json: %q: %v", out.String(), err)
	}
	if got["type"] != "ack" || got["ok"] != true || got["message"] != Version {
		t.Fatalf("unexpected version record: %v", got)
	}
}

func TestUnknownCommandIsUsageErrorWithJSON(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run([]string{"nope"}, &out, &errb)
	if code != 2 {
		t.Fatalf("exit=%d want 2", code)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout not json: %q: %v", out.String(), err)
	}
	if got["type"] != "error" || got["code"] != "usage" {
		t.Fatalf("unexpected error record: %v", got)
	}
	if errb.Len() == 0 {
		t.Fatal("expected a diagnostic on stderr")
	}
}

func TestMissingCommandIsUsageError(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run(nil, &out, &errb); code != 2 {
		t.Fatalf("exit=%d want 2", code)
	}
}
