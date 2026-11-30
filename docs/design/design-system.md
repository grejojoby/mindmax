# Design direction and mockup review

11 November 2026 · Design references, not implemented or measured behavior

## Chosen direction

A quiet writing surface with a persistent, compact navigation and contextual AI controls. The first release centers on personal notes and meetings. Projects appear only in the first post-release phase, P7. Existing personal note nesting remains in v1.

The generated references establish the composition; the interaction specification and these tokens resolve inconsistencies. Do not copy generated errors into implementation.

## Implementation tokens

| Element | Decision |
| --- | --- |
| Canvas | Warm near-white `#FCFBF8` |
| Navigation | Warm gray `#F3F2ED` |
| Main text | Charcoal `#292C2D` |
| Secondary text | `#62666A`; verify contrast on every surface |
| Accent | Muted blue `#41647B`; white text for primary controls |
| Dividers | `#DDDCD6`, one pixel; no decorative shadows |
| Focus | Controls reached by keyboard show a soft halo: a 1-pixel accent line with a 3-pixel translucent accent glow (`--focus-ring`, changed 29 Nov 2026 at the owner's request); other focusable elements a translucent 2-pixel outline; forced-colors mode keeps a system outline; title/body use native caret and text selection without a writing-area box. Headings, text and sections that receive focus when a section opens (so screen readers announce it) draw no outline |
| Spacing | 4, 8, 12, 16, 24, 32, 48, 64 pixels |
| Corners | 6 pixels for controls; content normally unboxed |
| Desktop navigation | 270 pixels; collapsible |
| Writing column | 720 pixels maximum, centered within available content |
| Interface/body | System-first sans stack with a Devanagari-capable fallback; 14px interface and 16px/24px body |
| Document title | System sans, 40px/48px at weight 700 on desktop; 32px on mobile |
| Body line height | 24px at 16px body size; verify mixed Hindi/Latin lines |
| Touch controls | At least 44 × 44 pixels on touch screens. With a mouse, buttons are compact: 32 pixels high (`--control-height`, changed 29 Nov 2026 at the owner's request) |
| Motion | Short opacity/transform transitions only; respect reduced motion |

Fonts and icons must be bundled or use local system resources. No third-party font or analytics requests are needed to open a note.

## Screen analysis

### 01 — Note editor

The sidebar and top status line establish orientation. The writing area has a single visual hierarchy: title, lead, section, body. Checkboxes and the meeting link are useful content blocks. Keep text-editing focus visible through the caret/selection and retain focus rings on controls; save status stays distinct from privacy/sharing.

**Normalize before coding:** the generated sidebar is wider than the intended 240 pixels; its editor body uses a serif face in places. Use the token sizes above, sans body text, and a centered readable measure. The sample breadcrumb is a personal note hierarchy, not a project.

### 02 — Meeting evidence

The transcript and derived findings sit side by side. Speaker labels, timestamps, and the original Hindi/Hinglish text make verification immediate. Summary, action items, conclusions, and unresolved points remain distinct. “Monday, date to confirm” preserves the commitment without inventing a calendar date.

**Normalize before coding:** the image invents a leaf logo and different sidebar destinations. Use the lowercase italic m and the same Notes, Meetings, Search, Shared with me, Settings navigation as screen 01. Add source links to every generated claim, not only the action. The audio waveform is illustrative, not a measured recording. On narrow screens use Transcript, Summary, Actions, Conclusions tabs with unresolved points under Conclusions.

### 03 — Search

Search results remain a plain list. The answer is a compact evidence-backed section above those results, not an endless chat feed. The example shows a completed request; its provider line records what was sent.

**Normalize before coding:** before an external request, expose the selected provider and source excerpts for review. A provider name in this mockup is an illustration, not a configured account or eligibility claim. Citations must resolve to exact authorized segments. Distinguish source passages from unique documents when displaying counts.

### 04 — Agent review

A before/proposed comparison gives the user a concrete change to approve. Checkboxes choose changes; the primary action says how many will apply. Added text is labelled, so color is not the only signal.

**Normalize before coding:** proposals must retain expected revisions and recheck access at application time. Reject makes no changes. An empty selection disables Apply. Small screens stack Before and Proposed content and retain accessible source links and actions. Preserve “Launch depends on the security review” as a condition; do not transform it into an unconditional release commitment.

### 05 — Mobile recording

A large timer, a visible recording label and persistent stop action keep the current state clear. Recording and processing are separate steps. The privacy statement promises local retention until upload; implementation must honor that or change the copy before release.

**Normalize before coding:** the generated portrait image is a scaled illustration, not a tested 430 CSS-pixel viewport. The long title must wrap at 320 pixels. Use a 28-pixel title, compact top bar and 44-pixel minimum controls; keep the stop action above browser chrome and safe-area insets. Large text must not push Stop outside the viewport. No live transcript or arbitrary other-app capture is implied.

## State review

| State | Required behavior |
| --- | --- |
| Empty workspace | Create note and Import notes; no fake sample data in a real account |
| Saving | Saved on device only after durable storage; Saved to server only after acknowledgement |
| Storage failure | Preserve in-memory work; stop claiming saved; offer retry and export |
| Offline | Downloaded notes remain usable; label restricted search scope |
| Conflict | Keep both versions; no automatic overwrite |
| Session expired | Preserve unsent changes; reauthenticate without leaking across accounts |
| Sharing revoked | Stop server access and invalidate derived caches; explain downloaded copies cannot be erased |
| Recording interrupted | Recover saved audio chunks; do not promise recovery of chunks never stored |
| Processing canceled | Explicit canceled state; retain or remove audio according to the user's chosen retention |
| AI unavailable | Preserve core notes/search; no automatic wider provider fallback |
| Stale proposal | Rebuild comparison and require a new decision |
| No search evidence | State insufficiency; no invented sources |

## Review status

Reviewed all five full-size generated images and the storyboard for semantic consistency. The differences above are resolved design instructions. The linked HTML review gallery provides readable references and a visual sequence, including a clearly marked future Projects frame.

This is design inspection. Keyboard, screen-reader, real Hindi IME, actual microphone/background behavior, 320-pixel application layout, and performance require an implemented prototype and remain verification work. No provider integration, speech accuracy, storage result, or first-release feature is complete because a mockup exists.
