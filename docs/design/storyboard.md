# Mindmax storyboard

11 November 2026 · First-release design proposal · Fictional example content

These frames describe intended behavior, not a working application. The desktop composition uses a narrow collapsible navigation, generous writing column, and contextual panel only when needed. Warm neutral surfaces, charcoal text, fine borders, and a restrained muted blue accent keep attention on the content. Avoid gradients and dashboard-style card grids. On small screens the navigation becomes a drawer and contextual panels become sheets.

## 1. Open a quiet workspace

**Goal:** Find or start a note immediately. **Frame:** Left navigation reads “Mindmax”, “Search”, “Notes”, “Meetings”, “Shared with me”, and “Settings”. Under Notes, a small tree shows “Research” and “Meeting notes”. The main column reads “Your notes” above a simple list: “Launch plan”, “Research questions”, and “Weekly planning”. A prominent “New note” button sits beside the title.

**Action and transition:** Select “New note” → frame 2. Select “Import” in the Notes menu → frame 10. Search → frame 7.

**Failure/empty:** With no notes: “A place for your thinking.” and “Create a note or import your existing work.” Buttons: “New note” and “Import notes”. If the server is unreachable, retain downloaded content and show “Offline · Showing downloaded notes”.

## 2. Write, with a clear save state

**Goal:** Create a page without a setup ceremony. **Frame:** Breadcrumb “Notes / Untitled”; title field “Untitled”; body placeholder “Start writing, or type / for blocks…”. A small status says “Saved on device” until acknowledged, then “Saved to server”. Top actions: “Make available offline”, “Share”, and an overflow menu. Example title: “Launch plan”; body: “Clarify the release checklist before Monday.”

**Action and transition:** Type immediately; changes appear locally. Choose “Make available offline” to download this note for later. Disconnect and continue writing → frame 3. “Share” opens an authenticated read-only grant dialog: “Share this note”, account selector, “Can view”, and “Share”. Include “Only people you add can view this note.” Sharing a note does not implicitly share nested notes.

**Failure:** If device storage fails: “Changes could not be saved on this device. Keep this page open and export your work.” Actions: “Retry” and “Export text”. If sharing fails: “Could not share. Try again.” Preserve the selected recipient.

## 3. Continue offline, then resolve a conflict

**Goal:** Protect work when connectivity or another device changes the same page. **Frame:** Banner “Offline · Changes are saved on this device” with “Downloaded notes only”. On reconnect, status changes to “Syncing”, then “Saved to server”; no user action is needed when revisions agree.

**Action and transition:** If the server also changed the page, show “Needs attention” and open “Review conflicting changes”. Show “This device” and “Server version” side by side, each with its own edit time and complete affected text. Copy: “Both versions are safe. Choose what to keep.” Actions: “Keep this device version”, “Keep server version”, and “Save this version as a copy”. On mobile, stack versions with clear headings. Confirm the choice and return to the note.

**Failure:** If resolution cannot be saved, keep both versions and show “Could not resolve yet. Your changes remain on this device.” Offer “Retry” and “Export”. A deleted server note is identified as deleted; do not silently restore it.

## 4. Start a group recording

**Goal:** Capture a discussion using the microphone, with a clear privacy boundary. **Frame:** Meetings list with “New meeting” and “Upload audio”. New meeting reads “Record a meeting”, title “Weekly product discussion”, and “Microphone” with a device selector. Copy: “Recording starts when you select Start recording. Make sure participants agree.” A note below says “Transcript and meeting outputs are prepared after you stop.” Primary action: “Start recording”.

**Action and transition:** Grant microphone permission → large persistent timer and “Stop recording” control. Select Stop → “Recording saved” and “Prepare transcript”. Show the configured processing destination before submission, such as “Processing: External provider · audio will leave your server”, or “Processing: Local worker”. If no processing provider is enabled, keep the recording and offer “Open AI settings”. Upload follows the same processing review after selecting a supported file.

**Failure:** Permission denied: “Microphone access is off. Allow access in your browser settings, or upload audio.” If interrupted: “Recording interrupted. Your saved audio is available to retry.” If a file exceeds the supported limit: explain the limit before processing; do not truncate.

## 5. Review the original conversation

**Goal:** Inspect and correct the speaker-labelled source. **Frame:** Meeting title “Weekly product discussion”, processing status, a left transcript column and a right column with “Summary”, “Action items”, “Conclusions”, and “Still open”. On mobile, use four tabs: “Transcript”, “Summary”, “Actions”, and “Conclusions” (with unresolved points in Conclusions). Transcript has timestamped turns:

- `08:12 Speaker 1` “Ravi, draft Friday tak bhej sakte ho?”
- `08:18 Speaker 2` “Friday nahi, Monday tak bhej dunga.”
- `08:26 Speaker 1` “Option B choose karte hain, but launch security review ke baad.”
- `08:41 Speaker 3` “Budget approval abhi pending hai.”

Each timestamp plays the retained audio at that point; speaker labels can be renamed, merged, split, or corrected per segment. An uncertain turn says “Needs review” rather than inventing a confident attribution. “Edit transcript” preserves source and correction history.

**Action and transition:** Read the summary beside the transcript; on mobile select “Summary” → frame 6. Editing the transcript marks generated outputs “Out of date” and offers “Regenerate outputs”.

**Failure:** While processing, distinguish “Uploading”, “Queued”, and “Preparing transcript”. On failure: “Could not prepare the transcript. Your audio is saved.” Actions: “Retry” and “View details”. If audio has been removed, timestamp remains visible with “Audio unavailable”.

## 6. Read four distinct meeting outputs

**Goal:** Understand outcomes while checking the evidence. **Frame:** Right column shows “Output language: English” with selector options English, Hindi, and Hinglish. Example: “The group selected Option B, subject to security review. Budget approval remains open.” Each claim links to a transcript timestamp. Action items: “Ravi to send the draft by Monday” with “Due: Monday · date to confirm” and source links `08:12` and `08:18`. Conclusions separate “Agreed: Option B” from “Conditional: Launch after security review” and “Unresolved: Budget approval”. Transcript remains the original conversation.

**Action and transition:** Select another output language → confirmation “Regenerate Summary, Actions and Conclusions in Hindi? The original transcript stays unchanged.” Actions: “Regenerate” and “Cancel”. Select a source timestamp → transcript at that turn, with playback when audio is retained. “Suggest follow-up note” → frame 8.

**Failure:** Missing or uncertain owner/date is “Unassigned” or “Not specified”; uncertain evidence says “Needs review”. If generation fails, retain the original transcript and last successful outputs with “Could not regenerate. Previous outputs are still available.”

## 7. Search with sources

**Goal:** Find a note or transcript turn without requiring AI. **Frame:** Search field contains “security review”; immediately visible results are a simple list, e.g. “Weekly product discussion · Transcript · 08:26” and “Launch plan · Notes”. A result includes a short matching excerpt. An explicit “Ask AI” action is separate from typing.

**Action and transition:** Select a result → exact note passage or transcript turn. Select “Ask AI” → show configured destination and relevant source excerpts before submission; answer citations link back to those passages. Offline, label “Searching downloaded notes only”; server search and Ask AI wait for reconnection.

**Failure:** “No results in downloaded notes” offline, or “No results found” online. If an answer cannot be supported: “I couldn't find enough evidence to answer.” If external AI is disabled, offer “Open AI settings”.

## 8. Review an agent proposal

**Goal:** Let a person inspect changes before any note is modified. **Frame:** “Review suggested changes” shows the agent's purpose, “Create a follow-up note from Weekly product discussion”, the destination, and a numbered change: “New note: Launch follow-up”. An explicit before/after diff includes the proposed action and conditional decision with source links. Per-change checkboxes allow selection. Footer: “Apply selected changes” and “Reject”. If an external provider will receive material, name it and show exactly which note excerpts are included before requesting the proposal.

**Action and transition:** Inspect evidence, choose changes, apply → return to the new or updated note with “Changes applied” and “Undo”. Reject → no changes. If a note changed after proposal creation: “This note changed since the proposal was prepared. Review an updated proposal.”

**Failure:** “Could not apply changes. Nothing was applied.” Retain the proposal for retry; report per-change outcomes if applying a subset is supported.

## 9. Choose external AI deliberately

**Goal:** Explain and control what can leave the self-hosted server. **Frame:** Settings / AI reads “External AI is off” with explanation “Your notes and recordings stay on your server unless you enable a provider and choose to use it.” Separate connection rows for configured providers and capabilities show “Not connected”. Actions: “Add provider” and “Learn what is sent”. Local processing, if configured, is labeled separately.

**Action and transition:** Add a provider, select capabilities, and explicitly enable it. Before an external operation, show the provider, content categories, and the action initiating transfer. Turning a provider off prevents new requests. Merely opening a note or typing in search does not send content.

**Failure:** “Connection failed. Check your settings and try again.” Keep secrets masked. If a provider lacks a required capability: “This provider cannot transcribe audio. Choose another processing option.”

## 10. Bring existing notes across

**Goal:** Import a Notion export or Markdown without pretending every feature converts. **Frame:** “Import notes” offers “Notion export” and “Markdown files”. Copy: “We’ll import supported pages, attachments and internal links where possible.” File chooser and “Import” follow. On completion, show a concise report: “12 pages imported · 2 items need review” with links to imported pages and the preserved source material. Unsupported database behavior is named in the report, not represented as functioning databases.

**Action and transition:** Choose an export, preview scope, then “Import”. View the report or “Open imported notes” → frame 1. The original source remains available for review.

**Failure:** “Import stopped. Your source file is unchanged.” Show which pages succeeded and offer “Retry failed items” where safe; avoid duplicate pages on retry.

## Future phase — Project navigation (after the first release)

This frame is a later design direction, excluded from first-release navigation and mockups. Personal nested notes and standalone meetings remain available in the first release.

**Goal:** Organize related notes and meetings inside a project. **Frame:** The later navigation adds “Projects”. Opening “Launch” shows a project tree: “Launch / Planning / Release checklist” and “Launch / Meetings / Weekly product discussion”. The content header reads “Launch”; a search control offers “Search in Launch”. Selecting the nested note opens its existing editor with the project breadcrumb; selecting the meeting opens the existing four-output meeting record.

**Action and transition:** Create or move a note or meeting into a project; a preview states the destination and exactly who gains or loses access through inherited project permissions. Confirm “Move” only after reviewing that preview. Moving out shows the resulting effective permissions, including any explicit grants; opening a project search limits results to authorized content in that project and citations open the exact source. No permission change occurs until confirmation.

**Failure:** If the destination or access changes during review, show “Access changed. Review this move again.” Keep the item in its original location. If access is revoked, remove results and state “You no longer have access.” Offline moves stay pending and are revalidated on reconnect; conflicts preserve the item and require review.
