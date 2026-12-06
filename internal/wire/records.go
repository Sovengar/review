// Package wire defines the machine-readable records shared by the CLI, the
// JSONL RPC transport and the TUI. It deliberately imports nothing else from
// this module: every other package may depend on wire, never the reverse.
package wire

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const Version = 1

// Record is implemented by every payload record.
type Record interface {
	RecordType() string
}

// Envelope is the common prefix of every record.
type Envelope struct {
	V    int    `json:"v"`
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	TS   string `json:"ts,omitempty"`
}

// Snapshot describes an immutable snapshot commit.
type Snapshot struct {
	Envelope
	Session string `json:"session"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	Commit  string `json:"commit"`
	Tree    string `json:"tree"`
	Skipped bool   `json:"skipped"`
}

func (Snapshot) RecordType() string { return "snapshot" }

// Refs are two immutable commit-ish values. They are never "the worktree".
type Refs struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Commit is one repository history entry shown by the cockpit commit picker.
type Commit struct {
	Hash    string `json:"hash"`
	Short   string `json:"short"`
	Time    int64  `json:"time"`
	Subject string `json:"subject"`
}

func (Commit) RecordType() string { return "commit" }

type DiffLine struct {
	Kind    string `json:"kind"`
	OldLine int    `json:"oldLine,omitempty"`
	NewLine int    `json:"newLine,omitempty"`
	Text    string `json:"text"`
}

type Hunk struct {
	ID          string     `json:"id"`
	Header      string     `json:"header"`
	OldStart    int        `json:"oldStart"`
	NewStart    int        `json:"newStart"`
	Lines       []DiffLine `json:"lines"`
	Fingerprint string     `json:"fingerprint"`
}

type FileDiff struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Binary    bool   `json:"binary"`
	TooLarge  bool   `json:"tooLarge"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Hunks     []Hunk `json:"hunks"`
}

type View struct {
	Envelope
	Scope        string          `json:"scope"`
	Session      string          `json:"session"`
	Refs         Refs            `json:"refs"`
	Files        []FileDiff      `json:"files"`
	Comments     []Comment       `json:"comments"`
	Capabilities map[string]bool `json:"capabilities"`
	// APIContracts is appended so older decoders keep working. It stays nil
	// when the diff carries no OpenAPI/Swagger spec.
	APIContracts []APIContract `json:"apiContracts,omitempty"`
}

func (View) RecordType() string { return "view" }

const (
	APIKindBreaking    = "breaking"
	APIKindNonBreaking = "nonBreaking"
)

// APIChange is one contract change reported by the API differ.
type APIChange struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Text    string `json:"text"`
	Path    string `json:"path,omitempty"`
	Method  string `json:"method,omitempty"`
	Pointer string `json:"pointer,omitempty"`
}

// APIContract is the contract diff of one spec file in the reviewed change.
// Err is set when the pair could not be compared; the rest of the review keeps
// working and the message is actionable on its own.
type APIContract struct {
	Path        string      `json:"path"`
	Breaking    []APIChange `json:"breaking"`
	NonBreaking []APIChange `json:"nonBreaking"`
	Err         string      `json:"err,omitempty"`
}

func (c APIContract) Empty() bool {
	return len(c.Breaking) == 0 && len(c.NonBreaking) == 0 && c.Err == ""
}

// APIReport is the headless answer of `review api`.
type APIReport struct {
	Envelope
	Scope     string        `json:"scope"`
	Refs      Refs          `json:"refs"`
	Contracts []APIContract `json:"contracts"`
}

func (APIReport) RecordType() string { return "api" }

type FileLine struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

type File struct {
	Envelope
	Path     string     `json:"path"`
	Ref      string     `json:"ref"`
	Side     string     `json:"side"`
	Binary   bool       `json:"binary"`
	TooLarge bool       `json:"tooLarge"`
	Language string     `json:"language"`
	Lines    []FileLine `json:"lines"`
}

func (File) RecordType() string { return "file" }

type TreeEntry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}

type Tree struct {
	Envelope
	Ref     string      `json:"ref"`
	Entries []TreeEntry `json:"entries"`
}

func (Tree) RecordType() string { return "tree" }

const (
	StatePending  = "pending"
	StateSent     = "sent"
	StateResolved = "resolved"
	StateStale    = "stale"

	SideNew = "new"
	SideOld = "old"

	ScopeLine = "line"
	ScopeHunk = "hunk"
	ScopeFile = "file"

	AuthorUser  = "user"
	AuthorAgent = "agent"
)

type Comment struct {
	Envelope
	ID              string `json:"id"`
	Session         string `json:"session"`
	Path            string `json:"path"`
	Side            string `json:"side"`
	Scope           string `json:"scope,omitempty"`
	StartLine       int    `json:"startLine"`
	EndLine         int    `json:"endLine"`
	SnapshotRef     string `json:"snapshotRef"`
	HunkFingerprint string `json:"hunkFingerprint"`
	ContextBefore   string `json:"contextBefore"`
	SelectedText    string `json:"selectedText"`
	ContextAfter    string `json:"contextAfter"`
	Body            string `json:"body"`
	Author          string `json:"author,omitempty"`
	ParentID        string `json:"parentId,omitempty"`
	State           string `json:"state"`
	CreatedAt       string `json:"createdAt"`
}

func (Comment) RecordType() string { return "comment" }

type Bundle struct {
	Envelope
	BundleID string    `json:"bundleId"`
	Scope    string    `json:"scope"`
	Refs     Refs      `json:"refs"`
	Markdown string    `json:"markdown"`
	Comments []Comment `json:"comments"`
}

func (Bundle) RecordType() string { return "bundle" }

const (
	ActionSend   = "send"
	ActionCancel = "cancel"

	DeliverySend     = "send"
	DeliverySteer    = "steer"
	DeliveryFollowUp = "followUp"
)

type Handoff struct {
	Envelope
	Action   string    `json:"action"`
	Delivery string    `json:"delivery"`
	BundleID string    `json:"bundleId"`
	Markdown string    `json:"markdown"`
	Comments []Comment `json:"comments"`
}

func (Handoff) RecordType() string { return "handoff" }

const (
	// VerdictPass and VerdictFix mirror the swe-pipeline gate vocabulary, so a
	// recorded verdict feeds record-review without translation.
	VerdictPass = "pass"
	VerdictFix  = "fix"
)

// Verdict is one agent-led review conclusion: the decision the agent reached,
// the severity counts of its findings and the refs it judged. The agent-led
// review type records it; the human adjudicates it in the cockpit.
type Verdict struct {
	Envelope
	Session  string         `json:"session"`
	Scope    string         `json:"scope"`
	Refs     Refs           `json:"refs"`
	Decision string         `json:"decision"`
	Summary  string         `json:"summary,omitempty"`
	Severity map[string]int `json:"severity,omitempty"`
	Author   string         `json:"author,omitempty"`
}

func (Verdict) RecordType() string { return "verdict" }

type Error struct {
	Envelope
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (Error) RecordType() string { return "error" }

type Ack struct {
	Envelope
	OK        bool       `json:"ok"`
	Message   string     `json:"message,omitempty"`
	Comments  []Comment  `json:"comments,omitempty"`
	Verdicts  []Verdict  `json:"verdicts,omitempty"`
	Snapshots []Snapshot `json:"snapshots,omitempty"`
}

func (Ack) RecordType() string { return "ack" }

// NewID returns a short opaque identifier suitable for envelopes and comments.
func NewID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Encode flattens a record into one JSON object carrying the envelope fields.
func Encode(rec Record) ([]byte, error) {
	raw, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if raw, ok := fields["v"]; !ok || string(raw) == "0" || string(raw) == "null" {
		fields["v"] = json.RawMessage("1")
	}
	if raw, ok := fields["type"]; !ok || string(raw) == `""` || string(raw) == "null" {
		fields["type"] = json.RawMessage(fmt.Sprintf("%q", rec.RecordType()))
	}
	if raw, ok := fields["id"]; !ok || string(raw) == `""` || string(raw) == "null" {
		fields["id"] = json.RawMessage(fmt.Sprintf("%q", NewID()))
	}
	if raw, ok := fields["ts"]; !ok || string(raw) == `""` || string(raw) == "null" {
		fields["ts"] = json.RawMessage(fmt.Sprintf("%q", time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return json.Marshal(fields)
}

// Message is a decoded record with its raw fields retained so unknown fields
// survive a decode/re-encode round trip.
type Message struct {
	Envelope
	Raw   map[string]json.RawMessage
	Extra map[string]json.RawMessage
}

var envelopeKeys = map[string]bool{"v": true, "type": true, "id": true, "ts": true}

func Decode(line []byte) (Message, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return Message{}, fmt.Errorf("invalid json: %w", err)
	}
	var env Envelope
	if err := json.Unmarshal(line, &env); err != nil {
		return Message{}, fmt.Errorf("invalid envelope: %w", err)
	}
	if env.V == 0 {
		return Message{}, errors.New("missing record version")
	}
	if env.V != Version {
		return Message{}, fmt.Errorf("unsupported record version %d", env.V)
	}
	if env.Type == "" {
		return Message{}, errors.New("missing record type")
	}
	extra := make(map[string]json.RawMessage)
	for k, v := range raw {
		if !envelopeKeys[k] {
			extra[k] = v
		}
	}
	return Message{Envelope: env, Raw: raw, Extra: extra}, nil
}

// As unmarshals the message payload into out.
func (m Message) As(out any) error {
	raw, err := json.Marshal(m.Raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// Marshal re-encodes the message, preserving fields it did not understand.
func (m Message) Marshal() ([]byte, error) {
	fields := make(map[string]json.RawMessage, len(m.Raw))
	for k, v := range m.Raw {
		fields[k] = v
	}
	return json.Marshal(fields)
}
