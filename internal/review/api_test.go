package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reviewcli.dev/review/internal/snapshot"
	"reviewcli.dev/review/internal/wire"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "openapi", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func write(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpenScopeReportsAPIBreakingChanges(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "api/openapi.yaml", fixture(t, "v1.yaml"))
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "spec v1")
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "api/openapi.yaml", fixture(t, "v2.yaml"))
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.APIContracts) != 1 {
		t.Fatalf("contracts=%+v files=%+v", view.APIContracts, view.Files)
	}
	c := view.APIContracts[0]
	if c.Path != "api/openapi.yaml" || c.Err != "" {
		t.Fatalf("contract=%+v", c)
	}
	var breaking []string
	for _, ch := range c.Breaking {
		if ch.Kind != wire.APIKindBreaking || ch.Text == "" {
			t.Fatalf("bad breaking entry: %+v", ch)
		}
		breaking = append(breaking, ch.ID+" "+ch.Pointer)
	}
	joined := strings.Join(breaking, "\n")
	if !strings.Contains(joined, "api-path-removed") {
		t.Fatalf("removed path not reported: %s", joined)
	}
	if !strings.Contains(joined, "request-property-became-required") {
		t.Fatalf("newly required property not reported: %s", joined)
	}
	if len(c.NonBreaking) == 0 {
		t.Fatalf("additive changes missing: %+v", c)
	}

	// The same ref pair is memoised: a second open returns the same result.
	again, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.APIContracts) != 1 || len(again.APIContracts[0].Breaking) != len(c.Breaking) {
		t.Fatalf("cache changed the answer: %+v", again.APIContracts)
	}
}

func TestOpenScopeWithoutSpecKeepsTheFieldEmpty(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if view.APIContracts != nil {
		t.Fatalf("no spec must mean no contracts: %+v", view.APIContracts)
	}
}

func TestOpenScopeDetectsSpecByContent(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "contracts/service.yaml", fixture(t, "v1.yaml"))
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.APIContracts) != 1 || view.APIContracts[0].Path != "contracts/service.yaml" {
		t.Fatalf("content sniff failed: %+v", view.APIContracts)
	}
	if len(view.APIContracts[0].Breaking) != 0 || len(view.APIContracts[0].NonBreaking) != 1 {
		t.Fatalf("added spec must be non-breaking: %+v", view.APIContracts[0])
	}
}

func TestOpenScopeReportsMalformedSpecWithoutFailingReview(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "api/openapi.yaml", fixture(t, "v1.yaml"))
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "spec v1")
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "api/openapi.yaml", []byte("openapi: 3.0.3\npaths: [oops\n"))
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\nthree\n"), 0o644)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	view, err := s.OpenScope(snapshot.ScopeTurn)
	if err != nil {
		t.Fatalf("a bad spec must not fail the review: %v", err)
	}
	if len(view.APIContracts) != 1 || view.APIContracts[0].Err == "" {
		t.Fatalf("malformed spec must carry one actionable error: %+v", view.APIContracts)
	}
	if !strings.Contains(view.APIContracts[0].Err, "api/openapi.yaml") {
		t.Fatalf("error must name the file: %s", view.APIContracts[0].Err)
	}
	if len(view.Files) != 2 {
		t.Fatalf("the rest of the review must keep working: %+v", view.Files)
	}
}

func TestAPIContractsReportIsHeadless(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "api/openapi.yaml", fixture(t, "v1.yaml"))
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "spec v1")
	s := service(t, dir)
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "api/openapi.yaml", fixture(t, "v2.yaml"))
	if _, err := s.Snapshots.CaptureTurn(); err != nil {
		t.Fatal(err)
	}
	report, err := s.APIContracts(snapshot.ScopeTurn)
	if err != nil {
		t.Fatal(err)
	}
	if report.Scope != snapshot.ScopeTurn || report.Refs.To == "" {
		t.Fatalf("report=%+v", report)
	}
	if len(report.Contracts) != 1 || len(report.Contracts[0].Breaking) == 0 {
		t.Fatalf("report=%+v", report)
	}
}

func TestAPIContractsWithoutSpecReturnsEmptyList(t *testing.T) {
	dir := newRepo(t)
	s := service(t, dir)
	report, err := s.APIContracts(snapshot.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if report.Contracts == nil || len(report.Contracts) != 0 {
		t.Fatalf("want an empty list, got %+v", report.Contracts)
	}
}
