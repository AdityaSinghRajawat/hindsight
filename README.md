# HINDSIGHT

A local, privacy-first daemon that instantly finds any screenshot, download, or saved
document on your machine by what was inside it — not what it was named.

> Demo GIF placeholder — hotkey pressed over a messy desktop, *chart about housing
> prices* typed, the right screenshot appearing. Recorded for launch.

- **100% local.** No network calls at runtime, no accounts, no telemetry. The only
  network operation the product ever performs is the optional first-run download of
  the embedding model from a pinned, checksummed URL — and `HINDSIGHT_DISABLE_NETWORK=true`
  forbids even that.
- **One binary.** `hindsightd` (daemon) + `hindsight` (CLI).
- **Indexes only folders you choose.** Never the whole disk, never your screen.

## How it works

Pick folders. HINDSIGHT extracts what's inside every file — OCR for screenshots and
photos (Apple Vision on macOS, Tesseract elsewhere), text extraction for PDFs (with
scanned-page OCR fallback), plain text read directly — and indexes it for **hybrid
search**: exact keywords (BM25) and fuzzy meaning (on-device MiniLM embeddings),
fused. `WPA2-PSK` and `wifi password picture` both find the router sticker.

## Quick start

```sh
hindsightd &                       # start the daemon (or: hindsight service install)
hindsight index add ~/Downloads    # watch a folder
hindsight index add ~/Desktop
hindsight search "wifi password"   # find anything by content or meaning
hindsight status                   # what is indexed, queued, failed — and why
```

New and changed files are picked up live; a periodic reconciliation scan heals
anything missed while the daemon was off. Killing the daemon mid-index loses
nothing — the queue is persistent and resumes exactly where it stopped.

## CLI

```
hindsight status [--json]
hindsight index add <path> | rm <path> | rescan [path]
hindsight search "<query>" [--type image|pdf|text] [--folder <path>] [--after 7d] [--limit N] [--json]
hindsight file get <id> [--json]
hindsight service install | uninstall
hindsight version
```

## Configuration

Environment variables (all optional; also settable in `<data dir>/config.toml`):
`HINDSIGHT_DATA_DIR`, `HINDSIGHT_SOCKET_PATH`, `HINDSIGHT_LOG_LEVEL`,
`HINDSIGHT_WORKERS`, `HINDSIGHT_OCR_ENGINE` (auto/tesseract/none),
`HINDSIGHT_EMBEDDINGS` (false = keyword-only), `HINDSIGHT_DISABLE_NETWORK`,
`HINDSIGHT_MAX_FILE_MB`, `HINDSIGHT_EXTRACT_TIMEOUT_S`, `HINDSIGHT_SEARCH_TIMEOUT_MS`,
`HINDSIGHT_THROTTLE_ON_BATTERY`.

## Build from source

```sh
make build   # compile everything
make daemon  # bin/hindsightd
make cli     # bin/hindsight
make test    # full test suite (includes the kill-9 crash-resume test)
```

Semantic search additionally needs the onnxruntime shared library
(`brew install onnxruntime` on macOS); without it HINDSIGHT runs keyword-only
and says so in search responses.

## Design guarantees

- Socket is `0600`, data directory `0700` — the OS user boundary is the auth boundary.
- A `kill -9` mid-index resumes with no lost or duplicated work (tested).
- One pathological file costs one queue slot, never the pipeline.
- Search stays under 100 ms p95 on a 50k-file corpus budget (measured ~11 ms at 5k).
- Sensitive values (queries, snippets, extracted text, paths) are masked in logs by default.
