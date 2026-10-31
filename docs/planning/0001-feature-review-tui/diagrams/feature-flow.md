# Feature flow — review (0001)

Derived from `behavior.feature`. Two views: the reviewer's journey, and the lifecycle of
the state that makes the journey safe.

## Reviewer journey

```mermaid
flowchart TD
    A["Pi: /review  (or /review session)"] --> B["core: resolve scope to immutable refs"]
    B --> C{"snapshot exists?"}
    C -- no --> C1["snapshot now<br/>temp index → commit-tree → ref"]
    C -- yes --> D
    C1 --> D["core: build ViewState<br/>(tree, files, hunks, comments)"]
    D --> E["cockpit: tree+scopes | diff/file | queue"]
    E --> F{"reviewer action"}
    F -- "comment on hunk" --> G["store: anchored comment (pending)"]
    F -- "open any file via tree → file at ref" --> G
    G --> E
    F -- "send" --> H["atomic handoff.json<br/>action=send"]
    F -- "cancel / no handoff" --> I["atomic handoff.json<br/>action=cancel (or nothing)"]
    H --> J["extension: one sendUserMessage(bundle)"]
    I --> K["extension: deliver nothing, TUI resumes"]
    J --> L["delivered comments → sent"]
```

## Comment anchoring lifecycle

```mermaid
stateDiagram-v2
    [*] --> pending: reviewer comments on a hunk or line
    pending --> pending: re-anchored in a newer snapshot
    pending --> stale: no unique match (deleted, ambiguous, file gone)
    pending --> sent: included in a sent bundle
    sent --> resolved: reviewer marks it done
    stale --> pending: reviewer re-places it
    stale --> [*]: reviewer deletes it
    sent --> [*]: reviewer deletes it
```

## Turn snapshots

```mermaid
flowchart LR
    S0["S0 @ turn 1 start"] --> S1["S1 @ agent_settled"]
    S1 --> S2["S2 @ turn 2 start"] --> S3["S3 @ agent_settled"]
    S3 --> Sn["Sn @ current turn"]
    W["W: captured when workspace scope opens"]
    H["HEAD (or empty tree on unborn HEAD)"]
    subgraph scopes
      T["turn = S(n-1)..Sn"]
      SS["session = S0..Sn"]
      WS["workspace = HEAD..W"]
    end
    S3 -.-> T
    S0 -.-> SS
    H -.-> WS
    W -.-> WS
    W -. "worktree moves later" .-> W2["re-open ⇒ new W, open review keeps W"]
```
