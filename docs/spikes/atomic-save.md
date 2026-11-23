# Spike 2: atomic save and file watching

Tool: `spikes/atomicsave` (see its README). Date: 2026-11-22. **Status: done on macOS (local + iCloud) and on Windows, Ubuntu and macOS CI runners** ([run 45109076644](https://github.com/tilleti/pad/actions/runs/45109076644), Go 1.27.4). Only the second-device iCloud test remains.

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
| Ubuntu CI (ext4) | atomic | 1000 | 1000 | **0** | 505 |
| Ubuntu CI | naive (control) | 200 | 74 | **126** | n/a |
| Windows CI (NTFS) | atomic | 1000 | 999 (+1 killed before first write) | **0** | 357 |
| Windows CI | naive (control) | 200 | 183 | **16** | n/a |
| macOS CI | atomic | 1000 | 999 (+1) | **0** | 396 |
| macOS CI | naive (control) | 200 | 186 | **14** | n/a |

The control proves the harness catches partial files. Leftover temp files are expected (the kill lands between create and rename), so **PAD must sweep stale `.<name>.tmp-*` files** in the pool on start.

### Rename while the target is held open (Q1)

| OS | Result |
|---|---|
| macOS | Rename always succeeds immediately, whatever the hold time (open handles never block rename on Unix) |
| Ubuntu | Same as macOS: always succeeds, 0 retries |
| Windows | **Any open handle blocks the rename, even one opened with `FILE_SHARE_DELETE`** (all three holder types behaved the same). With the 2 s budget: holds of 50 ms (4 retries, 80 ms), 200 ms (6, 320 ms) and 1 s (9, 1.3 s) succeeded; 3 s and indefinite holds failed with "Access is denied" |

**Windows finding:** the prediction that `FILE_SHARE_DELETE` readers would not block us was wrong for Go's `os.Rename`, which uses `MoveFileEx`: that refuses to replace a file that anything has open.

**Follow-up: POSIX-semantics rename** ([run 45110061385](https://github.com/tilleti/pad/actions/runs/45110061385)). `SetFileInformationByHandle` with `FileRenameInfoEx` and `FILE_RENAME_FLAG_POSIX_SEMANTICS | REPLACE_IF_EXISTS` (Windows 10 1607+, NTFS):

| Holder of the target | `MoveFileEx` (os.Rename) | POSIX rename |
|---|---|---|
| Allows delete (`FILE_SHARE_DELETE`; typical of indexers, antivirus, well-behaved readers) | Blocked until it closes | **Replaced instantly at every hold time, 0 retries**; the holder keeps reading the old content |
| Does not allow delete (Go's `os.Open`, plain `CreateFile`) | Blocked until it closes | Blocked until it closes (sharing violation) |

A 1000-iteration crash loop with POSIX rename on Windows: 1000 complete files, 0 partial. With the 2 s retry budget, holds up to about 1.3 s succeed either way.

### Save cost (Q2), macOS, 50 runs

| Size | With fsync, median / p95 (ms) | Without fsync (ms) |
|---|---|---|
| 1 KB | 8.0 / 8.2 | 0.3 |
| 100 KB | 8.0 / 9.0 | 0.4 |
| 1 MB | 10.0 / 10.1 | 1.0 |
| 10 MB | 17.0 / 18.2 | 4.0 |

CI runners, with fsync, median ms (30 runs): 1 KB: Ubuntu 0.7, Windows 1.0, macOS 1.3. 1 MB: 9.9, 2.0, 2.3. 10 MB: 90, 48, 9.5. Runner disks differ from a laptop's, so treat these as "small", not as benchmarks.

Go's `Sync` on macOS uses `F_FULLFSYNC` (a true flush to the disk), hence the ~8 ms floor. With a 750 ms debounce this is negligible, as long as saves run off the UI goroutine.

### Change detection (Q3), 50 ms polling

Same results on macOS locally, in iCloud Drive, and on all three CI runners (fsnotify event names differ: truncate-then-write is WRITE on Linux/Windows but CHMOD on macOS; touch is WRITE on Windows):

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
2. Windows: rename with **POSIX semantics first**, falling back to `os.Rename` if the filesystem does not support it (FAT, some network drives). Retry sharing, access-denied and lock errors with backoff from 5 ms doubling to 250 ms, **2 s total budget**. When the budget runs out, keep the text in memory, retry on the next autosave tick, and tell the user if it persists; never block typing.
3. PAD must never hold files open: read the whole file and close it at once, so PAD never blocks its own or other programs' saves (CI showed `FILE_SHARE_DELETE` alone does not prevent blocking).
4. Conflict check: record mtime, size and sha256 at every read and write; before writing, compare mtime + size, and hash only on mismatch, so a plain touch is not a conflict.
5. Detection: poll mtime + size on focus and before each save; add fsnotify as a prompt "re-check now" signal. fsnotify is used only by the spike today; adopting it in Phase 1 needs owner approval (`docs/tech.md`).
6. On start, delete stale `.*.tmp-*` files older than a minute in the pool.

## Still to do

- A second-device iCloud edit test (owner).
