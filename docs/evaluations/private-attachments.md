# Private attachment verification

16 November 2026 · Preparatory P1.5 implementation

The [mockup](../design/attachments.html) and
[storyboard](../design/attachments-storyboard.md) were reviewed before UI
implementation. The [contract](../attachments-contract.md) records API, ownership,
file validation, limits, retry semantics and filesystem/transaction coordination.
Parallel Sol/Terra work and independent review covered backend, UI and packaging.

## Implemented behavior

Saved notes accept PDF, PNG, JPEG, GIF, WebP and UTF-8 TXT/Markdown/CSV files.
Original bytes stay in private server storage; PostgreSQL stores authorized
metadata. A note's file list supplies authenticated forced downloads, with no
inline content or AI transmission. File IDs alone never grant access.

Defaults are 25 MiB per file, 100 files per note, and 1,000 files or 1 GiB per
account/workspace. Two uploads can run concurrently per app process. These are
fixed safety bounds, not benchmarked capacity. Validation checks bounded format
structures and text encoding; it is not malware scanning or full media decoding.

The UI retains the original File and stable ID for explicit retries. Pending
uploads block note switching and sign-out and warn before closing. A list refresh
cannot acknowledge an uncertain upload: successful PUT acknowledgement is required.
Reloading loses the browser File; a download/list check is needed before choosing
it again. No durable offline upload queue is claimed.

## Automated verification

- Full Go race tests and vet passed. Five isolated real-PostgreSQL smoke suites
  passed: foundation, accounts, notes, navigation and attachments. Each removed
  its own database/container resources.
- Attachment tests cover ownership, forged IDs, filename and media boundaries,
  quotas, concurrent writes, streaming size enforcement, safe filesystem access,
  private permissions, exact retries, mismatched retries, restart and HEAD/GET
  download headers. No executable inline response is served.
- A real HTTP upload paused for 16 seconds between bytes and then succeeded,
  exceeding the ordinary server's 15-second timeout. Transfer routes extend
  read/write deadlines; JSON routes retain their existing bounds and media guard.
- Orphan tests cover references, age, generated names, links and commit/GC lock
  coordination. A deferred database commit failure retains the possible original
  until safe cleanup. The real `files-gc` CLI kept a referenced downloadable file.
  This is not a network-proxy test of a lost database commit acknowledgement.
- All 45 web tests, type checking and production build passed. Public npm audit
  reported zero known vulnerabilities; no dependencies were added.
- Disposable Compose checks passed with bundled and external PostgreSQL. An
  actual CSV upload downloaded identically after forced app-container recreation.
  `/data` is app-owned UID/GID 65532; the app remains non-root with a read-only
  root filesystem. The external database survived app shutdown.

## Browser verification

A separate localhost account held two synthetic notes; no test account or files
were added to the user's database. A Hindi/English TXT upload appeared in the list
and an actual browser download preserved its Unicode filename and exact bytes.

After a real CSV PUT returned 200, a test fetch wrapper deliberately threw instead
of delivering that acknowledgement to the UI. The selected file stayed pending;
navigation stayed on its note. Retry reused the exact URL/ID and resulted in one
file, cleared pending state and enabled switching. Reopening each note showed its
own list. This simulates browser acknowledgement loss, not a wire-level fault.
Unsupported SVG and invalid UTF-8 text produced recoverable errors.

At 320 CSS pixels body/viewport widths were 320/320; attachment actions measured
44 px tall. The file picker stays behind a single Attach file button. The final
one-rule picker CSS fix was applied through the fixture's stylesheet for visual
verification, and independently confirmed in the rebuilt local Docker assets.

## Deployment and remaining work

The local ARM64 app is healthy at port 9766. Existing PostgreSQL storage is
retained and attachment bytes use the new `mindmax_attachment-data` volume. A
private pre-migration SQL backup and previous app image were saved.

Backups must preserve PostgreSQL and files from the same stopped-app point.
Container recreation is verified; a complete paired backup/restore drill is not.
Local filesystem storage currently supports a single app replica. Explicit
`files-gc` only considers generated, unreferenced files older than 24 hours;
orphan bytes can exceed the logical quota until cleanup. No physical disk cap or
automatic cleanup schedule is claimed.

File removal, trash/revision references, previews, sharing, portability and AI
ingestion remain later work. P1.6 is next. Real Hindi keyboard, screen-reader,
device/browser matrix, full resource measurement and upstream Phase 0/release
qualification remain open. Projects remain Phase 7, first after v1, and will
group nested notes and meetings.
