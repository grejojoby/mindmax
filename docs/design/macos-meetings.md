# macOS meeting capture: first slice (L1)

23 November 2026 · Proposed design, awaiting review. Text storyboard only; the
existing [meeting mockup](mockups/02-meeting.png) and [interaction spec §3–4](interaction-spec.md)
remain the visual reference. No mockup specific to macOS has been reviewed yet.

## Scope and sequencing

The user asked on 23 November 2026 to start the native macOS app with meeting
recording, transcription and minutes. The [plan](../../tasks/plan.md) sequences native
clients after Projects (P7); this slice is therefore an early, local-only
exploration under L1, not a release milestone. It does not close P4.x, P0.3 or CP4.

The server has no meetings API, so this slice **does not sync**. Meetings live
on the Mac only. Account sign-in and note browsing are out of scope here.

## Decisions (proposed)

| Topic | Choice | Reason / limit |
| --- | --- | --- |
| Capture | `AVAudioEngine` microphone, mono 16-bit PCM CAF in rolling 60 s chunks | A crash loses at most the open chunk; orphan chunks are adopted on relaunch. System-audio capture (ScreenCaptureKit) is a separate later capability. |
| Storage | `~/Library/Application Support/Mindmax/Meetings/<id>/`, directory 0700, atomic `meeting.json` manifest | Local, unencrypted at the app layer (FileVault applies). Not a backup. |
| Transcription | Pluggable `Transcriber`; first adapter is Apple `SpeechTranscriber` (on device) | Hindi/Hinglish availability and accuracy are **unmeasured**; the plan's Sarvam/other candidates still need P0.3. Original-language text is stored with provider and locale. |
| Minutes | Pluggable `MinutesGenerator`; first adapter is the on-device `SystemLanguageModel` | Never `PrivateCloudComputeLanguageModel`: no content leaves the Mac by default. Output defaults to English with a language selector. |
| Evidence | Every summary claim, action item and conclusion must cite transcript segment IDs; unknown or missing IDs reject the output | Matches [meeting quality](../meeting-quality.md): no unsupported assignments. |

## Journey

1. **Meetings list** (sidebar): "New meeting" and past meetings with status.
2. **New meeting**: title, privacy line "Audio and transcript stay on this Mac", "Start recording". First use shows the system microphone prompt after an in-app explanation. Denied: explain, link to System Settings, offer nothing silent.
3. **Recording**: elapsed timer (accessibility label updates on pause/stop, not every second), "Stop recording" large button, pause/resume, text plus icon status.
4. **Saved**: "Recording saved", then "Prepare transcript". Processing starts only on that action.
5. **Interrupted** (crash/quit during recording): the meeting reopens as "Recording interrupted. Audio up to the last saved chunk is kept." with Transcribe anyway.
6. **Transcript**: timestamped segments, original language. Speaker labels are not produced in this slice (shown as none, never invented).
7. **Minutes**: tabs Transcript, Summary, Actions, Conclusions; each claim links to "View transcript at mm:ss". Failure keeps audio and transcript and offers retry. Language selector: English (default), Hindi, Hinglish; regenerating changes only derived output.

## Out of scope

Speaker diarization, system-audio capture, server sync, account sign-in, editing
transcripts, retention policy, notarization/distribution, on-device Hindi quality claims.

## Window and meetings (revised 23 November 2026)

The window is the server's web app, hosted in a web view: no section switch and no separate
meetings UI. Meetings are recorded from a `/meeting` block inside a note; minutes land in a child
note of tables. On macOS that block uses the native bridge (record, pause, on-device or FastRouter
processing; audio stays on the Mac). First run asks for the server address (https, or http for
localhost only). Navigation stays on that origin; other links open in the default browser. Downloads
use a save panel, uploads the system file picker. An unreachable server shows a retry screen.
The earlier standalone recorder UI described above is removed; its journey now lives in the web block
([storyboard](meetings-storyboard.md), awaiting review).

## System audio for calls (27 November 2026)

The meeting block in the Mac app offers **Record: the microphone** (default) or **the microphone and this Mac's sound,
for calls**. The second uses ScreenCaptureKit audio capture (the other side of a call, any app; Mindmax's own sound
excluded) and mixes it with the microphone at 48 kHz (`MindmaxCore.AudioMixer`; a source that goes quiet is treated
as silence after half a second so the other is never held back). macOS asks for Screen & System Audio Recording
permission the first time; refusing it shows how to allow it or to record the microphone only. The block reminds the
person to tell everyone on the call that they are recording. Not yet exercised with a real call.
