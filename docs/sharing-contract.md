# People and read-only sharing contract (P2.4)

26 November 2026 · Built: people management by the installation's administrator, read-only shares with a named
account or a secret link, with or without sub-notes, the Share dialog, Shared with me, and the link page.
Code: `internal/identity/people.go`, `internal/sharing`, migration `0017_people_and_shares.sql`, web `src/sharing/`.
Decisions (user, 26 November 2026): share with **both** accounts and secret links; sub-notes **chosen per share**.
Whole projects can also be shared read-only with named people (P7.4): see [projects-contract.md](projects-contract.md#read-only-project-grants-p74).

## People

- The installation's first account (from setup; migration 0017 marks the earliest existing account) is the
  **administrator**. Only the administrator can add, reset or remove people.
- **Add:** name and email → a new account with its own personal workspace and a 20-character **one-time password**,
  shown once to the administrator to hand over privately. Nothing is emailed.
- **First sign-in:** a one-time password signs in, but every feature API answers 403 until the person chooses a new
  password (15–128 characters) on the "Choose your password" screen; changing it ends their other sessions.
- **Reset:** a new one-time password; sessions end. **Remove access:** sessions end, sign-in is refused, every share
  to or from the person is revoked; their notes stay in the database. Reset restores a removed person.
- **Directory:** any signed-in person can list the names and emails of other active accounts, to choose whom to share
  with. This is visible to everyone on the installation (stated in Settings → People).

## Shares

- A share names one note and either a **person** (an active account other than the owner) or a **secret link**
  (32 random bytes, base64url; only its SHA-256 is stored, the link is shown once). One live share per note and person;
  sharing again changes whether sub-notes are included.
- **Scope:** the note and its files; with **Include sub-notes**, also every live descendant and their files, including
  sub-notes added later. The dialog previews exactly what is visible before sharing. Trashed notes are never visible.
- **Read-only:** shares expose only `GET` reads of a note's current title, content, sub-note list and files. They never
  expose history, trash, exports, tasks, meetings data or any write.
- **Revoke** ("Stop sharing" / "Turn off") takes effect on the next request. Removing the owner or recipient, or
  trashing the shared note, also ends the share. The dialog states that downloaded copies cannot be taken back.

## API

Owner (session): `GET /api/v1/shares?noteId=` · `POST /api/v1/shares {noteId, recipientId | link:true, includeChildren}`
→ `{share, linkToken?}` · `DELETE /api/v1/shares/{id}` · `GET /api/v1/shares/preview?noteId=&includeChildren=`.
Recipient (session): `GET /api/v1/shared` · `GET /api/v1/shared/{shareId}/notes/{noteId}` · `GET /api/v1/shared/{shareId}/files/{fileId}`.
Link (no session; secret in the `X-Mindmax-Share` header, never in a URL): `GET /api/v1/links/share` ·
`/api/v1/links/notes/{noteId}` · `/api/v1/links/files/{fileId}`. The page is `/#share=<token>`: the fragment is not
sent to the server, so the secret stays out of server logs and Referer headers.
People: `GET/POST /api/v1/people` · `POST /api/v1/people/{id}/reset|remove` (administrator) · `GET /api/v1/people/directory` ·
`POST /api/v1/password {currentPassword, newPassword}`.

## Tested

`TestSharingIntegration`: preview with and without sub-notes; person share scope (note, sub-note, unrelated note, files);
a third account sees nothing; no write or history path; another account cannot share or revoke; widening a share;
a trashed sub-note disappears; link hash-only storage, header-only access, wrong secret, revocation; removing a person
ends sessions and revokes shares; adding a person, duplicate email, non-admin refusal, one-time sign-in, 403 until the
password changes, wrong current password, the directory. Web: `sharing.test.mjs`.

## Edit shares (L3 stage 1)

27 November 2026 · [decision 0010](decisions/0010-team-editing-protocol.md), migration `0031_edit_shares.sql`,
`internal/sharing/edit.go`, `internal/notes/shared.go`, web `src/sharing/EditableSharedNote.tsx`.

- A **person** share may allow editing (`canEdit`); links and project grants are always read-only (a link with
  `canEdit` is refused with 400). Sharing with the same person again sets both `includeChildren` and `canEdit`.
- `POST /api/v1/shared/{shareId}/notes/{noteId}` `{mutationId, expectedRevision, title, schemaVersion, content}` saves
  the title and content of a note visible in the share, with the owner's validation, expected-revision check and
  idempotent receipt: `200 {note}` · replay of the same identifier and content `200` · same identifier, other content
  `409 reused` · stale revision `409 {code:"conflict", note}` (the server copy; nothing changes) · read-only or no
  longer editable `403 read_only` · outside the share, trashed or another account `404` · invalid `422` · over 4 MiB
  `413`. (POST, because file-transfer routes reserve PUT for octet streams.) The share is re-read inside the save's
  transaction, so making it read-only or stopping it takes effect on the next save.
- The note stays the owner's: owner, project, place, trash, history and sync feed are unchanged; each save keeps the
  previous version in history. Editors cannot move, trash, share, upload files or see history.
- `GET /api/v1/shared/...` notes carry `revision` and `canEdit`. The owner's `GET /api/v1/notes/{id}` adds
  `lastEditedBy` (a name) while the latest revision was saved by someone else; any other save clears it (a trigger
  reads the transaction setting `mindmax.editor`, which only the shared save sets).
- Web: the Share dialog's **Can read / Can edit** select, "· can edit", **Allow editing / Make read-only**; Shared with
  me opens an editable note in the editor with **Saved / Saving… / Unsaved changes**, the crossing-save banner
  (**Use the latest version**, **Download my version**), and the read-only and offline messages. Saves need a
  connection; there are no device copies of shared notes.

Tested: `TestEditSharesIntegration` (read-only refusal, allow editing, revision and replay, reused identifier,
conflict, owner and last editor, history kept, outside the share, other account, invalid content, read-only again)
and `sharing.test.mjs`; checked in a browser with two accounts on 27 November 2026 (save, crossing save, owner's
"Last edited by", Make read-only).

## Not built / limits

Expiring links; simultaneous typing in one note (stage 2 of decision 0010); edit access through links or project
grants; offline editing of shared notes; a notification when something is
shared; per-share audit of reads; rate limiting on link reads (the secret has 256 bits). Recipients see shared notes
online only (no device copies). Meeting blocks in a shared note show as "Meeting" without the recording or minutes
unless the minutes note itself is shared.
