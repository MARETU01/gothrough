# GoThrough Frontend

English | [简体中文](README.zh-CN.md)

[Documentation index](../docs/README.md) · [Project README](../README.md)

React, TypeScript, and Vite frontend with upload, file list, and shared clipboard pages.

## Development and Checks

See the [build requirements](../docs/DEVELOPMENT.md#requirements). Start `go run ./cmd` from the project root, then run these commands from `frontend`:

```sh
pnpm install --frozen-lockfile
pnpm run dev
```

[`pnpm-workspace.yaml`](pnpm-workspace.yaml) configures exact versions for direct dependencies. When updating dependencies, update both `package.json` and `pnpm-lock.yaml`.

API services use Ky with automatic retries disabled. Chunk uploads use an XMLHttpRequest transport through Ky so progress and cancellation work on ordinary HTTP connections. The upload service and engine manage retries and confirm completion against the existing session.

Vite proxies `/api` to `http://127.0.0.1:9815` by default; see the [development proxy configuration](../docs/CONFIGURATION.md#frontend-development-proxy) to change it. The default release embeds the frontend in Go and needs no additional proxy. Separate frontend deployments require an `/api` reverse proxy and page route fallback.

```sh
pnpm test
pnpm run build
pnpm run lint
```

Tests use Vitest with the `vmThreads` pool, jsdom, and React Testing Library. See [checks and CI](../docs/DEVELOPMENT.md#checks-and-continuous-integration) for project-wide validation.

## Code Entry Points

| Path | Responsibility |
| --- | --- |
| `src/pages/`, `src/router.tsx` | Pages and routing |
| `src/config/features.ts` | Shared feature definitions for lazy routes, navigation entries, and home cards |
| `src/contexts/UploadQueueProvider.tsx` | Application-level queue that survives in-app navigation and session expiry |
| `src/hooks/useUploadQueue.ts` | Queue scheduling, React snapshots, clocks, and page lifecycle |
| `src/features/upload/task.ts` | Own task mutations and notifications; expose read-only state and progress collections |
| `src/features/upload/engine.ts` | Single-file protocol, chunk concurrency, retries, and completion without React |
| `src/hooks/useRemoteData.ts`, `useAutoRefresh.ts` | Loading, background refresh, stale responses, and request cancellation |
| `src/services/` | API calls and error presentation; transport cancellation lives in `src/utils/cancellation.ts` |
| `src/config/` | Upload settings and clipboard refresh interval |
| `src/i18n/` | Translation resources, language detection, and message descriptors |
| `src/components/`, `src/styles/` | Shared components and styles |
| `src/components/SpreadsheetPreview.tsx` | Lazy XLSX value preview/editor, sheet switching, row pagination, and cell drafts using `EditorDraftProvider` |
| `src/components/SpreadsheetGrid.tsx` | Memoized rows/cells and indexed changes for grid updates |
| `src/components/DraftRecovery.tsx` | Draft copying/export, manual clipboard fallback, and cancellable comparison snapshots that preserve the editor's base version |
| `src/components/FilePreview.tsx`, `MediaPreview.tsx` | Text save confirmation with recoverable drafts, cancellable media diagnostics, and in-place preview retry |

Add features to `src/config/features.ts` and the Go SPA fallback allowlist in `internal/router/web.go`; shared definitions store translation keys. Update uploads through named `UploadTask` methods; the task and engine have no React or localization runtime dependencies. See [state ownership](../docs/ARCHITECTURE.md#frontend-state).

Requests, responses, and recovery rules belong to [Transfer and APIs](../docs/TRANSFER.md). Pages call `src/services/`; tests use server-paginated responses.

The shared `Select` uses a native form control. Browsers that support customizable select apply the shared picker styles. Other browsers use their system picker.

The home and feature pages share the same spacing below navigation at each viewport size. Upload, Files, and Clipboard share `PageHeader` and the content panel styles. The Files panel can expand further to accommodate the Explorer, tabs, and file list. The root layout applies that width to the loading and error states as well.

The Files page has a collapsible Explorer and a tab area for the file list and previews. The file list uses cards when its panel is at most 870 px wide and a table when there is more room. Disk statistics start collapsed at viewport widths up to 600 px and in short landscape viewports. Browser tests cover tabbed drafts, both list layouts, narrow clipboard layouts, Chinese and English labels, and deletion confirmation.

## Browser workflow tests

After installing frontend dependencies, install the browsers and run the tests.

```sh
pnpm exec playwright install chromium webkit
pnpm run test:e2e
```

Run these commands in `frontend`. Playwright starts an isolated Go API on port 19815 and Vite on 5183; neither port may already be in use. It builds a test executable and writes disposable configuration and data under ignored `.e2e-runtime/`, without loading local deployment configuration or inheriting `GOTHROUGH_*` overrides. Test output and failure traces go to ignored `test-results/`. Stop test processes before removing these generated directories.

Desktop Chromium runs the full suite. Mobile Chromium and mobile-size WebKit run the cases that exercise browser behavior, including compact layouts, touch gestures, previews, upload recovery, and downloads. Use the `@desktop-only` tag for scenarios that only need desktop coverage. Mobile runs use browser emulation.

CI installs the Chromium headless shell, WebKit, and their system dependencies. Browser workflows run separately from the Vitest checks in `make test`.

## Internationalization

The frontend uses `i18next` and `react-i18next` with Simplified Chinese and English. Follow these translation conventions.

- `src/i18n/index.ts`: initialization, language detection, persistence, and HTML `lang` synchronization.
- `src/i18n/locales/zh-CN.json`, `en.json`: translation resources bundled with the app.
- `src/i18n/messages.ts`: message descriptors translated at render time.

Use `useTranslation()` in components to obtain `t`. Static text uses the Chinese source as its key, such as `t('上传文件')`. Translate sentences containing parameters as a whole with named keys, such as `t('files.deleted', { name })`, using `{{name}}` interpolation in dictionaries. English counts use `_one` and `_other` plural forms.

Do not translate at module initialization. Store upload status, API errors, and success notices with `message(key, values)`, then call `translateMessage()` when rendering so existing notices follow language changes.

API errors retain `error` and provide a stable `code`. `apiErrorDescriptor()` prefers the `errors.<code>` translation and falls back to the original error for unknown codes. Add translations in both languages when introducing an error code.

To add a language:

1. Add a language JSON file with matching keys and interpolation parameters.
2. Register its resources, supported language, and detection rules in `src/i18n/index.ts`.
3. Add an option using the language's own name in `src/components/LanguageSwitcher.tsx`.
4. Run the tests, build, and lint commands above. Regular tests use Chinese; language switching has separate coverage.
