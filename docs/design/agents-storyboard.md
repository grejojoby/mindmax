# Agents — storyboard (web)

26 November 2026 · **Status: awaiting review.** Written before implementation (AGENTS.md); built while the owner was
away. Text storyboard, no mockup image; reuses the notes shell, tokens and 720 px column. Rules:
[decision 0007](../decisions/0007-agent-proposals.md).

## 1. Entry

Sidebar item **Agent**, under **Tasks**. The note action row gains **Ask agent**, which opens the Agent area with
"About: {note title}" prefilled as context (the note's ID goes with the request; the agent still has to read it).

## 2. The Agent area

- Heading **Agent**. Line: "The agent can search and read your notes and the notes shared with you, then propose new
  notes, edits and moves. Nothing changes until you review and apply. Requests and the notes it reads are sent to
  **{host}** using **{summary model}**."
- If the **Agents** permission is off or no summary model/key: that reason, **Open AI settings**, nothing sent.
- Textarea **What should the agent do?** (up to 2,000 characters), optional "About: {note}" chip with ✕, **Start**.

## 3. While it runs

Status "Working…" with a live list of steps in words: "Searched notes for "budget" (4 found)", "Read "Weekly sync"",
"Proposed: edit "Weekly sync"". **Cancel** stops it ("Cancelled. Nothing was proposed."). Limits are stated once:
"At most 8 model calls and 5 minutes."

## 4. Reviewing a proposal

The agent's summary, then one card per change:

- **New note** "{title}" under "{parent}" (or top level): the text it will contain.
- **Edit** "{title}": a before/after view of changed lines (removed lines struck through, added lines marked).
- **Move** "{title}" from "{old parent}" to "{new parent}". When sharing changes: "{person} will no longer see this
  note" / "This note will be visible to {person}".

Each card has **Accept** / **Reject** (accepted by default). **Apply accepted changes** applies them together;
**Discard proposal** rejects all. Stale changes are flagged after an attempt: "This note changed after the proposal
was made. Reject this change or ask the agent again." Nothing is applied while any accepted change is stale.

## 5. After applying

"Applied {n} changes." Each change links to its note. **Undo** (for 7 days, while the notes are unchanged): "Undo
these changes? New notes go to the Trash, edits and moves are reversed." If a note changed since: "{title} changed
after this was applied, so it cannot be undone automatically."

## 6. History

Below the request box, recent proposals: request text, date, state (Waiting for review · Applied · Undone · Discarded
· Expired), each reopening its review.

## Not in this slice

Streaming text, vendor SDK connections and subscription logins (shown nowhere until approved), agents acting on
shared notes, scheduled or background agents.
