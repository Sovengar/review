// Package openapi detects OpenAPI/Swagger specs in a reviewed change and
// compares two versions of one spec to classify contract changes.
//
// It is the only package that imports the oasdiff engine: every other package
// sees the result as wire records, so the TUI stays a projection.
package openapi

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oasdiff/oasdiff/checker"
	"github.com/oasdiff/oasdiff/diff"
	"github.com/oasdiff/oasdiff/load"
	"go.yaml.in/yaml/v3"

	"reviewcli.dev/review/internal/wire"
)

const (
	// MaxSpecBytes bounds a spec the differ will parse. Above it the file is
	// reported as an error instead of stalling the review.
	MaxSpecBytes = 4 << 20
	// MaxSniffBytes bounds the content sniff. Only small yaml/json files are
	// worth reading just to guess whether they hold a spec.
	MaxSniffBytes = 1 << 20
)

var specExtensions = map[string]bool{".yaml": true, ".yml": true, ".json": true}

// IsSpecPath reports whether the file name is a well-known OpenAPI/Swagger
// name: an openapi* or swagger* stem with a yaml, yml or json extension.
func IsSpecPath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	ext := filepath.Ext(base)
	if !specExtensions[ext] {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	return strings.Contains(stem, "openapi") || strings.Contains(stem, "swagger")
}

// Sniff reports whether data looks like an OpenAPI/Swagger document: a
// top-level openapi or swagger version key. It parses yaml and json alike and
// never fails loudly; unparsable input is simply not a spec.
func Sniff(data []byte) bool {
	if len(data) == 0 || len(data) > MaxSniffBytes {
		return false
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil || doc == nil {
		return false
	}
	if _, ok := doc["openapi"]; ok {
		return true
	}
	if _, ok := doc["swagger"]; ok {
		return true
	}
	return false
}

// Compare classifies the contract changes between two versions of one spec.
// An empty side means the spec was added or removed. A parse or diff failure
// lands in Contract.Err so the caller keeps reviewing everything else.
func Compare(path string, oldData, newData []byte) wire.APIContract {
	c := wire.APIContract{
		Path:        path,
		Breaking:    []wire.APIChange{},
		NonBreaking: []wire.APIChange{},
	}
	switch {
	case len(oldData) == 0 && len(newData) == 0:
		return c
	case len(oldData) == 0:
		c.NonBreaking = append(c.NonBreaking, wire.APIChange{
			Kind:    wire.APIKindNonBreaking,
			ID:      "api-added",
			Text:    "API specification added",
			Path:    path,
			Pointer: "/",
		})
		return c
	case len(newData) == 0:
		c.Breaking = append(c.Breaking, wire.APIChange{
			Kind:    wire.APIKindBreaking,
			ID:      "api-removed",
			Text:    "API specification removed",
			Path:    path,
			Pointer: "/",
		})
		return c
	}
	if len(oldData) > MaxSpecBytes || len(newData) > MaxSpecBytes {
		c.Err = fmt.Sprintf("%s exceeds %d bytes; API contract not compared", path, MaxSpecBytes)
		return c
	}
	oldInfo, err := load.NewSpecInfoFromData(newLoader(), oldData, path)
	if err != nil {
		c.Err = fmt.Sprintf("cannot parse %s at the old ref: %v", path, err)
		return c
	}
	newInfo, err := load.NewSpecInfoFromData(newLoader(), newData, path)
	if err != nil {
		c.Err = fmt.Sprintf("cannot parse %s at the new ref: %v", path, err)
		return c
	}
	report, sources, err := diff.GetWithOperationsSourcesMap(diff.NewConfig(), oldInfo, newInfo)
	if err != nil {
		c.Err = fmt.Sprintf("cannot compare %s: %v", path, err)
		return c
	}
	cfg := checker.NewConfig(checker.GetAllChecks())
	localize := checker.NewDefaultLocalizer()
	for _, change := range checker.CheckBackwardCompatibilityUntilLevel(cfg, report, sources, checker.INFO) {
		// oasdiff bolds spec identifiers in its messages; wire text is plain
		// so JSON output and the markdown handoff stay free of escape codes.
		entry := wire.APIChange{
			ID:     change.GetId(),
			Text:   ansi.Strip(change.GetText(localize)),
			Path:   change.GetPath(),
			Method: strings.ToLower(change.GetOperation()),
		}
		entry.Pointer = pointerFor(entry.Path, entry.Method)
		if change.IsBreaking() {
			entry.Kind = wire.APIKindBreaking
			c.Breaking = append(c.Breaking, entry)
			continue
		}
		entry.Kind = wire.APIKindNonBreaking
		c.NonBreaking = append(c.NonBreaking, entry)
	}
	sortChanges(c.Breaking)
	sortChanges(c.NonBreaking)
	return c
}

func newLoader() *openapi3.Loader {
	l := openapi3.NewLoader()
	l.IsExternalRefsAllowed = false
	return l
}

// pointerFor names the changed element the way a JSON pointer would, so a
// message can point at /paths/~1pets/get rather than a sentence.
func pointerFor(path, method string) string {
	if path == "" {
		return ""
	}
	out := "/paths/" + escapePointer(path)
	if method != "" {
		out += "/" + method
	}
	return out
}

func escapePointer(s string) string {
	s = strings.ReplaceAll(s, "~", "~0")
	return strings.ReplaceAll(s, "/", "~1")
}

func sortChanges(changes []wire.APIChange) {
	sort.SliceStable(changes, func(i, j int) bool {
		a, b := changes[i], changes[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		if a.Pointer != b.Pointer {
			return a.Pointer < b.Pointer
		}
		return a.Text < b.Text
	})
}
