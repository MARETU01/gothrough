# Architecture

English | [简体中文](ARCHITECTURE.zh-CN.md)

[Documentation index](README.md) · [Project README](../README.md)

## Responsibilities

| Location | Responsibility |
| --- | --- |
| `cmd/main.go` | Compose dependencies, run HTTP and cleanup, handle shutdown |
| `internal/config/`, `internal/app/storage.go` | Validate settings, then prepare instance-local storage |
| `internal/router/` | Routes, authentication, and middleware |
| `internal/handler/upload.go` | Upload HTTP protocol and request admission |
| `internal/handler/file_handler.go`, `files.go`, `edit.go`, `selection.go` | File HTTP responses, previews, streaming, and JSON/ETag caching |
| `internal/service/file_service.go` | Coordinate file mutations and shared state |
| `internal/service/upload_session.go`, `completion.go` | Upload sessions, chunks, receipts, and resource release |
| `internal/service/files.go`, `text.go`, `folder*.go`, `selection*.go` | Confined file operations, editing, directory management, and ZIP generation |
| `internal/service/spreadsheet.go` | Bounded XLSX parsing, typed cell changes, and versioned atomic publication using the shared file coordinator |
| `internal/service/save_operation.go`, `spreadsheet_save.go`, `text.go` | Shared bounded receipts and idempotent text/spreadsheet saves under the file mutation coordinator |
| `internal/service/file_listing.go`, `file_browser.go` | Listing generations, directory queries, and disk information |
| `internal/service/clipboard*.go` | Clipboard history, images, and persistence |
| `internal/utils/` | Filename, disk, and platform filesystem operations |
| `frontend/src/features/upload/` | Task state and transfer protocol, independent of React and localization |
| `frontend/src/hooks/useUploadQueue.ts` | Queue scheduling, React snapshots, timing, lifecycle, and notices |

## Startup and Storage

Startup follows `config.Load → app.PrepareStorage → services → handlers → router`. After validating configuration and certificates, bind TCP and any enabled HTTP/3 UDP port before preparing storage. `PrepareStorage` acquires the data root's exclusive OS lock before checking storage and cleaning temporary uploads. The application holds the lock through shutdown. Clipboard initialization is independent of file storage. If it fails, only clipboard routes return `503 CLIPBOARD_UNAVAILABLE`.

Startup verifies the configured data path and its fixed upload directories against opened handles. The hard-link probe and temporary cleanup use those handles. On Linux, cleanup also checks the mount ID of each directory it enters. The application passes the same directory handles to the file and clipboard services so path replacement cannot detach their storage from the directory lock.

HTTPS and HTTP/3 share a loaded certificate and one router instance, including session state and request limits. UDP inherits the actual TCP address by default. When a UDP host is set explicitly, the TCP server checks listener coverage before advertising HTTP/3. Both servers begin graceful shutdown together and share the same 30-second deadline before service and storage cleanup. [HTTP/3 configuration](CONFIGURATION.md#http3)

After HTTP startup, embedded builds can ask the operating system to open the web interface. The launcher runs independently of HTTP requests. A launcher startup failure generates a `server.browser_open_failed` warning, and the HTTP service remains available. [Browser launch settings](CONFIGURATION.md#opening-the-browser-on-startup)

Services own path validation, `os.Root` confinement, and regular-file checks. Download handlers call the service's `OpenFile`, close its handle, and handle headers, Range, and previews. Upload and file handlers share one `FileService` so publication, reservations, editing, deletion, and directory cleanup remain coordinated.

On Unix, regular-file reads open with `O_NONBLOCK` and check the type on the returned handle. A FIFO therefore cannot hold a download slot while waiting for a writer. Ordinary file reads and Range responses retain their existing behavior.

## Locks and Resource Release

Requests check session expiry under a read lock. Login and logout update sessions and upload owners together under the write lock. The login rate limiter has its own lock. Every five minutes the upload cleanup task also removes expired sessions, expired upload owners and idle rate-limit entries. A login that needs space in a full table reclaims expired records immediately. Session expiry alone leaves the upload owner available for reauthentication.

Completion, cancellation, and expiration share resource release. The lock order, when nested, is `session.lifecycle → FileService.mu → session.mu/listingMu`; chunk writers use `lifecycle.RLock → block lock → session.mu`. Lookups release the service lock before taking a lifecycle lock. A separate scan lock serializes directory walks. Upload publication and expiration can proceed while a scan walks the tree. Expiration copies references under the service lock, then uses `lifecycle.TryLock` to skip active transfers.

Recursive deletion reserves paths under the same `FileService.mu`, scans/removes descendants outside the lock, and reacquires it for final removal and ancestor cleanup. At most two folders are processed concurrently. Upload initialization, text saves, other deletions, and cleanup consult those reservations; overlapping paths are excluded while unrelated paths proceed. Cancellation/failure releases reservations; path checks and `os.Root` confinement remain intact.

Conditional deletion checks the selected object's version under `FileService.mu` before removing the file or reserving its directory. Publication records a revision for the exact path spelling under `listingMu`. Scans that overlap a publication are discarded before they enter the cache. Versions include device and inode on Linux, macOS, and FreeBSD and volume and file ID on Windows. Recursive deletion matches guarded descendants to the opened parent by filesystem identity, including spelling aliases. The service lock coordinates requests within one instance. Concurrent writes from other processes remain outside that guarantee.

## Queries and HTTP Responses

Services return typed data and a listing generation. `ListingSnapshot` retains an immutable generation without copying entries; `Data()` returns an isolated copy. Unchanged scans retain the generation and progressively back off from 2 seconds to a maximum 30-second interval. Changes and mutation invalidation reset the interval; explicit refresh revalidates immediately without discarding an unchanged generation. No background scan workers are created. Browser queries cache at most 32 pages, retaining only page entries.

`FileHandler` caches JSON and query-specific ETags. Hits skip data materialization; misses encode and hash outside the cache lock. Concurrent misses may duplicate encoding, but old generations cannot overwrite newer cached responses. Validators depend on query and content, so unchanged responses retain their ETag across cache invalidation. Deletion versions use metadata from the scan and are computed for returned rows. They require no file-content reads.

Scans retain native modification times for listing and directory sorting, avoiding repeated RFC3339 parsing inside comparators while preserving HTTP timestamp fields. Disk requests read cached file count/total bytes and query disk space without copying the full file list.

Handlers share storage-error mapping in `errors.go`, with operation-specific fallback codes/messages; full causes stay in logs. Fixed upload limits belong to `service/limits.go`, request body limits to HTTP handlers, and deployment settings to `config/`.

See [Transfer and APIs](TRANSFER.md) for wire formats, limits, and recovery rules.

## Frontend State

The SPA requests the initial language dictionary and access status concurrently. It renders after translations are ready, and the access gate mounts protected routes after the server confirms access. If the initial access check fails, the retry action sends a fresh request.

The file workspace loads Explorer branches on expansion through the paginated browser API. Only the active file tab mounts a preview. The draft provider indexes drafts by full file path and retains their original versions and save attempts through tab switches and authentication expiry. The workspace blocks navigation away from the Files page while a draft or save is pending.

`SpreadsheetPreview` loads on demand in a file tab and renders paginated value grids. XLSX parsing and serialization run outside mutation locks with instance-local admission. Publication acquires `FileService.mu` then `listingMu` and rechecks the source version before replacement. Protocol and limits are documented in the transfer guide.

`SpreadsheetGrid` memoizes rows/cells and indexes changes by row and address. `MediaPreview` owns cancellable diagnostic probes and resets viewer state for each retry. Text and spreadsheet drafts retain immutable save attempts; both share receipt storage and publication coordination while keeping their own preview-loading UI.

Editor drafts distinguish text from spreadsheet data; spreadsheet drafts retain typed changes and the immutable save attempt instead of JSON encoded into text. The change list and address field drive page/scroll/focus updates. Atomic workbook publication records a bounded receipt under the same mutation lock; uncertain saves retain the original identifier/version/payload across authentication recovery. Receipt confirmation and subsequent preview loading are separate, so later edits or preview failures cannot trigger another publication.

The file page shares duplicate-request prevention, per-item result handling, and background resync for single and bulk deletion. Resync failures retain completed-action feedback. Long deletions have an AbortController, no fixed frontend timeout, and an explicit stop action; leaving the page aborts the request. Unconfirmed results trigger background resync without assuming rollback.

The upload Provider lives outside the router. The layout catches page-loading errors around its outlet so navigation and transfers remain available. The queue and engine share `UploadTask`; consumers read its fields and collections, while named lifecycle operations update related fields and notify together. Byte progress is throttled, acknowledgements notify immediately, and clock/speed samples are batched for React snapshots.

The queue lives above the access gate. Authentication expiry aborts active requests and pauses scheduling while keeping the original files and session IDs. Unlocking reconciles active transfers against server chunk state and resumes scheduling. Explicit logout revokes the browser's access token and cancels its upload owner context. This schedules cleanup through the existing lifecycle path and wakes blocked chunk reads through transport deadlines. Requests already admitted still carry the owner context, including an initialization whose response arrives after logout. Once the server has published a file, the completion receipt stays available. The browser clears its queue on successful logout. Uncertain completion retries the original session. A definitive missing-chunk response allows one repair pass per attempt. See [frontend development](../frontend/README.md) and [transfer](TRANSFER.md).
