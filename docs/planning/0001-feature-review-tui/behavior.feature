Feature: Review agent-authored changes from inside Pi
  Every diff under review comes from an immutable snapshot, every comment is a durable
  anchored record, and the only thing Pi receives is one structured message.

  Naming/default note (UX round 5):
    The public scope name is workingtree; workspace remains an accepted alias.
    A standalone review with no arguments opens workingtree with session default.

  Background:
    Given a git repository with no remote and a Pi session working in it
    And the review store lives under the repository root in .review/

  Scenario: Capture a snapshot at a turn boundary
    Given the agent has changed files in the worktree
    When the turn boundary is reached
    Then a snapshot ref exists under refs/review/<session>/t<turn>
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

  Scenario: Review the workingtree at an immutable snapshot
    When the reviewer asks for the workingtree scope
    Then a workspace snapshot is captured with the same deterministic mechanism as a turn
    And it is stored under its own label refs/review/<session>/w<n>
    And the diff is computed between HEAD and that snapshot ref
    And both sides of the diff are immutable refs, never the worktree
    And the user's index, worktree, HEAD and user refs are unchanged

  Scenario: The worktree moves while a workingtree review is open
    Given an open workingtree review pinned to a workspace snapshot ref
    When the agent edits files in the worktree afterwards
    Then the open review keeps rendering the diff at its own ref
    And re-opening the workingtree scope captures a new snapshot and a new ref

  Scenario: Comment on a hunk
    Given the turn diff is displayed
    When the reviewer comments on a hunk
    Then the comment is stored anchored to that path, side, line range and snapshot
    And the comment starts in state pending

  Scenario: Comment on a file, a hunk or a line
    Given the turn diff is displayed
    When the reviewer comments with c on a content line
    Then a line-scope comment is stored anchored to that line
    When the reviewer comments with c on a hunk header
    Then a hunk-scope comment is stored anchored to the hunk fingerprint
    When the reviewer comments with C
    Then a file-scope comment is stored anchored to the path at the current ref
    And the wire comment record carries a scope of line, hunk or file
    And records without the scope field read as line
    And the bundle groups and labels comments by file, then hunk, then line

  Scenario: Navigate hunk by hunk
    Given the diff is displayed with several hunks across files
    When the reviewer presses J or K, or ctrl+down or ctrl+up
    Then the cursor moves to the next or previous hunk, wrapping across files
    And each press visits exactly one hunk
    And the content pane scrolls so the hunk header is visible
    And the file selection follows when the hunk belongs to another file
    And { and } move to the previous and next changed file
    And a single changed file reports "only one changed file"
    And g and G move to the first and last line of the content
    And n and p insert characters while the comment editor is open

  Scenario: Open the cockpit with no arguments
    Given the reviewer runs review with no arguments
    Then the cockpit opens in workingtree scope with session default
    And it ignores the Pi session and any turn snapshots
    And explicit turn scope with no snapshots explains how to create one

  Scenario: Send without Pi prints the bundle
    Given the cockpit was opened without a handoff file
    When the reviewer presses s
    Then the terminal is restored
    And the bundle markdown is written to stdout exactly once
    And nothing else is written to stdout
    And the process exits 0

  Scenario: Open the editor at the current file for more context
    Given the cockpit is showing a changed file at a line
    When the reviewer presses O
    Then the cockpit stops its renderer and runs the editor with stdio inherited
    And the editor opens at the current file and line
    And comments created in the editor are not picked up yet
    And on return the cockpit shows the same file, line and comment state
    And the terminal is restored on every exit path

  Scenario: Watch a workingtree review
    Given a workingtree review is open with --watch
    When the worktree changes and then settles
    Then the cockpit captures a fresh workspace snapshot after a debounce
    And it reloads the file list, content and comments for the new ref
    And no output is written to stdout while it reloads
    And --watch refuses any scope other than workingtree

  Scenario: Agent notes and replies
    Given comment records may carry an author and a parent id
    Then an absent author reads as user and an absent parent means no reply
    When the reviewer adds a comment with --author agent
    Then it is stored as an agent note and included in the agent bundle section
    When the reviewer adds a reply with --parent
    Then it must reference an existing comment in the same session and scope
    And it inherits the parent path and scope unless it sets its own line range
    And the TUI hides agent notes by default and toggles them with a
    And replies render indented under their parent in the queue and as a nested inline marker
    And the queue title shows user and agent counts separately

  Scenario: Switch between unified, split and auto layouts
    Given the cockpit is showing a diff
    When the reviewer presses v
    Then the layout cycles unified, split and auto
    And split shows old and new columns with a centre separator and separate line-number columns
    And auto uses split only when the total width is at least 160 columns
    And auto re-evaluates when the terminal is resized
    And the chosen layout is shown in the keybind bar and survives scope switches
    And hunk navigation, cursor, comments and comment placement map to the correct source line in every layout

  Scenario: Toggle a file between diff and full-file presentation
    Given a changed file is open in the content pane
    When the reviewer presses p
    Then the file switches between diff and full-file presentation
    And the full-file view shows unchanged lines that the diff hides
    And changed lines remain highlighted and comment markers survive
    And the cursor stays on the same source line
    And the presentation is remembered per file while the scope is open
    And a deleted file reports that only the diff presentation exists

  Scenario: Search the scope
    Given the cockpit is showing a scope with changed files
    When the reviewer presses / and enters a pattern
    Then a valid Go regular expression is used, otherwise a literal substring
    And an invalid regex searches literally and shows a hint instead of failing
    And enter jumps to the first match in reading order across all hunks
    And n and N move to the next and previous match, wrapping across files
    And matches are highlighted with one tone and the current match with another
    And no match says so in the footer without moving the cursor
    And esc clears the search and restores the previous cursor

  Scenario: Navigate between comments
    Given the scope has comments across files and scopes
    When the reviewer presses ] or [
    Then the cursor moves to the next or previous comment, wrapping across files
    And the file selection follows the comment
    And the content scrolls so a line, hunk or file comment is visible
    And the line cursor sits on the comment's line
    And the footer shows the comment index as 3/7

  Scenario: Switch scope inside the cockpit
    Given the cockpit is showing one scope
    When the reviewer presses 1, 2 or 3
    Then the view is re-resolved through the core for turn, session or workingtree
    And the file list, content and comments come from the new scope
    And the selection resets to the first file
    And the active scope appears in the title and is highlighted in the keybind bar
    When the new scope cannot be resolved
    Then the footer shows the reason and the current scope stays open

  Scenario: Show comment counts on the panes
    Given the cockpit is showing a scope and a file
    Then the content pane border reads "Total comments N · this file M"
    And the queue pane title reads "queue N"
    And both counts update immediately after adding or deleting a comment

  Scenario: Show a quiet title bar
    Given the cockpit is running
    Then the title shows review and the active scope
    And it shows the short session id only when present
    And it does not show file counts or the raw ref pair
    And i reveals the ref info line on demand
    And the title never wraps

  Scenario: Show context-aware keybindings
    Given the cockpit is running
    Then the bottom bar has a rounded border and a title
    And it lists the keys handled in the focused pane, overlay or scope
    And the entries change when focus changes
    And narrow terminals truncate the bar instead of wrapping

  Scenario: Toggle panes without hiding everything
    Given the cockpit is showing the files, content and queue panes
    When the reviewer presses e, E or Q
    Then that pane is hidden or shown again
    And the visible panes release or reclaim their width
    And the frame still fills cols x rows exactly
    And focus moves to a visible pane
    And hiding the last visible pane re-shows the content pane with a footer reason

  Scenario: A binary or oversized file is listed but not commentable
    Given the tree at the current ref contains a binary file and a file above the size cap
    When the reviewer opens one of them
    Then the file is listed in the tree with its kind
    And the cockpit shows a clear message instead of its content
    And the reviewer cannot create a line comment on it

  Scenario: List only changed files
    Given a review scope resolved to two immutable refs
    When the cockpit lists files
    Then it shows only paths changed between those refs
    And directory rows appear only for directories containing a changed file
    And each file shows its status, additions and deletions, and binary/too-large markers
    And a deleted file is listed and opens with its old-side content
    And when nothing changed the pane says so explicitly

  Scenario: Selection loads the file automatically
    Given the files pane has a selection
    When the reviewer moves the selection
    Then the content pane loads that file without pressing enter
    And the load is debounced and cached per path, ref and side
    And a load error renders inside the content pane

  Scenario: A comment survives the agent editing the same region
    Given a pending comment anchored to a hunk or to a plain line
    When the agent edits the file and a new snapshot is captured
    Then the comment is re-anchored to the equivalent region in the new snapshot
    And the comment keeps its body and its state

  Scenario: A comment that cannot be placed becomes stale
    Given a pending comment anchored to a hunk or to a plain line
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
    And workspace snapshots are pruned as well
    And no other ref in the repository is affected

  Scenario: The cockpit is a pure projection
    Given the cockpit is running
    Then it renders from a single in-memory state struct
    And it performs no git invocation
    And it performs no store mutation logic
