# Meetings in notes — storyboard (web)

23 November 2026 · **Status: awaiting review.** Written before the implementation, as AGENTS.md
requires; the code follows it but is not approved until a reviewer signs off here. No mockup image
exists yet: this text storyboard fixes states, copy and behavior and reuses the existing note editor,
tokens, 14 px controls and 720 px column ([design system](design-system.md)). It replaces the earlier
version of this document, which described a separate Meetings area; **there is no Meetings section, list or tab**.
The rules live in the [meeting AI contract](../meeting-ai-contract.md#meetings-live-inside-notes-decided-23-november-2026).

Not in this slice: speaker labels, audio playback or seek, transcript editing beyond ordinary note editing, deleting a meeting,
table row/column menus (Tab in the last cell adds a row; there is no toolbar), a live-captions promise.

## 1. Adding a meeting to a note

Type `/` in a note and choose **Meeting** (also matches "record", "audio", "transcript"). A **meeting block** appears: a framed
card titled "Meeting" inside the note flow. A note must be saved on the server first; before that the buttons are disabled and the
card says "Save this note first, then add a meeting to it." Offline: "Meetings need a connection to the server."

## 2. The empty block

- Privacy line, always visible. Web: "Audio stays on this server until you choose Prepare transcript. Preparing sends the audio to
  *{host}* using *{model}*." With no provider: "No provider is set up. You can still record; the audio is kept on this server."
  Mac app: "Recording stays on this Mac. Choose how it is processed afterwards."
- Field **Meeting title** (placeholder "Meeting date and time"; empty becomes "Meeting yyyy-mm-dd hh:mm").
- Buttons **Record** (Mac app: **Record on this Mac**) and **Upload audio** (WebM, Ogg, MP4/M4A, WAV, MP3, FLAC; 2 hours, 512 MiB).
- A microphone refusal shows a focused alert: "Microphone access is blocked. Allow it in your browser's site settings, then try again."
  with Upload audio still available.

## 3. Recording (web)

Status text with icon ("● Recording", "⏸ Paused", "⚠ Interrupted"), a timer with an accessible name (not announced every second),
an input-level meter with words ("Input level: good / low / no sound") and a "No sound detected" notice after 10 s of silence.
**Pause/Resume** and a large **Stop recording**. Audio is cut into 10 s parts; each is stored in this browser before it uploads
("Saved on this server: 12 of 14 parts"). The recording continues if the person opens another note; the sidebar shows "Settings · ● Recording",
sign-out is disabled, and closing the tab warns. An interruption keeps what was captured and offers **Continue recording** or
**Stop and save what was captured**. A block left half-uploaded (same browser) offers **Finish uploading**.

## 4. After the audio is saved

"Recording saved · 250 KiB audio". The panel shows what will be sent ("Send 250 KiB of audio to *{host}* for transcription with
*{model}*. The provider returns text only: no speaker names and no exact times.") and **Send audio and prepare transcript**.
If audio permission or the key is missing, the button is disabled, the missing items are named, **Open AI settings** is offered, and
nothing is sent. Minutes use their own panel, language selector (English, Hindi, Hinglish) and permission ("Send the transcript text…").

## 5. Processing and result

Visible states: Uploading, Queued, Preparing transcript, Writing minutes, Ready, Failed (message, **Try again**, audio kept).
When finished, **Open minutes note** opens the **child note** `<title> — minutes` (heading, facts line, Summary / Action items /
Conclusions / Transcript tables; empty sections say "None found."; Source cells list `~mm:ss` times, `~` meaning estimated).
It is an ordinary note. **Regenerate minutes** rewrites it only if unedited; otherwise a sibling "(regenerated …)" note is created and the
block links to it.

## 6. Mac app inside the web view

Detected through `window.webkit.messageHandlers.mindmaxNative`; absent in browsers. **Record on this Mac**, timer, pause/stop from native events,
then a panel: **Process with** (Apple, on this Mac / FastRouter, where the Mac app asks before sending), **Spoken language**, **Minutes language**,
progress text from native events, and **Prepare transcript and minutes**. The page then delivers the transcript and minutes to the server; the audio
stays on the Mac. Errors from the Mac are shown plainly (microphone permission explains the System Settings path).

## 7. Settings

The ordinary **Settings** entry in the sidebar opens a Settings screen whose first (and currently only) section is **AI**: provider address,
write-only API key, models, language, and two independent switches (audio, transcript text), both off by default.

## 8. Tables in any note

`/table` inserts a 3×3 table with a header row. Cells hold text only. Tables scroll horizontally on small screens.

## 9. Keeping and deleting meeting audio (P4.8, 26 November 2026, **awaiting review**)

**Settings → AI settings**, new heading **Meeting audio** after the budgets:

- Select **Keep meeting audio after the transcript is ready**: *Delete it once the transcript is ready* · *7 days* ·
  *30 days* (default) · *90 days* · *1 year* · *Until I delete it*. A value saved some other way shows as "N days".
- Hint: "Transcripts and minutes are kept until you delete the meeting. Audio recorded in the Mac app stays on that Mac."

**Meeting block** (server-recorded or uploaded meetings, once the audio is saved), a small line under the status:

- With a transcript and an expiry: "Audio is kept until 26 Dec 2026, then deleted. The transcript and minutes stay."
- Kept: "This meeting keeps its audio until you delete it." Retention *Until I delete it*: "Audio is kept until you delete it."
- Deleted: "Audio deleted on 26 Nov 2026. The transcript and minutes stay." Without a transcript, the status reads
  **Audio deleted** and the transcript panel is gone ("The audio was deleted before a transcript was made.").
- While the audio exists and nothing is processing: checkbox **Keep this meeting's audio** and button **Delete audio now**.
  The button asks: "Delete this meeting's audio now? The transcript and minutes stay. This cannot be undone."
- **Delete meeting…** (any meeting, when nothing is being processed) opens an inline panel: "Delete this meeting from the
  server? Its audio, transcript and minutes data are removed and cannot be restored." Checkbox (when a minutes note exists,
  checked): **Also move the minutes note to Trash**. Mac meetings add: "Audio on the Mac is not affected." Buttons
  **Delete meeting** and **Cancel**.
- After deletion, or when the meeting is no longer on the server: "This meeting was deleted." with **Remove from note**,
  which deletes the block from the note.

## 10. Always-visible meeting buttons (requested 26 November 2026, **awaiting review**)

Starting a meeting no longer needs the `/meeting` command (which stays).

- **Sidebar:** **＋ New meeting** directly under **＋ New note**, same size. It creates a note titled
  "Meeting yyyy-mm-dd hh:mm" (local time) at the top level of the notes, holding an empty meeting block and an empty
  paragraph below it for notes. The note is saved on the server before it opens, so the block shows **Record** /
  **Upload audio** at once. Recording still starts only when **Record** is pressed (one more click), so the microphone
  is never opened by accident. Disabled while offline ("Meetings need a connection to the server.") or while another
  save is in progress. When Projects exist (P7), a meeting started from inside a project is created in that project.
- **Note action row:** **Add meeting** next to **Share** and **History** for a saved note. It appends a meeting block at
  the end of the note and scrolls to it. Disabled for a note that is not saved yet, offline, or read-only.

## 11. Speech provider and speakers (P4.3, 26 November 2026, **awaiting review**)

**Settings → AI settings**, new heading **Transcription** under the key and models:

- Radio **Transcribe with**: *FastRouter (text only: no speaker names, times are estimated)* (default) ·
  *Sarvam (separates speakers and returns times)*.
- With Sarvam: write-only **Sarvam API key** (same pattern as the FastRouter key: "Key saved…", **Replace key**,
  **Remove key**; stored encrypted, separate from the FastRouter key), **Sarvam model** (default `saaras:v4`) and
  **Output** select: *Original language and script* · *Code-mixed (Hinglish as spoken)* · *Roman script* ·
  *Word for word, with fillers*. Hint: "Sarvam receives the whole recording as one file. Speakers are labelled
  Speaker 1, Speaker 2…; Sarvam does not know their names. Minutes still use the summary model above."
- The audio permission now reads "Send audio to the speech provider (needed for transcripts)".
- A model that is being retired shows a warning under the transcription model with **Use openai/gpt-transcribe**.

**Meeting block:** the send panel names where the audio goes: "Send 4 MiB of audio to **api.sarvam.ai** for
transcription with **saaras:v4**. Sarvam separates speakers (Speaker 1, Speaker 2…) and returns times; it does not
know who they are." Missing key: "A Sarvam API key is not saved." **Minutes note:** the Transcript table gains a
**Speaker** column when the transcript has speakers, and times lose the `~` (they come from the provider).

## 12. Correcting a transcript (P4.4, 26 November 2026, **awaiting review**)

**Meeting block**, once a transcript exists and nothing is being processed: **Edit transcript** opens an inline editor
inside the block (the block stays in the note; nothing else changes until **Save corrections**).

- **Speakers** (only when the transcript has speaker labels): one text field per speaker, prefilled ("Speaker 1"…).
  Renaming changes every line of that speaker. Hint: "Give two speakers the same name to merge them."
- **Lines**, 50 per page (**Previous** / **Next**, "Lines 1–50 of 312"): for each line its time (`~` when estimated),
  a **Speaker** field (suggests the names in use; leave empty for none) and the text. Changing one line's speaker
  splits it from the others.
- **Save corrections** · **Cancel** · and, after a correction, **Restore original** ("Restore the provider's original
  transcript? Your corrections are replaced."). Times never change.
- If someone else saved first: "The transcript was changed elsewhere. Reload it, then make your corrections again."
  with **Reload**.
- After a correction, when minutes exist: "The transcript was corrected after these minutes were written. Regenerate
  the minutes to update them and the minutes note." **Regenerate minutes** is then enabled in any language. The
  transcript line shows "Corrected · {date}".

## 13. Minutes note: review notes, conditions and reversals (P4.6/P4.7, 26 November 2026, **awaiting review**)

Action-item to-dos end with "(needs review: {reason})" when the owner, deadline or commitment is uncertain; a
deadline that is not a clear date stays in its spoken words ("deadline next Friday"). The Conclusions table's Type
column reads Decision, Conditional, Rejected, Proposal (not accepted) or Open; a conditional row ends with "— on
condition: {condition}", and a changed decision with "(replaces: {earlier outcome})".

## 14. Claude API and subscription sign-ins (P5.4–P5.6, 27 November 2026, **awaiting review**)

**Settings → AI settings**, new heading **Minutes, Ask AI and agents** after **Transcription**:

- Radio **Write with**: *The provider above, with the summary model* (default) · *Claude API (an Anthropic Console
  API key)*.
- With Claude: write-only **Claude API key** (same pattern as the other keys: "Claude key saved…", **Replace key**,
  **Remove key**; stored encrypted, separate from the router and Sarvam keys) and **Claude model** (default
  `claude-sonnet-5-5`). Hint: requests go to api.anthropic.com and are billed to the Anthropic Console account, not to
  a Claude subscription; transcription and embeddings still use the router.
- The meeting block's minutes panel and the agent page name `api.anthropic.com` and the Claude model when Claude is
  chosen. A missing key reads "A Claude API key is not saved."

New heading **Subscriptions** before **Save settings**, read only: one line per route with its status and a
**Details** link — *ChatGPT plan*: Needs OpenAI approval · *Claude plan*: Not allowed without Anthropic approval ·
*Cursor plan*: Needs written confirmation from Cursor. No sign-in buttons appear until a provider approves.

## Accessibility and verification still to do

Visible focus, labelled controls, live regions for state changes, 44 px targets, light/dark tokens, Devanagari wrapping. To verify in real
browsers after approval: permission denied, no device, pause/resume, tab order, 320 px width, screen reader pass, Hindi rendering, the Mac bridge in the real app.
