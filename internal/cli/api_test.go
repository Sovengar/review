package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const specV1 = `openapi: 3.0.3
info:
  title: Pets
  version: 1.0.0
paths:
  /pets:
    get:
      operationId: listPets
      responses:
        '200':
          description: ok
`

const specV2 = `openapi: 3.0.3
info:
  title: Pets
  version: 2.0.0
paths:
  /owners:
    get:
      operationId: listOwners
      responses:
        '200':
          description: ok
`

func apiRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(dir, "api"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "api", "openapi.yaml"), []byte(specV1), 0o644); err != nil {
		t.Fatal(err)
	}
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "spec v1")
	return dir
}

func TestAPICommandPrintsBreakingReportAndExitsZero(t *testing.T) {
	dir := apiRepo(t)
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot: %d %s", code, errb.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "api", "openapi.yaml"), []byte(specV2), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Run([]string{"snapshot", "--session", "s"}, &out, &errb); code != 0 {
		t.Fatalf("snapshot: %d %s", code, errb.String())
	}

	out.Reset()
	code := Run([]string{"api", "--session", "s", "--scope", "turn"}, &out, &errb)
	if code != 0 {
		t.Fatalf("breaking changes must not change the exit code: %d %s", code, errb.String())
	}
	doc := decodeOneJSON(t, out.Bytes())
	if doc["type"] != "api" || doc["scope"] != "turn" {
		t.Fatalf("bad report: %v", doc)
	}
	contracts, ok := doc["contracts"].([]any)
	if !ok || len(contracts) != 1 {
		t.Fatalf("contracts=%v", doc["contracts"])
	}
	contract := contracts[0].(map[string]any)
	if contract["path"] != "api/openapi.yaml" {
		t.Fatalf("contract=%v", contract)
	}
	breaking, _ := contract["breaking"].([]any)
	if len(breaking) == 0 {
		t.Fatalf("removed path must be breaking: %v", contract)
	}
	found := false
	for _, raw := range breaking {
		entry := raw.(map[string]any)
		id, _ := entry["id"].(string)
		if strings.HasPrefix(id, "api-path-removed") && entry["pointer"] == "/paths/~1pets/get" {
			found = true
		}
	}
	if !found {
		t.Fatalf("api-path-removed with pointer missing: %v", breaking)
	}
	nonBreaking, _ := contract["nonBreaking"].([]any)
	if len(nonBreaking) == 0 {
		t.Fatalf("added path must be non-breaking: %v", contract)
	}
}

func TestAPICommandWithoutSpecReturnsEmptyList(t *testing.T) {
	dir := t.TempDir()
	execGit(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	execGit(t, dir, "add", ".")
	execGit(t, dir, "commit", "-q", "-m", "init")
	t.Chdir(dir)

	var out, errb bytes.Buffer
	if code := Run([]string{"api", "--scope", "workingtree"}, &out, &errb); code != 0 {
		t.Fatalf("api: %d %s", code, errb.String())
	}
	doc := decodeOneJSON(t, out.Bytes())
	contracts, ok := doc["contracts"].([]any)
	if !ok || len(contracts) != 0 {
		t.Fatalf("no spec must mean an empty list: %v", doc["contracts"])
	}
}
