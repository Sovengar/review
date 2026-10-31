# Process flow — 0001-feature-review-tui

Feature-aware planning run: which decisions this change forced, and where the gates were.

```mermaid
flowchart TD
    U["User brief<br/>product goal + approved 3-layer architecture"] --> IDX["Index pass<br/>empty repo → greenfield index (Engram #3862)<br/>codegraph: not_initialized"]
    IDX --> ISS["issue.md<br/>scope, acceptance, non-goals"]
    ISS --> CP1{"CHECKPOINT 1<br/>issue clear?"}
    CP1 --> RES["Resume"]
    RES --> P1["brainstormer"]
    RES --> P2["architect"]
    P1 --> MERGE["Consolidated decisions"]
    P2 --> MERGE
    MERGE --> BEH["behavior.feature<br/>15 scenarios = verification surface"]
    BEH --> CP2{"CHECKPOINT 2<br/>behavior captured?"}
    CP2 --> RES2["Resume"]
    RES2 --> PLAN["plan.md"]
    PLAN --> CP3{"CHECKPOINT 3<br/>plan sufficient?"}
    CP3 --> RES3["Resume"]
    RES3 --> CTX["context.md (codebase-researcher)"]
    CTX --> DIA["diagrams/"]
    DIA --> COMMIT["commit: chore: add review plan"]
```

## Decisions taken for THIS slug

| Decision | Value | Source |
| --- | --- | --- |
| `adr_required` | **true** — `snapshot-refs-as-review-source-of-truth` | data-model choice with discarded alternatives (stash / worktree copy / tree-hash cache) |
| Module path | `reviewcli.dev/review` | architect: no library consumers, path never needs to change |
| Binary count | one (`review`) + subcommands | user-approved architecture |
| Scope cut | none from the approved list; socket + nvim deferred | brainstormer proposed cutting `workspace` scope; overruled — it is user-specified and shares scope resolution |
| Workspace scope | **amended**: capture a snapshot on open, diff `HEAD`..that ref; both sides immutable; reopen ⇒ new ref | user amendment 1 (a live worktree diff can move while the reviewer reads) |
| Commenting anywhere | **amended**: new `tree` and `file` records + `review tree`/`review file` commands; cockpit files pane is a navigable tree | user amendment 2 (hunks alone cannot express "comment on any line") |
| Bounded reads | >1 MiB ⇒ tooLarge, NUL in first 8 KiB ⇒ binary; listed, not commentable | keeps a 500 MB blob from freezing the cockpit |
| Reanchor policy | only `pending` reanchors; ambiguity ⇒ stale | brainstormer edge case 4 |
| Handoff miss | absent/invalid handoff file ⇒ cancel | brainstormer edge case 7 |
| Snapshot determinism | fixed timestamp from turn, not `now` | brainstormer falsification 1 (same tree twice ⇒ same commit) |
| Cut from v1 | socket, nvim, stream mode, folds, split view, LLM, staging, PR | non-goals |

## Risk gates the executor must respect

1. Phase 2 test: user index / worktree / HEAD byte-identical after a snapshot (turn and workspace).
2. Phase 3: workspace view refs are `HEAD`..`w<n>` and stay identical while the worktree moves.
3. Phase 4: ambiguity never moves a comment; it goes stale.
4. Phase 5: handoff is all-or-nothing under kill (tmp+rename only).
5. Phase 6: `tui` imports no `gitx|store|snapshot` package and reaches file content only via `review`.
6. Phase 7: terminal restored after the spawnSync round-trip (falsify by hand early).
