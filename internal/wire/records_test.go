package wire

import (
	"encoding/json"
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
