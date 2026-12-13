# Transfer and APIs

English | [简体中文](TRANSFER.zh-CN.md)

[Documentation index](README.md) · [Project README](../README.md)

## Using the UI

- Expand folders in the left Explorer and click a file to open it in a tab. Use the **File list** tab for breadcrumbs, search, sorting, pagination, and batch actions. Search covers all files and shows full paths. Clearing it restores the current directory. The URL's `dir` preserves the location through reloads and history. When a directory disappears, the list falls back to a surviving parent. On narrow screens, use the **Explorer** button to show the sidebar.
- Search waits briefly after typing. The previous results stay visible with file actions unavailable until the new results arrive. On narrow screens, the directory and search controls appear before disk statistics. Select the available-space summary to expand the statistics.
- File lists refresh 3 seconds after each request; disk information refreshes independently every 15 seconds. Updates retain data and filters, pause during deletion confirmation/requests and previews/editing, and skip selected text. Hidden pages cancel background requests and refresh when visible. Failures retain data and action feedback; manual refresh and successful edits/deletions refresh both resources.
- File previews open in the workspace and support images, UTF-8 text, Excel sheets, PDFs, and browser-supported media, with a download fallback. Keep several tabs open and switch between them while independently editing text or spreadsheets. Closing a tab with unsaved edits asks for confirmation. Use Escape in the preview, or Delete on a focused file tab, to close it. Clipboard images open in a dialog and pause automatic updates while open.
- File and clipboard images support zoom buttons, wheel/pinch zoom, dragging, fit-to-window and actual size. Double-click toggles fit and actual size; focus the image area to use +/−, arrow keys, 0 (fit), or 1 (actual size). Media failures check for expired authentication; PDF availability is checked before opening the browser viewer. PDF rendering and media codecs still depend on the browser.
- If login expires during an upload, the queue pauses and resumes from the original session after unlocking on the same page. Signing out with unfinished uploads requires confirmation. The server revokes access immediately and asynchronously releases that browser's unfinished uploads. The browser clears its queue after logout. Browser refresh or server restart requires a new upload.
- Navigation and active uploads stay available if a page fails to load. After a batch completes, **Upload more files** opens the file picker. The selected files are queued as a new batch. Canceling the picker keeps the completed entries.
- Select files/folders to download a ZIP or delete them. Select current page covers at most 20 entries; directory, search, sort, page changes, and manual refresh clear selection. Selection pauses polling. Deletion confirms count, names, and recursive scope; cancellation keeps the selection, and partial failures retain failed items for retry.

## Authentication

All endpoints use `/api`. With password protection enabled, file, upload, disk, and clipboard endpoints require a session; browser mutations also pass same-origin checks. See [access configuration](CONFIGURATION.md#access-password) for cookies, proxy settings, and login limits.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/auth/status` | Return `enabled` and `authenticated` |
| POST | `/api/auth/login` | Send `{"password":"<password>"}` to obtain session and upload-owner cookies |
| POST | `/api/auth/logout` | Revoke access, clear both cookies, and schedule cleanup of uploads owned by this browser |

## Upload and File APIs

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/api/upload/init` | Initialize an upload |
| POST | `/api/upload/chunk` | Upload a chunk |
| GET | `/api/upload/status/:session_id` | Query progress or a completion receipt |
| POST | `/api/upload/complete` | Validate and publish the file |
| POST | `/api/upload/cancel` | Cancel and clean up a session |
| GET | `/api/files` | List files |
| GET | `/api/files/*filename` | Download or preview; supports Range |
| PUT | `/api/files/*filename` | Save text with a version check |
| GET | `/api/text-saves/:operation_id?filename=file.txt` | Confirm a text save operation |
| PUT | `/api/spreadsheets/*filename` | Save XLSX cell changes with a version check |
| GET | `/api/spreadsheet-saves/:operation_id?filename=book.xlsx` | Confirm a spreadsheet save operation |
| GET | `/api/disk-info` | Get disk information |
| GET | `/api/batch-download?path=a&path=docs` | Stream selected files/folders as ZIP |
| POST | `/api/file-change` | Create a folder or text file, rename or move one regular file |
| POST | `/api/batch-delete` | Delete a selection with per-item results |

URL-encode paths and query parameters in URLs; send literal paths in JSON bodies. Download headers encode international filenames and retain Range support.

### File queries

`GET /api/files` returns server-paginated data. Omit `view` or set it to `browser`; other values return `400 INVALID_FILE_QUERY`. Query parameters are `dir` (relative directory, default root), `q` (case-insensitive full-path search, up to 1024 bytes), `sort` (default `mtime_desc`), `page` (positive integer, default 1), and `page_size` (1–100, default 20). Sort options are `mtime_asc`, `mtime_desc`, `size_asc`, `size_desc`, `name_asc`, and `name_desc`.

For example, `/api/files?dir=docs&page=2&page_size=20` returns direct children of `docs`, folders first; search spans all directories. Names sort case-insensitively with full-path tie breaking, independent of browser locale. Missing directories fall back to surviving parents; out-of-range pages clamp to the last page.

Required response fields are `files` (`name`, `size`, `size_display`, `mtime`, `folder`, `label`), resolved `directory`, matched `total` and `folder_count`, global `total_files` and `total_size_display`, and `page`, `page_size`, `total_pages`. Timestamps use RFC3339 with timezone offsets; the UI displays local time.

Fetch disk information separately through `GET /api/disk-info`: total, used, and free values/displays, `disk_pct`, `disk_pct_warning`, and upload totals.

Listings use `Cache-Control: no-store` and query-specific ETags. Send `If-None-Match` for the same query; unchanged content returns an empty `304`. Reuse only accepted validators; manual refresh sends `refresh=1` to revalidate the scan cache and fetch full data. Unchanged scans back off from 2 seconds to at most 30 seconds; changed scans reset to 2 seconds. Uploads, edits, and deletions invalidate caches immediately. External changes appear on the next scan (up to 30 seconds plus polling/scan time); explicit refresh bypasses that wait. Disk changes do not affect ETags. See [cache architecture](ARCHITECTURE.md#queries-and-http-responses).

### Creating, renaming and moving

Use **New folder** or **New text file** beside the current path. Empty folders remain visible. Creating a text file opens the editor immediately. Keep the default .txt extension or use another supported text extension. Use the pencil or folder arrow on a file row to rename it or choose a destination and select **Move here**. Save or close affected drafts first.

Send JSON to `POST /api/file-change` (64 KiB maximum). Use relative paths with forward slashes and an empty directory string for the root. Success returns the final relative path in `name` and invalidates the listing.

| action | Other fields |
| --- | --- |
| `folder`, `text` | `directory` and a single-component `name` |
| `rename` | `source`, its current `delete_version` from the listing and the new `name` |
| `move` | `source`, its current `delete_version` and an existing destination `directory` |

A changed source or occupied destination returns 409. Moving and renaming use a hard link on the same filesystem before removing the old path. If removal fails, `MOVE_INCOMPLETE` asks you to check both paths.

### Bulk operations

All deletion uses `POST /api/batch-delete`, including a single item. Each entry has `path`, `folder`, and an optional `delete_version`. Copy the opaque version from the selected row of `GET /api/files`. The browser submits the version it captured when selecting the row or opening its confirmation. Clients that omit the field retain path-and-type deletion. The limits are 100 entries and a 512 KiB body. Invalid paths, malformed supplied versions, or duplicate entries return `400 INVALID_FILE_SELECTION` before any deletion.

Valid requests return HTTP `200` with a `results` array. Each item contains `path` and `deleted`, and failed items add `code` and `error`. Check each `deleted` flag even for a single item. Missing entries use `FILE_INACCESSIBLE`. A changed type or mismatched version returns `SELECTION_CHANGED`. Refresh, select the current item, and confirm again. Folders containing unfinished uploads return `FOLDER_BUSY`. Unrelated items continue. Versions are specific to one service instance and become invalid on restart.

`folder: true` recursively deletes the directory and its contents when deletion begins, including children added after selection. The version identifies the directory itself. A child explicitly selected with its own version keeps its guard even when its parent is selected. A conflict on such a child or its recreation before parent admission blocks that recursive parent. Symlinks and special entries fail that item and are never followed. Neither batches nor individual recursive deletions are atomic. Refresh to inspect failures before retrying. Deletion has no fixed frontend timeout, and the UI offers Stop deletion. Cancellation preserves changes already made. Transport failures or interruption trigger a background list/disk resync and an unconfirmed-result warning. If resync fails, displayed data is retained.

At most two recursive folder deletions run concurrently; excess items return `DELETION_BUSY` while the batch HTTP status remains 200. Deleting paths are reserved: overlapping upload initialization or text saves return `409 PATH_BUSY`, and deletion items return `PATH_BUSY`. Unrelated paths remain usable; cancellation or failure releases reservations.

### Folder ZIP downloads

`GET /api/batch-download?path=a.txt&path=docs` selects 1–100 files or folders inside uploads; use the same endpoint for one folder. Query strings are limited to 64 KiB; selecting the upload root is unsupported. All top-level paths are validated before the response starts.

Archives are named `files.zip` and retain full upload-relative paths, deduplicating parent/child overlap. Folders include their hierarchy regardless of search or pagination, including existing empty subdirectories. Symlinks and special entries are not followed or archived.

ZIPs stream directly without temporary archives, Range support, or source snapshots. Avoid changing source files during download; read failures/disconnects abort the stream and require a retry. At most two ZIPs run concurrently and also consume the shared 32 download slots; excess requests return `429`.

### File preview

`GET /api/files/*filename?preview=info` returns `kind` (`text`, `image`, `pdf`, `audio`, `video`, or `spreadsheet`), `mime_type`, and `text`; text and spreadsheets also include `version`. Text is limited to 1 MiB (413 when exceeded); unsupported types/encodings return 415. HTML, SVG, and code render as plain text without execution.

`?preview=1` serves supported content inline with Range. Both modes reuse download authentication/path checks and disable caching.

Failed metadata/media loads offer an in-place Retry action. Media errors distinguish network/timeouts, missing files, unsupported formats or damaged content, server busy responses, and other server failures. Native media errors trigger a bounded one-byte probe to check HTTP/authentication status; an unloaded viewer also triggers this check after 30 seconds. Each probe has a 15-second timeout and is cancelled when its attempt closes. Retry recreates the viewer and resets image zoom.

Audio detection includes MP3 frame headers without ID3 tags and M4A audio brands; extensions alone never authorize inline content. Playback still requires a browser-supported codec.

### Text editing

Send `PUT /api/files/*filename` with `{"text":"new content","version":"<preview version>"}`. Success returns the new `version`; a missing version returns 428, changed contents 409, and a deleted file 404. Conflicts retain drafts and offer no forced overwrite.

Browser text saves also send a canonical UUID `operation_id` and receive `{"status":"saved","version":"<saved version>"}`. `GET /api/text-saves/:operation_id?filename=<encoded path>` returns `pending`, `saved` with `version`, or `unknown`; responses disable caching. Identical retries return the original receipt without rewriting, even after later edits or deletion. Reusing the identifier for another save kind, path, base version, or payload returns 409 `TEXT_OPERATION_CONFLICT`. Text and spreadsheet saves share at most 256 in-memory receipts for up to one hour, with completed receipts subject to eviction; restarts lose receipts, so unknown does not prove failure and retries must keep the original version and content. Legacy clients omitting the identifier retain the version-only response.

After a transient failure the browser checks status once and retains the immutable operation and draft across authentication recovery. Until confirmed, editing is locked and Confirm save result checks or retries that operation. Once the save is confirmed, preview failures retry only loading; later changes are shown with an explicit notice. Discarding a draft does not undo a completed save. Drafts remain in memory and do not survive browser reloads.

While text edits are pending, Copy draft and Export draft provide a backup of the complete editor text; the downloaded UTF-8 file is named `<basename>.draft.txt`. Clipboard denial or unavailable clipboard support reveals a selected read-only textarea for manual copying. Compare latest content reads a separate snapshot and displays the original text, local draft, and latest server text side by side (stacked on phones). It preserves the draft and original version, including after conflicts, and performs no automatic merge or overwrite. Changing the draft hides stale comparisons. Comparison requests are cancelled on close, and failures retain the draft and backup actions.

`Ctrl+S` or `Cmd+S` inside an active text or spreadsheet editor performs the same save/confirmation action as its button. It prevents the browser's Save Page action while editing and respects pending confirmations, busy state, validation, version conflicts, and unsaved-change prompts; repeated keydown events do not start extra saves.

Edits support UTF-8 text up to 1 MiB after encoding, including BOM and line endings. Saves preserve BOM, permissions, and the original first newline style (LF, CRLF, or CR); unchanged text preserves all original bytes. Replacement is atomic, with version checks serialized against in-service edits/deletes. Use one server per data directory and avoid external writes during saves.

Unsaved edits require confirmation before discarding or navigating; navigation waits for pending saves. Failed saves retain drafts. Expired-session drafts remain in page memory and reopen after unlocking with their original version. Refreshing/closing warns about unsaved changes but does not persist drafts.

### Excel preview and editing

XLSX previews return `kind: "spreadsheet"`, an SHA-256 `version` of the original bytes, and `sheets`. Each sheet has `name`, `rows`, `columns`, `read_only`, and sparse `cells` keyed by A1 coordinates. Cells contain formatted `value`, editable `raw`, `type` (`text`, `number`, `boolean`, or `readonly`), and optional `formula`. Switch sheets and browse 25 rows per page; select a cell or enter an address through CV2000 to edit existing or blank cells. Memoized rows and cells reuse unaffected grid content during edits; changes are indexed by row and cell instead of scanning all changes for each cell.

Send `PUT /api/spreadsheets/*filename` with `{"version":"<original version>","changes":[{"sheet":"Sheet1","cell":"B2","type":"number","value":"23.5"}]}`. Values are strings: `text`, finite decimal `number`, `boolean` (`"true"`/`"false"`), or `clear` (empty value). Text starting with `=` remains literal, and text identifiers retain leading zeros. Numeric edits use raw values and preserve number formats, so dates may be edited as Excel serial numbers. Formula/error/ISO-date cells are read-only. Sheets with merges are preview-only; protection, array formulas, or dynamic-array metadata make the entire workbook preview-only. Legacy XLS, encrypted files, macros and digital signatures are unsupported.

Limits: 10 MiB file, 32 MiB uncompressed, 2000 ZIP entries, 20 sheets, 2000 rows/100 columns per sheet, 20000 stored cells, 100000 total rectangular grid positions (sum of each sheet's used row count × maximum used column count), and 2 MiB combined raw/formatted/formula text. Exceeded limits reject the workbook without truncation. Saves accept at most 100 distinct cells, 16 KiB per value, and a 512 KiB JSON body. At most two spreadsheet operations run concurrently per service instance; excess returns 429. Operations observe request cancellation.

Before a new save, the browser checks the UTF-8 byte length of the exact JSON request body, including the version, operation ID, changes, and JSON escaping. An oversized draft stays editable. Shorten some values or undo some changes to re-enable both the save button and keyboard shortcut. Retrying an unconfirmed save uses the original request body.

Excelize modifies the original workbook outside mutation locks. The server validates the serialized result, then rechecks the version under the shared file coordinator before atomic replacement. All changes succeed together or leave the original untouched; deleted files are not recreated. Success returns the complete updated preview/version; stale versions return 409 `TEXT_CONFLICT`, missing versions 428, invalid edits 400, unsupported workbooks 415 and exceeded limits 413. Permissions and tested unrelated workbook content are retained, but this basic value editor does not render charts/full layout or guarantee round-trip fidelity for every Excel feature. Download a backup before editing complex files. Formulas are not evaluated here; saved workbooks request recalculation when opened in Excel, so cached results may remain stale until then.

Spreadsheet drafts share text editing's discard confirmation, navigation blocking, pending-save protection, and in-memory recovery after authentication expires, retaining the original version. Failed saves retain edits; conflict recovery requires reloading after copying changes to keep. Refreshes do not persist drafts.

The change list shows each worksheet/address, previous raw value, new typed value, and individual undo. Clicking an entry switches sheets/pages, scrolls to the cell and focuses it. Entering a valid address also changes pages and scrolls horizontally, including blank cells outside the currently used area. All values are rendered as text.

Browser saves additionally send a canonical UUID `operation_id`. Their response is `{"status":"saved","version":"<saved version>","preview":{...}}`; an identical retry returns only the original status/version. Reusing an identifier for a different path, base version or payload returns 409 `SPREADSHEET_OPERATION_CONFLICT`. Publication and receipt recording share the file mutation lock. Replays never overwrite later edits or recreate deleted files. Requests omitting `operation_id` retain the legacy complete-preview response.

`GET /api/spreadsheet-saves/:operation_id?filename=<encoded path>` returns `status: "pending"`, `"saved"` (with `version`), or `"unknown"`, with no caching. Text and spreadsheet saves together retain at most 256 small receipts for up to one hour, evicting the oldest completed receipt when full; pending operations are not evicted. Receipts contain no text/workbook/cell payloads and are lost on restart. Unknown does not prove failure: retry only the original operation, changes and base version. If the receipt was lost and the source changed, the original version check still rejects the retry with a conflict.

After a transient write failure, the browser checks status once. Until confirmed, the original operation and edits remain in the typed in-memory spreadsheet draft, editing/undo are locked, and Confirm save result checks or retries the same operation. A confirmed receipt followed by a preview failure retries only preview loading. If the latest preview has a different version, the UI reports a later change instead of presenting it as the result of this save. Explicitly discarding an uncertain draft warns that it does not roll back a server-side save.

Spreadsheet draft copying/exporting produces a JSON change list (`<basename>.draft.json`), with `format: "gothrough-spreadsheet-draft"`, `format_version: 1`, `filename`, `base_version`, typed `changes`, and an optional pending `operation`. This is a backup for manual recovery, not an XLSX workbook or an automatic import feature. Comparison shows original, draft, and latest values only for edited cells; missing sheets are identified without changing the draft or base version. It is a value comparison, not a full workbook or formatting diff. When a grid cell has focus, arrow keys move within A1–CV2000 and update page, scroll, and focus together. Enter opens the focused writable cell's editor. Arrow keys inside the textarea retain normal text editing behavior; formula/protected cells and uncertain saves retain their editing restrictions.

## Clipboard API

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/clipboard` | Return newest-first `entries` |
| POST | `/api/clipboard` | Publish text: `{"text":"shared content"}` |
| DELETE | `/api/clipboard/:id` | Delete one entry |
| DELETE | `/api/clipboard` | Clear all entries |
| GET | `/api/clipboard/image-config` | Get image availability and limits |
| POST | `/api/clipboard/image` | Publish PNG/JPEG using multipart field `image` |
| GET | `/api/clipboard/:id/image` | Original PNG; `?download=1` downloads, `?thumbnail=1` serves a thumbnail |

Publication returns the created entry with `id`, `created_at`, and an explicit `type` (`text` or `image`). Text entries contain `text`; image entries contain `image` metadata. The latest 100 entries are retained; each text entry supports 65,536 UTF-8 bytes. Responses use `Cache-Control: no-store`; lists support ETag/`If-None-Match` and empty `304` responses.

PNG thumbnails have a maximum edge of 320 pixels; copying/downloading uses originals. Thumbnail caches are released on deletion/eviction and rebuilt after restart. See [image configuration](CONFIGURATION.md#image-clipboard) for limits, persistence, and recovery.

When the browser lacks the clipboard-writing API, the history shows a manual copy action for text and open/download actions for images. If clipboard storage fails to initialize, all clipboard endpoints return `503 CLIPBOARD_UNAVAILABLE` with no caching. File endpoints remain available.

When existing clipboard history omits text entry types, the server normalizes them to `type: "text"` in memory without rewriting history at startup. The next normal mutation saves explicit types. IDs, contents, and creation times are preserved; responses always include explicit types.

## Upload Flow

1. Initialize with a filename, size, and optional `relative_path`, obtaining a session and chunk size.
2. Send chunks as `application/octet-stream`, with `session_id` and zero-based `chunk_index` query parameters. Multipart chunks are unsupported and return `415 UNSUPPORTED_UPLOAD_TYPE`; always use the initialization response's `chunk_size`.
3. After all chunks, call completion to validate size/completeness and publish. Use cancellation to abandon the session.

Example JSON bodies and selected response fields (`<UUID>` is the returned session ID):

| Operation | Request body | Response fields |
| --- | --- | --- |
| Initialize `note.txt` | `{"filename":"note.txt","total_size":5}` | `{"session_id":"<UUID>","chunk_size":8388608,"total_chunks":1,"final_filename":"note.txt"}` |
| Complete | `{"session_id":"<UUID>"}` | `{"status":"success","saved_filename":"note.txt","size":5}` |

The frontend retries transient failures at most twice with backoff and `Retry-After`; waits above 60 seconds stop automatic retries. Permanent request/storage errors fail immediately, and cancellation interrupts waits. Chunk and completion requests have no frontend timeout.

Completion is idempotent: up to 4096 receipts survive for up to one hour, retaining no payload/chunk maps. Repeating completion or status queries returns the original filename/size with `status: "success"`, even if the file was later deleted; it never recreates the file. Receipts are lost on restart.

After a transient completion failure, the frontend checks status before retrying. When the result is uncertain, manual retry confirms the original session. A `400 MISSING_CHUNKS` response with valid `missing_chunks` IDs prompts one automatic repair pass in the same session. If the server still reports missing chunks, the user can retry that session. After reauthentication, an interrupted transfer queries `received_chunks` and sends the remaining chunks. If a completion receipt expired or the server restarted, check the file list before starting again.

Folder uploads use `relative_path` (for example `docs/photos/image.jpg`). Empty folders are omitted and conflicting names are renamed without overwrite.

## Limits and Errors

JSON mutations (login, upload initialization/completion/cancellation, text editing, clipboard text, and batch deletion) reject unknown fields and require exactly one JSON value. Trailing whitespace is allowed within the body limit; extra JSON or malformed trailing content is rejected before mutation. Login bodies are limited to 2 KiB and return 413 when exceeded. Upload initialization requires an explicit integer `total_size` from 0 to 1 TiB: missing or `null` is invalid, while `0` uploads an empty file.

| Item | Limit or behavior |
| --- | --- |
| Default transport | 8 MiB chunks; frontend runs 3 chunks/file and 2 files concurrently |
| File size | Up to 1 TiB |
| Upload JSON | Init: 64 KiB body, original filename up to 4096 UTF-8 bytes. Complete/cancel: 1 KiB body, canonical UUID |
| Server capacity | 16 concurrent chunks and 1024 active sessions; excess returns 429 |
| Relative paths | At most 32 components/4096 bytes; sanitized components up to 200 UTF-8 bytes including extension/conflict suffix |
| Path checks | Reject absolute paths, traversal, and symlinks; invalid path: 400, parent conflict: 409 |
| Storage | Temp and published files share a filesystem with hard-link support; init checks free space without reserving it |
| Storage errors | Space/quota exhaustion: 507, permission: 403, read-only: 503 |
| Session expiration | Every 5 minutes, release sessions idle for over 24 hours; skip active writes |
| Directory cleanup | Failed init, cancellation, expiry, and deletion remove only empty service-created ancestors; preserve pre-existing/active directories |
| Restarts | Sessions are in memory; startup clears temporary uploads, with no resume |
| Downloads | Files/previews/clipboard images share 32 slots (429 when full); 30-second write-idle deadline, refreshed on progress, without a fixed total duration |

Error responses provide stable `code` and public `error` fields. Use `X-Request-ID` to find the full cause in [server logs](LOGGING.md#troubleshooting).

Deletion maps permission failures to `STORAGE_PERMISSION` (403), read-only storage to `STORAGE_READ_ONLY` (503), and space/quota exhaustion to `STORAGE_FULL` (507). Batch failures carry codes inside their per-item results while the valid batch request still returns 200. Unknown failures retain operation-specific fallback codes and never expose filesystem details.
