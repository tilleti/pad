# atomicsave spike (Phase 0, spike 2)

Throwaway code. Write-up goes in `docs/spikes/atomic-save.md`.

- `atomic/`: `WriteFile` (temp file, fsync, rename, parent-dir fsync; Windows rename retry with backoff) and `Snapshot`/`Changed` (modtime+size fast path, sha256 fallback).
- Tests: `go test ./spikes/atomicsave/...`

Commands (all take `-dir`; each makes and removes its own scratch subdirectory):

```
go run ./spikes/atomicsave/cmd/crashloop -n 1000            # kill -9 loop; exit 1 on partial/lost file
go run ./spikes/atomicsave/cmd/crashloop -n 200 -mode naive # control: in-place write, should corrupt
go run ./spikes/atomicsave/cmd/winlock [-budget 2s]         # rename while another handle holds the file
go run ./spikes/atomicsave/cmd/fsyncbench [-runs 50]        # save latency by size, with/without fsync
go run ./spikes/atomicsave/cmd/watchtest -dir <folder>      # stat vs hash vs fsnotify, scripted writer
go run ./spikes/atomicsave/cmd/watchtest -dir <folder> -passive 60
```

`watchtest -passive N` writes nothing: it watches `-dir` (flat) for N seconds with all three methods and
prints what each sees, so changes can be made from another machine or a cloud-sync client (iCloud, OneDrive, Dropbox).

`winlock` is only meaningful on Windows (holders: `gostd` = os.Open, which uses no FILE_SHARE_DELETE;
`nodelete` = explicit CreateFile without it, like Notepad or antivirus; `sharedelete` = well-behaved).
CI: `.github/workflows/spikes.yml` runs everything on ubuntu, windows and macos and uploads outputs.
