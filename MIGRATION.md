# Structural Refactor — Migration List

Every file created, moved, renamed, or deleted in the 8-change structural
refactor, with the reason. Build, `go vet`, `CGO_ENABLED=0` build, and the full
unit + integration test suite (15 packages) all pass; services+repositories
coverage is 78.4% (gate: 70%).

## New packages / files

| File | Reason |
|---|---|
| `internal/primitives/unixMilliseconds.go` | **New lowest-level package.** `UnixMilliseconds` moved out of `customTypes` so `customTypes` can import `domain` without a cycle (Change 3, "re-layer" option). `primitives` imports only stdlib; `domain` now imports `primitives`. |
| `internal/utils/convert.go` | Home for the null/pointer/slice converters moved out of repositories and handlers (Change 1): `NullStringToPointer`, `NullInt64ToUnixMilliseconds`, `UnixMillisecondsPointerToAny`, `UnixMillisecondsPointerToInt64`, `Int64sToAny`. |
| `internal/utils/cli.go` | `ExitCodeForError` (moved from `cmd/hindsight/main.go`) + `StripHighlightMarkup` (moved from `cmd/hindsight/app.go`) (Change 1). |
| `internal/customTypes/pagination.go` | `PaginationCursor` + `Encode`/`Decode` (merged from the deleted `init.go` and `paginationCursor.go`) (Change 3). |
| `internal/customTypes/files.go` | Relocated file DTOs/params + mappers: `FileDTO`, `ChunkDTO`, `FilesGetParams`, `FilesGetDTO`, `FilesReindexParams`, `FilesReindexDTO`, `FilesListParams`, `FilesListDTO`, `ToFileDTO`, `ToFilesGetDTO`, `ToFilesListDTO` (Change 3). |
| `internal/customTypes/search.go` | Relocated `SearchQueryParams` (+`Validate`/`ToDomainRequest`), `SearchResultDTO`, `SearchDegradedDTO`, `SearchQueryDTO`, `ToSearchQueryDTO` (Change 3). |
| `internal/customTypes/index.go` | Relocated index DTOs/params + `ToIndexListFoldersDTO` (Change 3). |
| `internal/customTypes/system.go` | Relocated system DTOs + `FolderStatusDTO`/`SystemStatusDTO` + `ToFolderStatusDTO`/`ToSystemStatusDTO` (Change 3). |
| `internal/customTypes/service.go` | `ServiceStatus`/`FolderStatus` moved here from `services/init.go` — shared by the service that builds them and the handler that maps them (Change 3). |
| `internal/scheduler/cronManager.go` | `CronManager` lifecycle: `StartJobs`/`StopJobs`/`register`/`runAfterJitter`/`runJob` on `robfig/cron/v3` (Change 6). |
| `tests/unit/primitives/primitives_test.go` | `UnixMilliseconds` tests, moved to mirror the new `primitives` package (Change 3/8). |
| `MIGRATION.md` | This file. |

## Renamed (directory / path)

| From | To | Reason |
|---|---|---|
| `internal/transport/` (→ `transport/rpc/`) | `internal/ipc/` (→ `ipc/rpc/`) | "transport" is undescriptive; "IPC" is the implementation doc's own term for the Unix-socket JSON-RPC boundary (Change 8). Package clause stays `rpc`. |
| `internal/stores/sqlitestore/` | `internal/stores/sqliteStore/` | Sibling consistency with `fullTextStore`/`vectorStore` and the camelCase-directory convention; eliminates the lone lowercase outlier that caused the earlier casing collision. Package clause stays `sqlitestore` (all imports now use a single casing). (Change 8) |
| `tests/integration/transport/` | `tests/integration/ipc/` | Mirror the renamed source package (Change 8). |

## Moved out of a file (into utils/customtypes), definition deleted at origin

| Symbol | From | To | Reason |
|---|---|---|---|
| `parseRelativeTime` | `cmd/hindsight/app.go` | `utils.RelativeTimeToUnixMillis` | Generic, stateless (Change 1). |
| `stripSnippetMarkup` | `cmd/hindsight/app.go` | `utils.StripHighlightMarkup` | Generic text processing (Change 1). |
| `exitCodeForError` | `cmd/hindsight/main.go` | `utils.ExitCodeForError` (takes typed code; CLI keeps the 2-line `RemoteError` unwrap as `cliExitCode`, since utils may not import the transport package) | Generic mapping (Change 1). |
| `nullStringToPointer`, `nullInt64ToUnixMilliseconds`, `int64sToAny`, `unixMillisecondsPointerToAny` | `repositories/fileRepository.go` | `utils.*` (`convert.go`) | Generic converters; repositories now hold only SQL/mapping/tx (Change 1/5). |
| `unixMillisecondsPointerToInt64` | `handlers/systemHandler.go` | `utils.UnixMillisecondsPointerToInt64` | Generic converter (Change 1). |
| raw `time.Now().UnixMilli()` (11 sites in repositories) | repositories | `utils.CurrentTimestampMillis()` | Named timestamp wrapper (Change 1). `stores/sqliteStore` keeps one raw `time.Now()` because the store layer may not import `utils`. |
| `ServiceStatus`, `FolderStatus` | `services/init.go` | `customtypes.ServiceStatus`/`FolderStatus` | Shared service↔handler types (Change 3). |
| `UnixMilliseconds` (+ `Time`/`IsZero`) | `customTypes` | `primitives` | Break the `customtypes → domain` cycle (Change 3). |

## Deleted

| File / symbol | Reason |
|---|---|
| `internal/customTypes/init.go` | Removed per Change 3 (one file per concern; no `init.go` in customTypes). Contents split into `pagination.go` (PaginationCursor) and `internal/primitives`. |
| `internal/customTypes/paginationCursor.go` | Merged into `pagination.go` (Change 3). |
| `internal/customTypes/unixMilliseconds.go` | Type relocated to `internal/primitives` (Change 3). |
| `internal/scheduler/init.go` (old `JobManager` struct) + `internal/scheduler/jobManager.go` | Replaced by `CronManager` on `robfig/cron/v3`; `init.go` rewritten, `jobManager.go` deleted (Change 6). |
| `repositories.FileRepository.FindFolderByID` | Unused anywhere in the codebase (Change 5, "delete unused"). |
| config validation consts `logLevelDebug/Warn/Error`, `logFormatJSON/Console`, `ocrEngineTesseract/None` | Superseded by go-playground/validator `oneof` tags; only the default-value consts remain (Change 2/5, no redundancy). |

## Rewritten in place (same file, restructured)

| File | Change |
|---|---|
| `internal/config/app.go` | Bare constant-returning functions → private `applicationConstants` struct + `appConstants` instance + getters. **Getter names unchanged**, so no call site moved (Change 2). |
| `internal/config/messages.go` | Exported `Message*` consts → private `userFacingMessages` struct + `messageRegistry` + `GetMessage*()` getters. 18 call sites updated to the getter form (Change 2). |
| `internal/config/envConfig.go` | Hand-rolled `Validate()` → `go-playground/validator/v10` via the value-level `Var` API (fields stay unexported/behind getters) (Change 2). |
| `internal/repositories/fileRepository.go` | Duplicated `UPDATE files SET … WHERE id` boilerplate in `UpdateStatus`/`UpdatePath` merged into one private `updateFileFieldsByID(id, fields map[string]any)` (Change 5). |
| `internal/handlers/{files,search,index,system}Handler.go` | Thinned to decode → validate → service → map; all DTO/param types and mappers now come from `customTypes` (Change 3). |

## New dependencies (go.mod)

| Module | For | Note |
|---|---|---|
| `github.com/go-playground/validator/v10` | Config validation (Change 2) | Explicitly requested; expands audit surface (see DECISIONS.md #25). |
| `github.com/robfig/cron/v3` | Scheduler (Change 6) | Explicitly requested; expands audit surface (see DECISIONS.md #25). |

## Audited, already compliant (no change needed)

- **Change 4/7 (integrations + OCR strategy):** the `OCRClient` interface already exists as an explicit type in the consuming package (`pipeline/extractors`); both `appleVision` and `tesseract` already ship the build-tag real+stub pair; the platform factory already lives in the composition root (`cmd/hindsightd.selectOCRClient`); `meanPoolAndNormalize` (onnx) and `fileMatchesChecksum` (modelDownload) correctly stay put; `modelDownload` remains the only HTTP-executing integration. No `utils/http.go` `HttpClient` was introduced anywhere (no duplicated HTTP boilerplate exists to justify it).
- **Change 8 (queue/scanner/watcher/platform names):** already self-explanatory (`persistentQueue.go`, `reconciliationScanner.go`, `fileSystemWatcher.go`, `defaultPaths.go`, `powerState.go`) — no renames.
