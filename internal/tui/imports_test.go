package tui

import (
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func TestTUIImportsNoGitStoreOrSnapshot(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		"reviewcli.dev/review/internal/gitx",
		"reviewcli.dev/review/internal/store",
		"reviewcli.dev/review/internal/snapshot",
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if path == bad {
					t.Fatalf("%s imports forbidden package %s", e.Name(), bad)
				}
			}
		}
	}
}
