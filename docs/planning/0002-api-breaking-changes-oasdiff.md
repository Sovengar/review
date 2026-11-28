# 0002 — API breaking-change detection with oasdiff

Status: accepted
Task: #141

## Goal

Show whether a reviewed change breaks the public API contract. Review already
shows a diff; a contract break must be visible before merge.

## Decisions

- **Library, not CLI.** `github.com/oasdiff/oasdiff` v1.37.0 is pinned in
  `go.mod`; `diff` + `checker` + `load` run in-process. No install step, no
  subprocess, and tests drive real specs.
- **Signal, not gate.** The exit code never changes. A gate flag is out of
  scope; it needs a policy decision (which levels block, whether a baseline
  file is allowed) that this task does not settle.
- **wire stays the contract.** The result travels in `wire.View` as an appended
  optional field (`apiContracts`), so the TUI remains a pure projection.
- **Separate package.** All oasdiff imports live in `internal/openapi`; `wire`
  still imports nothing internal and the TUI still never imports gitx, store or
  snapshot.
- **Per-ref-pair cache in memory.** `review.Service` memoises contract results
  by `from|to|path` for the lifetime of the process. Results are deterministic
  for a ref pair, which is what repeated `OpenScope` calls in one process hit.
  A disk cache is deliberately not added: it needs invalidation rules the ref
  graph already provides cheaply.

## Design

```
wire.APIChange     {kind, id, text, path, method, pointer}
wire.APIContract   {path, breaking[], nonBreaking[], err}
wire.View          + APIContracts []APIContract `json:"apiContracts,omitempty"`
wire.APIReport     {scope, refs, contracts[]}   (headless `review api`)
```

`internal/openapi`:

- `IsSpecPath(path string) bool` — filename rule: `openapi*` / `swagger*` with
  `.yaml`, `.yml`, `.json`.
- `Sniff(data []byte) bool` — content rule: parses the top level and requires
  `openapi` or `swagger` plus `paths`; bounded to 1 MiB.
- `Compare(path string, oldData, newData []byte) wire.APIContract` — oasdiff
  `diff.GetWithOperationsSourcesMap` then
  `checker.CheckBackwardCompatibilityUntilLevel(..., checker.INFO)` so additive
  (INFO) changes are reported too. `IsBreaking()` splits the two lists, output
  is sorted for determinism.
- Added spec (no old side) → single non-breaking entry; removed spec → single
  breaking entry; parse failure → `Err`, never an error return that aborts the
  review.

`internal/review`:

- `apiContracts(files []wire.FileDiff, refs wire.Refs) []wire.APIContract`
  discovers specs from the diff (name rule first, content sniff for
  added/modified yaml/json under 1 MiB), reads each side from its immutable
  ref, and fills the cache.
- `OpenScope` sets `View.APIContracts`; no specs means the field stays nil and
  the output is byte-identical to today.

`internal/bundle`: `Build` takes the contracts and emits a `## API contract`
section only when at least one contract was detected.

`internal/tui`: explorer badge (`[api!N]` breaking, `[api+N]` additive) per
affected file and one non-modal detail block at the top of the content pane for
the selected spec file. A key is not added; the pane needs no modal.

`internal/cli`: `review api --scope turn|session|workingtree` prints one
`wire.APIReport` JSON document. Exit code stays 0.

## Verification

- Fixtures `internal/openapi/testdata/v1.yaml`, `v2.yaml`: v2 removes a path and
  makes a request property required (breaking), and adds a path and an optional
  property (non-breaking).
- `internal/openapi` unit tests for classification, added/removed spec and
  malformed input.
- `review` service tests for discovery (no spec → nil field), and malformed
  spec (Err, review keeps working).
- Bundle, TUI and CLI tests.
- `go test ./... -race` and `make check`.
- Scratch repo with fixture specs: paste `review api` JSON and a rendered TUI
  frame.

## Risks

- oasdiff pulls a large dependency tree; only `diff`, `checker` and `load`
  packages are imported, and `go mod tidy` records only their needs.
- Large specs cost time per ref pair; the 1 MiB sniff bound and the cache keep
  it bounded. If a real spec proves slow, the next step is a disk cache keyed by
  the ref pair, not a different engine.
