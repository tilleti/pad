package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/tilleti/pad/internal/store"
)

// Recovery copies (D-40): until real files autosave, a dirty real-file buffer
// is mirrored into <poolstate>/recovery/<sha256(path)[:16]>.json so a crash
// loses nothing. The copy records the stamp of the file the text was based on,
// so saving a recovered buffer still detects a file changed in the meantime.

const recoveryDirName = "recovery"

type recoveryFile struct {
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Time      time.Time `json:"time"`
	BaseMTime int64     `json:"base_mtime_ns,omitempty"`
	BaseSize  int64     `json:"base_size,omitempty"`
	BaseHash  string    `json:"base_hash,omitempty"`
}

func (r recoveryFile) baseStamp() store.Stamp {
	if r.BaseMTime == 0 && r.BaseSize == 0 && r.BaseHash == "" {
		return store.Stamp{}
	}
	st := store.Stamp{ModTime: time.Unix(0, r.BaseMTime), Size: r.BaseSize}
	if b, err := hex.DecodeString(r.BaseHash); err == nil && len(b) == len(st.Hash) {
		copy(st.Hash[:], b)
	}
	return st
}

func recoveryDir(stateDir string) string { return filepath.Join(stateDir, recoveryDirName) }

func recoveryPath(stateDir, filePath string) string {
	sum := sha256.Sum256([]byte(filePath))
	return filepath.Join(recoveryDir(stateDir), hex.EncodeToString(sum[:])[:16]+".json")
}

// writeRecovery stores one recovery copy atomically.
func writeRecovery(stateDir, filePath, content string, base store.Stamp, now time.Time) error {
	r := recoveryFile{Path: filePath, Content: content, Time: now}
	if !base.IsZero() {
		r.BaseMTime = base.ModTime.UnixNano()
		r.BaseSize = base.Size
		r.BaseHash = hex.EncodeToString(base.Hash[:])
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(recoveryDir(stateDir), 0o700); err != nil {
		return err
	}
	_, err = store.Write(recoveryPath(stateDir, filePath), data, 0o600)
	return err
}

// removeRecovery deletes a recovery copy; a missing one is fine.
func removeRecovery(stateDir, filePath string) {
	_ = os.Remove(recoveryPath(stateDir, filePath))
}

// listRecovery returns the readable recovery copies, oldest first. Unreadable
// or malformed ones are skipped.
func listRecovery(stateDir string) []recoveryFile {
	ents, err := os.ReadDir(recoveryDir(stateDir))
	if err != nil {
		return nil
	}
	var out []recoveryFile
	for _, e := range ents {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(recoveryDir(stateDir), e.Name()))
		if err != nil {
			continue
		}
		var r recoveryFile
		if json.Unmarshal(data, &r) != nil || r.Path == "" {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}
