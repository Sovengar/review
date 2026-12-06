// Package rpc is a thin JSONL framing layer over review use-cases. It reuses
// the same wire records as the CLI and never touches store or git directly.
package rpc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"

	"reviewcli.dev/review/internal/review"
	"reviewcli.dev/review/internal/wire"
)

type Request struct {
	V               int            `json:"v"`
	Type            string         `json:"type"`
	ID              string         `json:"id,omitempty"`
	Session         string         `json:"session,omitempty"`
	Scope           string         `json:"scope,omitempty"`
	Kind            string         `json:"kind,omitempty"`
	Ref             string         `json:"ref,omitempty"`
	Path            string         `json:"path,omitempty"`
	Side            string         `json:"side,omitempty"`
	Start           int            `json:"startLine,omitempty"`
	End             int            `json:"endLine,omitempty"`
	Body            string         `json:"body,omitempty"`
	State           string         `json:"state,omitempty"`
	Comment         string         `json:"commentId,omitempty"`
	ContextBefore   string         `json:"contextBefore,omitempty"`
	SelectedText    string         `json:"selectedText,omitempty"`
	ContextAfter    string         `json:"contextAfter,omitempty"`
	HunkFingerprint string         `json:"hunkFingerprint,omitempty"`
	From            string         `json:"from,omitempty"`
	To              string         `json:"to,omitempty"`
	Decision        string         `json:"decision,omitempty"`
	Summary         string         `json:"summary,omitempty"`
	Severity        map[string]int `json:"severity,omitempty"`
}

type Server struct {
	Service *review.Service
	Session string
}

func NewServer(svc *review.Service, session string) *Server {
	return &Server{Service: svc, Session: session}
}

func (s *Server) service(session string) (*review.Service, error) {
	if session == "" || session == s.Session {
		return s.Service, nil
	}
	s.Session = session
	svc, err := review.New(s.Service.Repo, session)
	if err != nil {
		return nil, err
	}
	s.Service = svc
	return svc, nil
}

// Serve reads one JSON request per line and writes one JSON record per line.
func Serve(in io.Reader, out io.Writer, svc *review.Service, session string) error {
	s := NewServer(svc, session)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	w := bufio.NewWriter(out)
	defer w.Flush()
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			if err := write(w, wire.Error{Code: "bad_request", Message: "invalid json", Detail: err.Error()}); err != nil {
				return err
			}
			continue
		}
		rec, err := s.handle(req)
		if err != nil {
			rec = wire.Error{Code: "error", Message: err.Error()}
		}
		if err := write(w, rec); err != nil {
			return err
		}
	}
	return sc.Err()
}

func write(w io.Writer, rec wire.Record) error {
	b, err := wire.Encode(rec)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(b, '\n')); err != nil {
		return err
	}
	if f, ok := w.(*bufio.Writer); ok {
		return f.Flush()
	}
	return nil
}

func (s *Server) handle(req Request) (wire.Record, error) {
	if req.V != 0 && req.V != wire.Version {
		return nil, fmt.Errorf("unsupported request version %d", req.V)
	}
	svc, err := s.service(req.Session)
	if err != nil {
		return nil, err
	}
	switch req.Type {
	case "ping":
		return wire.Ack{OK: true, Message: "pong"}, nil
	case "snapshot":
		return svc.Snapshots.Capture(req.Kind)
	case "scope":
		if req.Scope == "" {
			req.Scope = "turn"
		}
		return svc.OpenScope(req.Scope)
	case "tree":
		return svc.ListTree(req.Ref)
	case "file":
		return svc.OpenFile(req.Ref, req.Path, req.Side)
	case "comment_add":
		return svc.AddComment(review.CommentInput{
			ID: req.Comment, Session: req.Session, Path: req.Path, Side: req.Side,
			StartLine: req.Start, EndLine: req.End, SnapshotRef: req.Ref,
			HunkFingerprint: req.HunkFingerprint, ContextBefore: req.ContextBefore,
			SelectedText: req.SelectedText, ContextAfter: req.ContextAfter, Body: req.Body,
		})
	case "comment_list":
		comments, err := svc.ListComments(req.Ref)
		if err != nil {
			return nil, err
		}
		return wire.Ack{OK: true, Message: fmt.Sprintf("%d comments", len(comments)), Comments: comments}, nil
	case "comment_update":
		return svc.UpdateComment(req.Comment, req.Body, req.State)
	case "comment_delete":
		if err := svc.DeleteComment(req.Comment); err != nil {
			return nil, err
		}
		return wire.Ack{OK: true, Message: "comment deleted"}, nil
	case "verdict_record":
		if req.Scope == "" {
			req.Scope = "turn"
		}
		return svc.RecordVerdict(review.VerdictInput{
			Session: req.Session, Scope: req.Scope,
			Refs:     wire.Refs{From: req.From, To: req.To},
			Decision: req.Decision, Summary: req.Summary, Severity: req.Severity,
		})
	case "verdict_get":
		return svc.LatestVerdict()
	case "verdict_list":
		verdicts, err := svc.ListVerdicts()
		if err != nil {
			return nil, err
		}
		return wire.Ack{OK: true, Message: fmt.Sprintf("%d verdicts", len(verdicts)), Verdicts: verdicts}, nil
	case "bundle_build":
		if req.Scope == "" {
			req.Scope = "turn"
		}
		return svc.BuildBundle(req.Scope)
	case "clean":
		refs, temp, err := svc.Clean()
		if err != nil {
			return nil, err
		}
		return wire.Ack{OK: true, Message: fmt.Sprintf("removed %d refs and %d temp indexes", refs, temp)}, nil
	default:
		return nil, fmt.Errorf("unknown request type %q", req.Type)
	}
}
