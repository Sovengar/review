package openapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func changeIDs(changes []string) map[string]bool {
	out := make(map[string]bool, len(changes))
	for _, c := range changes {
		out[c] = true
	}
	return out
}

func TestCompareClassifiesBreakingAndAdditive(t *testing.T) {
	got := Compare("openapi.yaml", readFixture(t, "v1.yaml"), readFixture(t, "v2.yaml"))
	if got.Err != "" {
		t.Fatalf("unexpected error: %s", got.Err)
	}
	if len(got.Breaking) == 0 {
		t.Fatalf("expected breaking changes, got %+v", got)
	}
	if len(got.NonBreaking) == 0 {
		t.Fatalf("expected non-breaking changes, got %+v", got)
	}
	var breakingIDs, nonBreakingIDs []string
	for _, c := range got.Breaking {
		if c.Kind != "breaking" {
			t.Fatalf("breaking entry with kind %q: %+v", c.Kind, c)
		}
		if c.Text == "" || c.ID == "" {
			t.Fatalf("breaking entry without text/id: %+v", c)
		}
		if strings.Contains(c.Text, "\x1b") {
			t.Fatalf("text must be plain, got escape codes: %q", c.Text)
		}
		breakingIDs = append(breakingIDs, c.ID)
	}
	for _, c := range got.NonBreaking {
		if c.Kind != "nonBreaking" {
			t.Fatalf("non-breaking entry with kind %q: %+v", c.Kind, c)
		}
		nonBreakingIDs = append(nonBreakingIDs, c.ID)
	}
	b := changeIDs(breakingIDs)
	if !b["api-path-removed"] && !b["api-removed"] && !strings.Contains(strings.Join(breakingIDs, " "), "removed") {
		t.Fatalf("removed path not reported as breaking: %v", breakingIDs)
	}
	if !b["request-property-became-required"] && !strings.Contains(strings.Join(breakingIDs, " "), "required") {
		t.Fatalf("newly required request property not reported as breaking: %v", breakingIDs)
	}
	n := changeIDs(nonBreakingIDs)
	if !n["api-path-added"] && !n["endpoint-added"] && !strings.Contains(strings.Join(nonBreakingIDs, " "), "added") {
		t.Fatalf("added path not reported as non-breaking: %v", nonBreakingIDs)
	}
}

func TestCompareBreakingEntriesCarryPointer(t *testing.T) {
	got := Compare("openapi.yaml", readFixture(t, "v1.yaml"), readFixture(t, "v2.yaml"))
	for _, c := range got.Breaking {
		if c.Path == "" {
			continue
		}
		if !strings.HasPrefix(c.Pointer, "/paths/") {
			t.Fatalf("pointer must name the changed element: %+v", c)
		}
		if c.Pointer != pointerFor(c.Path, c.Method) {
			t.Fatalf("pointer mismatch: %+v", c)
		}
	}
}

func TestCompareSortsDeterministically(t *testing.T) {
	a := Compare("openapi.yaml", readFixture(t, "v1.yaml"), readFixture(t, "v2.yaml"))
	b := Compare("openapi.yaml", readFixture(t, "v1.yaml"), readFixture(t, "v2.yaml"))
	if len(a.Breaking) != len(b.Breaking) || len(a.NonBreaking) != len(b.NonBreaking) {
		t.Fatalf("unstable counts: %d/%d vs %d/%d", len(a.Breaking), len(a.NonBreaking), len(b.Breaking), len(b.NonBreaking))
	}
	for i := range a.Breaking {
		if a.Breaking[i] != b.Breaking[i] {
			t.Fatalf("unstable breaking order at %d", i)
		}
	}
	for i := range a.NonBreaking {
		if a.NonBreaking[i] != b.NonBreaking[i] {
			t.Fatalf("unstable non-breaking order at %d", i)
		}
	}
}

func TestCompareAddedAndRemovedSpec(t *testing.T) {
	v1 := readFixture(t, "v1.yaml")
	added := Compare("openapi.yaml", nil, v1)
	if added.Err != "" || len(added.Breaking) != 0 || len(added.NonBreaking) != 1 {
		t.Fatalf("added spec: %+v", added)
	}
	removed := Compare("openapi.yaml", v1, nil)
	if removed.Err != "" || len(removed.Breaking) != 1 || len(removed.NonBreaking) != 0 {
		t.Fatalf("removed spec: %+v", removed)
	}
	if removed.Breaking[0].ID != "api-removed" {
		t.Fatalf("removed spec id: %+v", removed.Breaking[0])
	}
}

func TestCompareMalformedSpecReportsActionableError(t *testing.T) {
	bad := []byte("openapi: 3.0.3\npaths: [not-a-map]\n")
	got := Compare("openapi.yaml", readFixture(t, "v1.yaml"), bad)
	if got.Err == "" {
		t.Fatalf("expected an error for a malformed spec, got %+v", got)
	}
	if !strings.Contains(got.Err, "openapi.yaml") {
		t.Fatalf("error must name the file: %s", got.Err)
	}
}

func TestCompareUnchangedSpecIsQuiet(t *testing.T) {
	v1 := readFixture(t, "v1.yaml")
	got := Compare("openapi.yaml", v1, v1)
	if got.Err != "" || !got.Empty() {
		t.Fatalf("unchanged spec must be empty: %+v", got)
	}
}

func TestIsSpecPath(t *testing.T) {
	cases := map[string]bool{
		"openapi.yaml":                true,
		"api/openapi.json":            true,
		"docs/swagger-v2.yml":         true,
		"OpenAPI.yaml":                true,
		"api/swagger.json":            true,
		"api/routes.yaml":             false,
		"src/openapi.go":              false,
		"openapi.txt":                 false,
		"README.md":                   false,
		"internal/openapi/compare.go": false,
	}
	for path, want := range cases {
		if got := IsSpecPath(path); got != want {
			t.Errorf("IsSpecPath(%q)=%v want %v", path, got, want)
		}
	}
}

func TestSniff(t *testing.T) {
	if !Sniff(readFixture(t, "v1.yaml")) {
		t.Fatal("yaml spec not sniffed")
	}
	if !Sniff([]byte(`{"swagger":"2.0","paths":{}}`)) {
		t.Fatal("json spec not sniffed")
	}
	if Sniff([]byte("just: a config\npaths: {}\n")) {
		t.Fatal("plain yaml sniffed as a spec")
	}
	if Sniff([]byte("not: [valid")) {
		t.Fatal("malformed yaml sniffed as a spec")
	}
	if Sniff(nil) {
		t.Fatal("empty data sniffed as a spec")
	}
	big := make([]byte, MaxSniffBytes+1)
	if Sniff(big) {
		t.Fatal("oversized data must not be sniffed")
	}
}
