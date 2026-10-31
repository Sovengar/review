Feature: Review agent-authored changes from inside Pi
  Every diff under review comes from an immutable snapshot, every comment is a durable
  anchored record, and the only thing Pi receives is one structured message.

  Background:
    Given a git repository with no remote and a Pi session working in it
    And the review store lives under the repository root in .review/

  Scenario: Capture a snapshot at a turn boundary
    Given the agent has changed files in the worktree
    When the turn boundary is reached
    Then a snapshot ref exists under refs/review/<session>/<turn>
    And the snapshot contains the worktree state at that moment
    And the user's index, worktree, HEAD and user refs are unchanged

  Scenario: Skip a snapshot when nothing changed
    Given a snapshot already exists for the current tree state
    When another turn boundary is reached with an identical tree
    Then no new snapshot ref is created
    And the previous snapshot remains the current one

  Scenario: Review the last turn
    When the reviewer asks for the turn scope
    Then the diff is computed between the previous snapshot and the current snapshot
    And the diff is read from those snapshots only

  Scenario: Review the whole session
    When the reviewer asks for the session scope
    Then the diff is computed between the session's first snapshot and the current one
    And files changed and reverted within the session do not appear as changes

  Scenario: Review the live workspace read-only
    When the reviewer asks for the workspace scope
    Then the diff is computed between HEAD and the current worktree
    And no snapshot is created and nothing is written to the repository

  Scenario: Comment on a hunk
    Given the turn diff is displayed
    When the reviewer comments on a hunk
    Then the comment is stored anchored to that path, side, line range and snapshot
    And the comment starts in state pending

  Scenario: Comment on a line outside any diff
    Given a file with no changes in the current diff
    When the reviewer opens that file and comments on a line
    Then the comment is stored anchored to that path, side and line range
    And the comment appears in the same queue as diff comments

  Scenario: A comment survives the agent editing the same region
    Given a pending comment anchored to a hunk
    When the agent edits the file and a new snapshot is captured
    Then the comment is re-anchored to the equivalent region in the new snapshot
    And the comment keeps its body and its state

  Scenario: A comment that cannot be placed becomes stale
    Given a pending comment anchored to a hunk
    When the agent deletes the region the comment referred to
    Then the comment is marked stale
    And it remains visible in the queue with its original anchor
    And it is never silently moved to another line

  Scenario: Send the review to Pi
    Given a review session with at least one pending comment
    When the reviewer presses send in the cockpit
    Then a handoff file is written atomically with action send
    And the cockpit exits with status 0
    And Pi receives exactly one user message containing the review bundle
    And the delivered comments are marked sent

  Scenario: Cancel the review
    Given a review session with pending comments
    When the reviewer cancels
    Then a handoff file is written atomically with action cancel
    And the cockpit exits with status 0
    And Pi receives no message
    And Pi's interface is usable again

  Scenario: A crashed or timed-out cockpit sends nothing
    Given the cockpit process dies without writing a handoff file
    When the Pi extension gives up waiting
    Then no message is delivered to Pi
    And the pending comments are unchanged

  Scenario: Every core command is machine-readable
    When any non-interactive review command runs
    Then stdout contains one valid JSON document
    And diagnostics appear only on stderr
    And failures report an error object with a non-zero exit status

  Scenario: Prune review references
    When the reviewer runs the clean command
    Then all refs under refs/review/ are removed
    And no other ref in the repository is affected

  Scenario: The cockpit is a pure projection
    Given the cockpit is running
    Then it renders from a single in-memory state struct
    And it performs no git invocation
    And it performs no store mutation logic
