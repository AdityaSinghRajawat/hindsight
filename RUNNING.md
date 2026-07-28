# Running HINDSIGHT

Step-by-step instructions to build, run, and test HINDSIGHT from a fresh clone.
Every command is run from the repository root unless stated otherwise.

---

## 0. What HINDSIGHT is (read this first)

HINDSIGHT is **not** a web application, so a few of the usual "full-stack" steps
do not apply — here is the honest mapping so nothing below surprises you:

| You might expect… | HINDSIGHT actually has… |
|---|---|
| A backend HTTP server | A local **daemon** (`hindsightd`) that serves **JSON-RPC 2.0 over a Unix domain socket** — no network port, no HTTP. |
| A frontend / web UI | A **CLI** (`hindsight`) that talks to the daemon over the socket. (A tray + hotkey palette UI is a planned future phase and is **not** in this build.) |
| A database server + manual migrations | An **embedded SQLite** database (pure-Go driver) that **auto-migrates on daemon startup**. Nothing to install, no migration command to run. |
| Login / auth setup | None. The OS user boundary is the auth boundary — the socket is `0600` and the data directory `0700`. |

So the two processes you build and run are `hindsightd` (the "backend") and
`hindsight` (the "frontend"). They share one machine and one socket.

---

## 1. Prerequisites and required tools

### Required (all platforms)

- **Go 1.24 or newer.** This repo's `go.mod` currently declares `go 1.26.4`.
  Verify with:
  ```sh
  go version
  ```
- **A C toolchain** (for the CGO-backed OCR and embedding integrations):
  - **macOS:** Xcode Command Line Tools — `xcode-select --install`
  - **Linux:** `gcc`/`clang` and `make` (e.g. `sudo apt install build-essential`)
- **git** (to clone) and **make** (to drive the build).

> You can build and run **without a C toolchain** — see
> [§10, "No-CGO / minimal build"](#no-cgo--minimal-build). You lose OCR and
> semantic search but keyword search still works fully.

### Optional, per feature

| Feature | Needs | macOS | Linux |
|---|---|---|---|
| **Image OCR** (search screenshots by their pixels) | Apple Vision (built into macOS) or Tesseract | Nothing extra — Vision ships with the OS | `sudo apt install libtesseract-dev libleptonica-dev tesseract-ocr` |
| **Semantic search** (search by meaning) | onnxruntime shared library | `brew install onnxruntime` | install `libonnxruntime` (distro package or upstream release) |
| **High-quality PDF text** | poppler (`pdftotext`, `pdftoppm`) | `brew install poppler` | `sudo apt install poppler-utils` |

Every optional dependency **degrades gracefully**: if it is missing, HINDSIGHT
logs the reason at startup and keeps running (images fall back to
filename-only indexing, PDFs fall back to a pure-Go text extractor, search
falls back to keyword-only). Nothing here blocks a first run.

---

## 2. Clone and enter the project

```sh
git clone <your-fork-or-repo-url> hindsight
cd hindsight
```

If you already have the repository, just `cd` into it.

---

## 3. Install dependencies

Go modules are declared in `go.mod` / `go.sum`; fetch them with:

```sh
go mod download
```

`make build` (next step) will also fetch anything missing, so this step is
mostly to surface network/proxy problems early.

Install the **optional** native libraries now if you want OCR / semantic search
on the first run (see the table in §1). On macOS the common one-liner is:

```sh
brew install onnxruntime poppler        # semantic search + best-quality PDF text
# Apple Vision needs nothing; Tesseract is not used on macOS.
```

---

## 4. Environment setup and configuration

**No configuration is required to run.** Every setting has a sensible default.
All configuration is via environment variables (prefixed `HINDSIGHT_`) or an
optional TOML file at `<data dir>/config.toml`; precedence is
**defaults → TOML → environment** (environment wins).

### Where data lives (the default data directory)

| OS | Default data directory |
|---|---|
| macOS | `~/Library/Application Support/hindsight/` |
| Linux | `~/.config/hindsight/` |

It holds `sqlite.db`, the `bleve/` full-text index, `vectors/`, `thumbnails/`,
`logs/hindsightd.log`, and the downloaded `models/`. Deleting this directory
resets HINDSIGHT to a clean slate.

### Recommended for first-time / development use: an isolated sandbox

So you never touch your real data directory while experimenting, export a
throwaway location. Use these in **every terminal** that runs `hindsightd` or
`hindsight` so both point at the same socket:

```sh
export HINDSIGHT_DATA_DIR=/tmp/hindsight-dev
export HINDSIGHT_SOCKET_PATH=/tmp/hindsight-dev.sock
export HINDSIGHT_LOG_LEVEL=debug
```

### Full configuration reference

| Variable | Default | Purpose |
|---|---|---|
| `HINDSIGHT_DATA_DIR` | platform default (above) | Root for db, indexes, thumbnails, logs, models |
| `HINDSIGHT_SOCKET_PATH` | `<data dir>/hindsightd.sock` | Unix socket for RPC (created `0600`) |
| `HINDSIGHT_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `HINDSIGHT_LOG_FORMAT` | `auto` | `json` / `console` / `auto` (console if a TTY) |
| `HINDSIGHT_WORKERS` | `NumCPU-1` | Extraction worker-pool size |
| `HINDSIGHT_OCR_ENGINE` | `auto` | `auto` (Vision on macOS, Tesseract elsewhere) / `tesseract` / `none` |
| `HINDSIGHT_EMBEDDINGS` | `true` | `false` = keyword-only, skips the model download entirely |
| `HINDSIGHT_MODEL_PATH` | `<data dir>/models/minilm-l6-v2.onnx` | Embedding model location |
| `HINDSIGHT_DISABLE_NETWORK` | `false` | `true` forbids even the one-time model download |
| `HINDSIGHT_MAX_FILE_MB` | `100` | Files larger than this are recorded filename-only |
| `HINDSIGHT_EXTRACT_TIMEOUT_S` | `60` | Per-file extraction timeout |
| `HINDSIGHT_SEARCH_TIMEOUT_MS` | `500` | Hard ceiling on a search request |
| `HINDSIGHT_THROTTLE_ON_BATTERY` | `true` | Drop to one worker on battery |

---

## 5. Build

```sh
make build          # compiles everything (go build ./...) — fastest correctness check
make daemon         # produces ./bin/hindsightd  (the daemon / "backend")
make cli            # produces ./bin/hindsight   (the CLI / "frontend")
```

`make daemon cli` builds both. After this you have:

- `./bin/hindsightd` — the resident daemon
- `./bin/hindsight` — the command-line client

> **First build note:** the daemon uses CGO for OCR/embeddings, so the first
> compile invokes your C toolchain and may take a minute. Subsequent builds are
> cached and fast.

---

## 6. Database setup and migrations

**There is nothing to do.** SQLite is embedded (pure-Go `modernc.org/sqlite`),
and the daemon applies its migrations automatically at startup:

- On first launch it creates `<data dir>/sqlite.db` and runs the baseline
  migration (`migrations/0001Baseline.up.sql`, embedded in the binary).
- Migrations are **forward-only** and applied inside per-migration
  transactions. If the on-disk schema is newer than the binary understands,
  startup fails with a clear message instead of guessing.

You can confirm the schema after a first run (optional, needs the `sqlite3`
CLI):

```sh
sqlite3 "$HINDSIGHT_DATA_DIR/sqlite.db" ".tables"
# → chunks  files  folders  queue_jobs  schema_migrations  search_log  settings
```

---

## 7. Start the application (development mode)

Open **two terminals**. Both must have the same `HINDSIGHT_DATA_DIR` /
`HINDSIGHT_SOCKET_PATH` exported (see §4).

### Terminal 1 — the daemon

```sh
./bin/hindsightd
```

Leave it running in the foreground. With `HINDSIGHT_LOG_LEVEL=debug` you'll see
startup lines like `starting rpc server` and, once you add a folder, indexing
progress. Stop it any time with **Ctrl-C** (graceful shutdown; the socket file
is removed cleanly).

For a tighter dev loop you can skip the binary and run from source:

```sh
go run ./cmd/hindsightd
```

### Terminal 2 — the CLI

```sh
./bin/hindsight status          # should report the daemon is running
```

---

## 8. Verify each service is running correctly

Run these in Terminal 2.

1. **Daemon reachable (socket + RPC round-trip):**
   ```sh
   ./bin/hindsight status
   ```
   Expected: a status line (`indexed: 0  pending: 0  failed: 0  queue: 0`, etc.).
   If instead you see *"the hindsight daemon is not running"*, the daemon isn't
   up or the two terminals disagree on `HINDSIGHT_SOCKET_PATH` — see §11.

2. **Socket has the right permissions (privacy invariant):**
   ```sh
   ls -l "$HINDSIGHT_SOCKET_PATH"
   # → srw-------  (0600, owner-only)
   ```

3. **Version RPC:**
   ```sh
   ./bin/hindsight version
   ```

4. **Database created and migrated:** the file `"$HINDSIGHT_DATA_DIR/sqlite.db"`
   exists (see §6 to inspect tables).

5. **Semantic layer status (only if you left `HINDSIGHT_EMBEDDINGS=true`):**
   after the daemon has been up briefly it downloads the model (~90 MB, once).
   Any search response includes a `degraded.semantic` flag — `false` means the
   semantic path is live, `true` means it is running keyword-only (model still
   downloading, or onnxruntime not installed). Check it with:
   ```sh
   ./bin/hindsight search "anything" --json | grep -o '"degraded":{[^}]*}'
   ```

---

## 9. Test the core features end-to-end

### 9a. Quick manual walkthrough

With the daemon running (Terminal 1), in Terminal 2:

```sh
# 1. Create a small corpus of real-ish files
mkdir -p /tmp/hindsight-demo
printf 'Network: HomeNet_5G\nPass key: hunter2-quartz\nSecurity: WPA2-PSK\n' > /tmp/hindsight-demo/router.txt
printf 'Meridian Bank loan pre-approval letter for the apartment.\n'          > /tmp/hindsight-demo/mortgage.md
printf 'nginx 502 bad gateway upstream timed out reading response header\n'   > /tmp/hindsight-demo/error.log

# 2. Watch the folder (indexes existing files + watches for new ones)
./bin/hindsight index add /tmp/hindsight-demo

# 3. Wait a moment, then confirm everything indexed
./bin/hindsight status                 # queue should reach 0, indexed: 3

# 4. Keyword search
./bin/hindsight search "nginx 502"     # → error.log

# 5. Search by meaning (works once the model has downloaded).
#    Note NONE of these words appear literally in router.txt:
./bin/hindsight search "wifi password"

# 6. Filters
./bin/hindsight search "bank" --type text --after 7d --limit 5

# 7. Inspect a result's extracted text (use an id from the search output)
./bin/hindsight file get 1

# 8. Live watching — drop a new file and search for it seconds later
printf 'quarterly revenue grew eleven percent\n' > /tmp/hindsight-demo/q2.txt
sleep 3
./bin/hindsight search "revenue"       # → q2.txt

# 9. Deletion is tracked, not lost
rm /tmp/hindsight-demo/q2.txt
./bin/hindsight index rescan /tmp/hindsight-demo
./bin/hindsight status                 # q2.txt now shows as "missing", not gone silently

# 10. Machine-readable output for any command
./bin/hindsight search "wifi password" --json
```

### 9b. Image OCR (optional feature check)

Drop any screenshot containing text into `/tmp/hindsight-demo`, wait a few
seconds, then search for a **word that appears in the image** (not the
filename). On macOS this uses Apple Vision automatically. If OCR is
unavailable, the file is still found by filename only.

### 9c. Automated test suite

The repository ships a full unit + integration suite. From the repo root:

```sh
make test               # everything (unit + integration)
make test-unit          # fast, dependency-free tests only
make test-integration   # real SQLite/Bleve/vectors/OCR; spawns real daemons
```

Two integration tests are the load-bearing guarantees and are worth running
explicitly:

```sh
# Crash-resume: kills a real daemon mid-index and proves no lost/duplicated work
go test ./tests/integration/pipeline/ -run TestKillNineMidIndex -v

# Privacy: asserts HTTP execution exists nowhere outside the model downloader
go test ./tests/unit/config/ -run TestNetworkCodeConfined -v
```

Coverage gate (services + repositories must stay ≥ 70%):

```sh
make coverage
```

### 9d. Performance check (search latency budget: p95 < 100 ms)

```sh
# Generate a deterministic 5,000-file corpus
go run scripts/generateCorpus.go -dir /tmp/hindsight-corpus -count 5000

# Index it (daemon must be running), then wait for the queue to drain
./bin/hindsight index add /tmp/hindsight-corpus
watch -n2 './bin/hindsight status'      # Ctrl-C once queue + pending reach 0

# Benchmark search latency against the running daemon
go run scripts/benchmarkSearch.go -runs 200
# → prints p50/p95/p99 and PASS/FAIL against the 100 ms budget
```

Memory soak (optional; asserts RSS stays under 120 MB while churning files):

```sh
make soak SOAK_DIR=/tmp/hindsight-corpus SOAK_DURATION=5m
```

---

## 10. Run as a background service (optional)

Instead of keeping a terminal open, install the daemon as a user service:

```sh
make daemon cli
./bin/hindsight service install     # writes a launchd (macOS) / systemd (Linux) unit
                                    # and prints the one command to activate it
```

`hindsight service install` prints the exact `launchctl load …` /
`systemctl --user enable --now …` command to run. Undo with
`hindsight service uninstall`.

> The generated unit points at the binary's **current path**. If you move or
> rebuild elsewhere, re-run `service install`.

<a id="no-cgo--minimal-build"></a>
### No-CGO / minimal build

To build with zero native dependencies (no OCR, no semantic search, but full
keyword search and filename indexing):

```sh
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go build -o bin/hindsightd ./cmd/hindsightd
CGO_ENABLED=0 go build -o bin/hindsight  ./cmd/hindsight
```

This is guaranteed to compile and produce a working daemon.

---

## 11. Troubleshooting

**`error: the hindsight daemon is not running`**
The CLI could not reach the socket. Check that (a) `hindsightd` is actually
running, and (b) both terminals export the **same** `HINDSIGHT_SOCKET_PATH`.
Confirm the socket exists: `ls -l "$HINDSIGHT_SOCKET_PATH"`.

**`socket … is already in use by a running daemon`**
Another `hindsightd` is already bound to that socket. Find it with
`pgrep -fl hindsightd` and stop it, or point the new instance at a different
`HINDSIGHT_SOCKET_PATH`.

**Daemon exits immediately with `bind: address too long` / socket errors (macOS)**
Unix socket paths are capped near ~104 characters on macOS. Use a short
`HINDSIGHT_SOCKET_PATH` such as `/tmp/hindsight-dev.sock` rather than a deeply
nested directory.

**Search returns results but `degraded.semantic` is always `true`**
The semantic (meaning-based) path is not active. Causes, in order of
likelihood: the model is still downloading (wait, or check `logs/hindsightd.log`);
`onnxruntime` is not installed (`brew install onnxruntime`); or you set
`HINDSIGHT_EMBEDDINGS=false` / `HINDSIGHT_DISABLE_NETWORK=true` before the model
was ever fetched. Keyword search is unaffected.

**First run is slow / stalls right after `brew install onnxruntime`**
macOS Gatekeeper verifies the freshly installed dylib on first load, which can
add several seconds the very first time. It is a one-time OS check, not a
HINDSIGHT bug.

**Screenshots aren't found by their text content**
OCR is unavailable or off. On macOS it should work out of the box (Apple
Vision). Check `HINDSIGHT_OCR_ENGINE` isn't set to `none`, and look at
`logs/hindsightd.log` for an OCR-engine startup line. On Linux, install the
Tesseract dev libraries (see §1). Files are still findable by filename.

**PDF text is missing or poor**
Install poppler (`brew install poppler` / `apt install poppler-utils`) for
best-quality extraction. Without it, a pure-Go fallback is used. Scanned
(image-only) PDFs additionally need an OCR engine to become searchable.

**A specific file shows `failed` in `hindsight status`**
Inspect it: `./bin/hindsight file get <id>` shows the recorded error. One bad
file never stalls the pipeline — it costs a single queue slot and is retried
with backoff up to 3 times before being marked failed.

**`go: missing go.sum entry` or module download failures**
Run `go mod download` (and, if you changed dependencies, `go mod tidy`). Behind
a proxy, ensure `GOPROXY` is set appropriately.

**`gcc`/CGO errors on build**
Install the C toolchain (§1), or use the **No-CGO build** (§10) if you don't
need OCR or semantic search.

**Reset everything to a clean state**
Stop the daemon and delete the data directory:
```sh
rm -rf "$HINDSIGHT_DATA_DIR"
```
The next `hindsightd` start recreates and re-migrates it.

**`go vet` / formatting checks in CI**
Match what the project enforces:
```sh
make vet
make fmt        # gofmt -w over the source tree
```

---

## 12. One-shot quickstart (copy/paste)

```sh
# from a fresh clone, on macOS with Homebrew
brew install onnxruntime poppler
go mod download
make daemon cli

export HINDSIGHT_DATA_DIR=/tmp/hindsight-dev
export HINDSIGHT_SOCKET_PATH=/tmp/hindsight-dev.sock

./bin/hindsightd &                       # start daemon in background
sleep 2
./bin/hindsight status                   # verify it's up
mkdir -p /tmp/hindsight-demo
printf 'Network: HomeNet_5G  Pass: hunter2  WPA2-PSK\n' > /tmp/hindsight-demo/router.txt
./bin/hindsight index add /tmp/hindsight-demo
sleep 3
./bin/hindsight search "wifi password"   # find it by meaning
```
