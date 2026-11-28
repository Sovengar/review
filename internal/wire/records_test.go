package wire

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEncodeCarriesEnvelopeAndPayload(t *testing.T) {
	rec := Snapshot{Session: "s1", Label: "t000001", Kind: "turn", Ref: "refs/review/s1/t000001", Commit: "abc", Tree: "def"}
	b, err := Encode(rec)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["v"].(float64) != 1 || got["type"] != "snapshot" {
		t.Fatalf("bad envelope: %v", got)
	}
	if got["label"] != "t000001" || got["session"] != "s1" {
		t.Fatalf("payload missing: %v", got)
	}
	if got["id"] == "" || got["ts"] == "" {
		t.Fatalf("id/ts missing: %v", got)
	}
}

func TestDecodePreservesUnknownFields(t *testing.T) {
	in := []byte(`{"v":1,"type":"comment","id":"x","ts":"now","future":42,"body":"hello"}`)
	m, err := Decode(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(m.Extra["future"]) != "42" {
		t.Fatalf("unknown field dropped: %v", m.Extra)
	}
	out, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["future"].(float64) != 42 || got["body"] != "hello" {
		t.Fatalf("field lost in round trip: %v", got)
	}
}

func TestDecodeRejectsBadVersion(t *testing.T) {
	if _, err := Decode([]byte(`{"v":2,"type":"comment"}`)); err == nil {
		t.Fatal("expected version error")
	}
}

func TestDecodeAsTypedRecord(t *testing.T) {
	b, err := Encode(File{Path: "a.go", Ref: "HEAD", Lines: []FileLine{{N: 1, Text: "package a"}}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	var f File
	if err := m.As(&f); err != nil {
		t.Fatal(err)
	}
	if f.Path != "a.go" || len(f.Lines) != 1 || f.Lines[0].Text != "package a" {
		t.Fatalf("bad decoded file: %+v", f)
	}
}

func TestAPIContractRoundTripsAndEmptyViewOmits(t *testing.T) {
	view := View{Scope: "turn", Refs: Refs{From: "a", To: "b"}}
	raw, err := Encode(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "apiContracts") {
		t.Fatalf("empty contracts must be omitted: %s", raw)
	}
	view.APIContracts = []APIContract{{
		Path:        "api/openapi.yaml",
		Breaking:    []APIChange{{Kind: APIKindBreaking, ID: "api-path-removed", Text: "removed", Path: "/pets", Method: "get", Pointer: "/paths/~1pets/get"}},
		NonBreaking: []APIChange{},
	}}
	raw, err = Encode(view)
	if err != nil {
		t.Fatal(err)
	}
	var got View
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.APIContracts) != 1 || got.APIContracts[0].Path != "api/openapi.yaml" {
		t.Fatalf("contract lost: %+v", got.APIContracts)
	}
	if got.APIContracts[0].Breaking[0].Pointer != "/paths/~1pets/get" {
		t.Fatalf("pointer lost: %+v", got.APIContracts[0].Breaking[0])
	}
}

func TestAPIReportEnvelope(t *testing.T) {
	raw, err := Encode(APIReport{Scope: "turn", Refs: Refs{From: "a", To: "b"}, Contracts: []APIContract{}})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "api" || got["scope"] != "turn" {
		t.Fatalf("bad api report: %v", got)
	}
	if _, ok := got["contracts"].([]any); !ok {
		t.Fatalf("contracts must be a list, got %v", got["contracts"])
	}
}
