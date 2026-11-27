# 0011 — Lightweight databases: rows are notes, properties are typed columns

27 November 2026 · **Status: proposed by Claude, awaiting the owner's review. Nothing is built.** Backlog: L4
("Lightweight databases, followed separately by advanced relations/formulas/views").

## Proposal

A **database** is a note marked as one. Its **rows are its child notes**, so every row is an ordinary note: it has a
body, history, trash, search, sharing, projects, export and offline copies exactly as today. What a database adds is
a **schema** (named, typed properties) and per-row **property values**.

- Property types in L4: text, number, checkbox, date, select, multi-select, person (an account on this server) and URL.
  Not in L4: relations, rollups, formulas, files, created/edited-by columns (the "advanced" follow-up).
- Views in L4: a **table** (columns = properties, rows = child notes) and a **list**, each with one sort and simple
  filters (equals / contains / empty / before / after). Saved per database, shared by everyone who can see it. Board,
  calendar and gallery are follow-ups.
- Storage: `mindmax_databases(note_id, schema jsonb, revision, views jsonb)` and
  `mindmax_note_properties(note_id, database_id, values jsonb, revision)`, both scoped by owner and workspace like
  notes, with expected-revision saves and idempotent receipts. Property values are validated against the schema on
  the server; renaming a property keeps its stable id; deleting one keeps old values until the next save of each row.
- Sync and offline: schema and property changes go through the existing change feed as their own event kinds, so the
  device store keeps them next to the row notes and the outbox queues property edits offline with the same conflict
  rules (a crossing edit of the same property keeps both values and asks).
- Search: property values are indexed with the row's text (keyword search), so "status: done" style filters can come
  later without re-indexing.
- Sharing: a database shared with sub-notes shares its rows and their properties; edit shares (decision 0010) can edit
  property values but not the schema.
- Import: Notion database exports (CSV plus pages) map to a database with text/number/select/date/checkbox
  properties; anything else stays a text property, reported in the import report. Today such imports become static
  tables (P1.5/P1.6), unchanged until this is built.

## Why this shape

Keeping rows as notes reuses every guarantee the app already has (revisions, history, offline, sharing, search,
export) instead of building a second record store. The cost is that a database with many thousands of rows is many
thousands of notes; L4 targets personal and small-team tables (hundreds to low thousands of rows), measured with the
soak tool before any claim.

## Alternatives considered

- **A database block inside one note's document** (rows as JSON in the note): simple, but every edit rewrites the
  whole table, rows cannot have their own body, history or links, and two people editing different rows always
  conflict.
- **A separate rows table without notes**: fast and compact, but duplicates history, sharing, search, export and
  offline for a second kind of object.

## Questions for the owner

1. Is "rows are child notes" the model you want (each row can be opened as a full page), or do you mostly want
   spreadsheet-like rows without a body?
2. Which views matter first: table and list (proposed), or a board (kanban) by a select property?
3. Should the Tasks view (P2.9) eventually read from a database's checkbox/date/person properties, or stay separate?
