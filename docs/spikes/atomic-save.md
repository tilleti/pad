# Spike 2: atomic save and file watching

Tool: `spikes/atomicsave` (see its README). Date: 2026-11-22. **Status: macOS done; Windows and Linux pending the CI run** (`.github/workflows/spikes.yml`).

## What was tested

| Tool | Question (from `phase-0.md`) |
|---|---|
| `atomic` package | Temp file in same folder, fsync, rename over target, fsync parent folder (not on Windows); Windows rename retry with backoff; conflict check (modified time + size, sha256 on mismatch) |
| `crashloop` | Q4: does a kill mid-write ever leave a partial file? A child rewrites a self-verifying file (1 KB to 1 MB) and is killed after 0 to 50 ms; the parent checks the target |
| `winlock` | Q1: does rename-over work while another process holds the target open, and how long must we retry? |
| `fsyncbench` | Q2: cost of a synced save at typical sizes |
| `watchtest` | Q3: which change-detection method catches which kind of external change, locally and in iCloud Drive |

## Results

### Crash loop (Q4)

| Where | Mode | Iterations | Complete files | Partial or corrupt | Leftover temp files |
|---|---|---|---|---|---|
| macOS, local (APFS) | atomic | 1000 | 999 (+1 killed before first write) | **0** | 412 (cleaned up by the harness) |
| macOS, local | naive in-place write (control) | 100 | 90 | **10** (empty files) | n/a |
| macOS, iCloud Drive | atomic | 300 | 300 | **0** | 130 |
| Linux, Windows | atomic | 1000 | pending CI | | |

The control proves the harness catches partial files. Leftover temp files are expected (the kill lands between create and rename), so **PAD must sweep stale `.<name>.tmp-*` files** in the pool on start.

### Rename while the target is held open (Q1)

| OS | Result |
|---|---|
| macOS | Rename always succeeds immediately, whatever the hold time (open handles never block rename on Unix) |
| Windows | Pending CI. Prediction from Go's source: Go's own `os.Open` omits `FILE_SHARE_DELETE`, so a holder blocks the rename until it closes. The retry covers short holds; long holds exceed the budget |

### Save cost (Q2), macOS, 50 runs

| Size | With fsync, median / p95 (ms) | Without fsync (ms) |
|---|---|---|
| 1 KB | 8.0 / 8.2 | 0.3 |
| 100 KB | 8.0 / 9.0 | 0.4 |
| 1 MB | 10.0 / 10.1 | 1.0 |
| 10 MB | 17.0 / 18.2 | 4.0 |

Go's `Sync` on macOS uses `F_FULLFSYNC` (a true flush to the disk), hence the ~8 ms floor. With a 750 ms debounce this is negligible, as long as saves run off the UI goroutine.

### Change detection (Q3), macOS, 50 ms polling

Same results locally and in iCloud Drive:

| External change | stat (mtime + size) | sha256 | fsnotify |
|---|---|---|---|
| In-place write, longer | caught | caught | caught (WRITE) |
| In-place write, same size | caught | caught | caught (WRITE) |
| Atomic rename-over | caught | caught | caught (CREATE) |
| Truncate then write | caught | caught | caught (CHMOD, not WRITE) |
| Delete then recreate | caught | caught | caught (REMOVE) |
| Touch, same bytes | caught | not a change (correct) | caught (CHMOD) |

fsnotify reports instantly but the event type varies by how the other program wrote the file, so it is a hint to re-check, never the answer.

### iCloud Drive

- Atomic crash loop: no partial files (above).
- 60 atomic saves 250 ms apart, then 30 s idle: one file, last version, **no iCloud conflict copies** created by rapid saves from one Mac.
- Not tested: edits from a second device while PAD has the file open (needs the owner's second machine). The temp folder was deleted afterwards.

## Recommendation for `internal/store` (Phase 1)

1. Keep the spike's write path: temp file in the same folder, `Sync`, rename, parent-folder sync on macOS and Linux. All writes off the UI goroutine.
2. Windows: retry the rename on sharing, access-denied and lock errors with backoff from 5 ms doubling to 250 ms, **2 s total budget** (to be confirmed by CI). When the budget runs out, keep the text in memory, write a conflict copy, and tell the user; never loop forever.
3. PAD's own reads on Windows should open files with `FILE_SHARE_DELETE` so PAD never blocks other programs' saves (or its own).
4. Conflict check: record mtime, size and sha256 at every read and write; before writing, compare mtime + size, and hash only on mismatch, so a plain touch is not a conflict.
5. Detection: poll mtime + size on focus and before each save; add fsnotify as a prompt "re-check now" signal. fsnotify is used only by the spike today; adopting it in Phase 1 needs owner approval (`docs/tech.md`).
6. On start, delete stale `.*.tmp-*` files older than a minute in the pool.

## Still to do

- Windows and Linux numbers from CI (blocked: the push needs the `workflow` scope; see `docs/STATUS.md`).
- A second-device iCloud edit test (owner).
