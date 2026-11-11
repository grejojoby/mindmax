# Mindmax interaction specification

11 November 2026 · Design intent for first release; examples are fictional

The storyboard supplies the full journey. These five screens define the most important controls and states for visual mockups and later implementation. The application is web-first and self-hosted; personal notes and authenticated read-only sharing are in scope. Databases and simultaneous coediting are deferred.

## Shared behavior

- Use a calm editorial layout: warm neutral background, charcoal copy, subtle separators, restrained muted blue for the primary action, and generous readable measure. Use a single-column reading flow instead of dashboard grids. Support light and dark themes.
- Desktop: collapsible navigation on the left; page content in the center; contextual detail on the right only when useful. Small screens: navigation drawer, full-width content, and contextual sheets. Do not obscure the active editor or recording control.
- Provide visible keyboard focus, semantic landmarks and control names, logical focus order, sufficient contrast, and non-color status text. Modal dialogs trap focus and return it to their trigger. Honor reduced motion and zoom; support Hindi input, mixed-script selection/copy, and Devanagari wrapping. Target WCAG 2.2 AA and verify in real browsers.
- Status announcements use a polite live region for ordinary saves and processing, with actionable failures announced clearly. Do not repeatedly announce each keystroke. Preserve input and scroll position during background updates.

## 1. Notes and editor

**Layout:** Navigation contains Search, Notes, Meetings, Shared with me, Settings, and a compact page tree. Notes list is a plain title/date list with “New note” and import in the menu. The editor has breadcrumb, title, formatting-capable body, save status, offline toggle, Share, and overflow menu. A new note accepts typing immediately; slash commands and Markdown shortcuts are optional accelerators, with keyboard-accessible formatting controls.

**States and actions:** Show “Saved on device” only after durable local storage, “Syncing” while sending, and “Saved to server” only after server acknowledgement. When offline, “Offline · Changes are saved on this device”. “Make available offline” explicitly downloads a note; indicate downloaded availability. Storage failure stops any saved claim and offers retry and text export. Nested pages do not inherit read access silently.

**Sharing:** “Share” opens a dialog to add an authenticated account with “Can view”; copy states “Only people you add can view this note.” Show current grants and a remove action. A recipient gets a read-only note with no edit affordances.

**Mobile/accessibility:** Drawer closes after navigation and returns focus appropriately. Title and body remain usable with the keyboard visible; toolbar can wrap or scroll with named controls. Announce the current save state without relying on color. Tables scroll inside their own region.

## 2. Offline conflict review

**Entry:** A revision conflict changes the note status to “Needs attention”. The user can open the review without losing their local work. Clearly indicate if the server version was deleted.

**Layout:** “Review conflicting changes” with “Both versions are safe. Choose what to keep.” Show complete affected content under “This device” and “Server version”, with timestamps as context only. Controls: “Keep this device version”, “Keep server version”, “Save this version as a copy”, and “Decide later”. Avoid an automatic last-write-wins choice.

**Outcomes:** A successful choice becomes the current saved result and returns to the note. On network or storage error preserve both versions and show “Could not resolve yet. Your changes remain on this device.” Offer retry and export. If current server state changes during review, refresh the comparison and require a new choice.

**Mobile/accessibility:** Stack labelled versions, each in source order; do not rely on side-by-side color differences. Focus the review heading on entry and the resulting status on completion. All actions work with keyboard and touch.

## 3. Meeting capture and processing

**Layout:** Meetings list offers “New meeting” and “Upload audio”. New meeting has title, microphone selector, permission explanation, privacy destination, and “Start recording”. While recording show a persistent elapsed timer and large “Stop recording” button. After stopping, show “Recording saved” and “Prepare transcript”; processing begins only after destination is clear. No live-caption promise.

**States:** Permission denied offers browser guidance and upload. A recording interruption retains recoverable audio and offers retry. Upload validates format and duration before processing; unsupported length is explicit. Processing shows Uploading, Queued, Preparing transcript, Ready, or Failed. Failure offers retry while retaining audio. If external processing is not enabled, retain audio and link to AI settings.

**Mobile/accessibility:** Recording control stays visible above browser chrome and safe areas; provide large touch targets and an accessible elapsed-time label without announcing every second. Indicate recording with text and icon, not color alone. Ensure permission errors receive focus and are understandable without visual cues.

## 4. Meeting record and evidence

**Layout:** Title “Weekly product discussion” and status above a desktop split view: original-language transcript on the left, and Summary, Action items, Conclusions, and Still open on the right. Example turns at 08:12, 08:18, 08:26, and 08:41 remain linked to their generated claims. Transcript contains timestamps and anonymous speaker labels. Provide speaker rename, merge, split, and segment attribution correction. Flag uncertain or overlapping speech. Timestamps seek retained audio; unavailable audio is stated.

**Output behavior:** English is the default for Summary, Actions, and Conclusions. The language selector offers supported English, Hindi, and Hinglish outputs; changing it confirms regeneration of derived outputs only. Link each generated claim to source segments. Actions show owner and date only when supported, otherwise “Unassigned” and “Not specified”. Preserve an established relative deadline as “Monday · date to confirm” when its calendar date is unresolved. Conclusions distinguish agreed, conditional, rejected, and unresolved points where present. Transcript corrections mark outputs “Out of date” and allow explicit regeneration; preserve prior outputs if regeneration fails.

**Mobile/accessibility:** On mobile replace the split view with four tabs: Transcript, Summary, Actions, and Conclusions, with unresolved points in Conclusions. Tabs are keyboard operable with selected state exposed; allow horizontal scrolling if needed. Source links have descriptive names such as “View transcript at 08:26” and return focus to the originating claim when closed. Keep speaker and timestamp associated with each turn in reading order. Provide text controls for audio; never rely on sound alone.

## 5. Search and approval review

**Search:** A labelled search field returns note and transcript matches as a simple list, with title, matching excerpt, and transcript time where applicable. Opening a result goes to the source passage. “Ask AI” is explicit, with provider and relevant excerpts disclosed before a request. Answer claims link to their sources. Offline search states “Searching downloaded notes only”; server search and AI wait for reconnection. Empty, unavailable, and insufficient-evidence states are distinct.

**Agent review:** A user-triggered proposal lists affected notes and a precise before/after diff, source links, and selectable changes. Controls are “Apply selected changes” and “Reject”; the apply action identifies the number selected. Explain any external transfer before requesting the proposal. Applying succeeds only against the reviewed version; stale proposals require renewed review. On success provide “Undo”; on failure preserve the proposal and accurately state what was applied. No external message, task, or calendar event follows from an extracted action.

**Mobile/accessibility:** Search is full-width; results and excerpts wrap naturally. Review changes in a full-height sheet or page with sticky but non-obscuring actions. Read diff content in logical before/after order, with text labels for additions and removals; checkboxes have descriptive names. Return focus to the invoking result or note after closing.

## Future phase — Project navigation and scope (after first release)

This is a separate post-release direction, not a first-release mockup or navigation item. Add a project entry that opens a nested note tree and a project-specific meeting list. Breadcrumbs identify the project and note path; meeting pages retain their transcript and derived outputs. The project search control defaults to that project and offers a clear scope change. Search returns only currently authorized project content and citations reach the source passage.

Project permissions and inheritance must be explicit and visible, including effective access on a note or meeting. Before moving an item into or out of a project, preview the destination, inherited access, explicit grants, and any access gained or lost; require confirmation. Recheck permissions and revisions at application time. Stale previews or revoked access block the move and require a new review; offline pending moves are revalidated on reconnect without silently exposing content. Define inheritance and conflict policies in the phase before implementing them rather than implying first-release shares already inherit.

On small screens, show the project tree in the navigation drawer, retain a readable breadcrumb and make scope visible in search. Both tree and move picker must be keyboard and screen-reader operable, with an accessible alternative to drag and drop.
