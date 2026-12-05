package history

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/store"
)

// Reason says why a snapshot was taken.
type Reason string

// Reasons (P3-4).
const (
	Opened        Reason = "opened"         // buffer first opened in a session: the version on disk
	Idle          Reason = "idle"           // after a pause in typing
	Saved         Reason = "saved"          // manual save
	Promoted      Reason = "promoted"       // Save As of a scratch
	BeforeReload  Reason = "before-reload"  // before text is replaced by a reload from disk
	BeforeRestore Reason = "before-restore" // before Restore Previous Version replaces the text
	BeforeReplace Reason = "before-replace" // before replace-across-files edits the buffer
)

const (
	snapExt    = ".snap"
	metaName   = "meta.json"
	headerTag  = "pad-snapshot 1 reason="
	headerMax  = 128 // longest header line we will look for
	randChars  = 4
	randAlpha  = "abcdefghijklmnopqrstuvwxyz0123456789"
	dirMode    = 0o700
	fileMode   = 0o600
	renameWait = 2 * time.Second
)

// Limits are the retention caps (P3-5, D-68).
type Limits struct {
	PerKey     int           // newest snapshots kept per key
	MaxAge     time.Duration // older snapshots are dropped...
	KeepNewest int           // ...except this many newest per key
	PoolMax    int64         // when total bytes exceed this...
	PoolTarget int64         // ...delete oldest across all keys until at most this
}

// DefaultLimits are the values chosen in D-68.
var DefaultLimits = Limits{
	PerKey:     100,
	MaxAge:     30 * 24 * time.Hour,
	KeepNewest: 10,
	PoolMax:    500 << 20,
	PoolTarget: 400 << 20,
}

// Meta is what meta.json records for display: the file path or scratch ID and
// the title the buffer had last.
type Meta struct {
	Path  string `json:"path,omitempty"`
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
}

// Snapshot describes one stored version.
type Snapshot struct {
	Name   string // file name, the handle for Read
	Time   time.Time
	Reason Reason
	Size   int64 // bytes of text (the header excluded)
}

// Store is the history folder of one pool. It holds no state besides its
// settings, so any number of Stores (in any number of processes) can share it.
type Store struct {
	root   string
	now    func() time.Time
	Limits Limits
}

// New returns a Store rooted at root (normally <state>/history). now is the
// time source: names, ages and pruning all use it.
func New(root string, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{root: root, now: now, Limits: DefaultLimits}
}

// Root returns the history folder.
func (s *Store) Root() string { return s.root }

// FileKey is the key of a real file: sha256(absolute path)[:16] in hex.
func FileKey(absPath string) string {
	sum := sha256.Sum256([]byte(absPath))
	return hex.EncodeToString(sum[:])[:16]
}

// validKey guards against a key that would escape the history folder.
func validKey(key string) bool {
	return key != "" && key != "." && key != ".." && !strings.ContainsAny(key, `/\`+"\x00") && filepath.Base(key) == key
}

func (s *Store) dir(key string) string { return filepath.Join(s.root, key) }

// randName is a variable so a test can force a name collision.
var randName = randChars4

func randChars4() string {
	var b [randChars]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail in practice; fall back to the clock.
		n := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(n >> (8 * i))
		}
	}
	out := make([]byte, randChars)
	for i, v := range b {
		out[i] = randAlpha[int(v)%len(randAlpha)]
	}
	return string(out)
}

// parseName splits "<ns>-<rand>.snap".
func parseName(name string) (ns int64, ok bool) {
	base, found := strings.CutSuffix(name, snapExt)
	if !found {
		return 0, false
	}
	num, _, found := strings.Cut(base, "-")
	if !found {
		return 0, false
	}
	n, err := strconv.ParseInt(num, 10, 64)
	return n, err == nil
}

func header(r Reason) []byte { return []byte(headerTag + string(r) + "\n") }

// splitHeader returns the reason and the length of the header line in data
// (0 when there is none).
func splitHeader(data []byte) (Reason, int) {
	if !bytes.HasPrefix(data, []byte(headerTag)) {
		return "", 0
	}
	end := bytes.IndexByte(data, '\n')
	if end < 0 || end > headerMax {
		return "", 0
	}
	return Reason(data[len(headerTag):end]), end + 1
}

// Add stores text as a new snapshot of key unless it is identical to the
// newest one (compared by hash). added reports whether a file was written.
// meta is saved to meta.json when it differs from what is there.
func (s *Store) Add(key string, meta Meta, text []byte, reason Reason) (snap Snapshot, added bool, err error) {
	return s.AddAt(s.now(), key, meta, text, reason)
}

// AddAt is Add with the snapshot time given by the caller. The app takes the
// time on the UI goroutine, so snapshots written by concurrent workers still
// get names in the order the events happened.
func (s *Store) AddAt(t time.Time, key string, meta Meta, text []byte, reason Reason) (snap Snapshot, added bool, err error) {
	if !validKey(key) {
		return Snapshot{}, false, fmt.Errorf("history: bad key %q", key)
	}
	dir := s.dir(key)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return Snapshot{}, false, err
	}
	// meta.json is written after the snapshot: another instance's Prune may
	// remove a key folder's meta.json while the folder holds no snapshot yet.
	if newest, ok := s.newest(key); ok {
		old, err := s.Read(key, newest.Name)
		if err == nil && sha256.Sum256(old) == sha256.Sum256(text) {
			s.writeMeta(dir, meta)
			return newest, false, nil
		}
	}
	// Two instances can take a snapshot of one key in the same nanosecond;
	// a name already on disk is never reused (the write would replace it).
	name := fmt.Sprintf("%d-%s%s", t.UnixNano(), randName(), snapExt)
	for i := 0; i < 8; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%d-%s%s", t.UnixNano(), randName(), snapExt)
	}
	data := append(header(reason), text...)
	if _, err := store.Write(filepath.Join(dir, name), data, fileMode); err != nil {
		return Snapshot{}, false, err
	}
	s.writeMeta(dir, meta)
	return Snapshot{Name: name, Time: time.Unix(0, t.UnixNano()), Reason: reason, Size: int64(len(text))}, true, nil
}

func (s *Store) writeMeta(dir string, m Meta) {
	if m == (Meta{}) {
		return
	}
	data, err := json.Marshal(m)
	if err != nil {
		return
	}
	p := filepath.Join(dir, metaName)
	if cur, err := os.ReadFile(p); err == nil && bytes.Equal(cur, data) {
		return
	}
	// A failed meta write only costs the display title; the snapshot matters.
	_, _ = store.Write(p, data, fileMode)
}

// ReadMeta returns key's meta.json (zero Meta if missing or unreadable).
func (s *Store) ReadMeta(key string) Meta {
	var m Meta
	if !validKey(key) {
		return m
	}
	if data, err := os.ReadFile(filepath.Join(s.dir(key), metaName)); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

// entry is a snapshot file found on disk, with its on-disk size.
type entry struct {
	key  string
	name string
	ns   int64
	disk int64
}

// entries lists key's snapshot files, newest first.
func (s *Store) entries(key string) []entry {
	ents, err := os.ReadDir(s.dir(key))
	if err != nil {
		return nil
	}
	var out []entry
	for _, e := range ents {
		ns, ok := parseName(e.Name())
		if !ok || e.IsDir() {
			continue
		}
		var size int64
		if fi, err := e.Info(); err == nil {
			size = fi.Size()
		}
		out = append(out, entry{key: key, name: e.Name(), ns: ns, disk: size})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ns != out[j].ns {
			return out[i].ns > out[j].ns
		}
		return out[i].name > out[j].name
	})
	return out
}

func (s *Store) newest(key string) (Snapshot, bool) {
	l := s.list(key, 1)
	if len(l) == 0 {
		return Snapshot{}, false
	}
	return l[0], true
}

// List returns key's snapshots, newest first. A key with no history gives nil.
func (s *Store) List(key string) []Snapshot {
	if !validKey(key) {
		return nil
	}
	return s.list(key, -1)
}

func (s *Store) list(key string, limit int) []Snapshot {
	es := s.entries(key)
	if limit >= 0 && len(es) > limit {
		es = es[:limit]
	}
	var out []Snapshot
	for _, e := range es {
		sn := Snapshot{Name: e.name, Time: time.Unix(0, e.ns), Size: e.disk}
		if f, err := os.Open(filepath.Join(s.dir(key), e.name)); err == nil {
			buf := make([]byte, headerMax)
			n, _ := f.Read(buf)
			f.Close()
			r, hl := splitHeader(buf[:n])
			sn.Reason, sn.Size = r, e.disk-int64(hl)
		}
		out = append(out, sn)
	}
	return out
}

// Read returns the text of one snapshot (the header is stripped).
func (s *Store) Read(key, name string) ([]byte, error) {
	if !validKey(key) || filepath.Base(name) != name {
		return nil, fmt.Errorf("history: bad name %q", name)
	}
	data, err := os.ReadFile(filepath.Join(s.dir(key), name))
	if err != nil {
		return nil, err
	}
	_, hl := splitHeader(data)
	return data[hl:], nil
}

// Keys returns every key that has a folder, in no particular order.
func (s *Store) Keys() []string {
	ents, err := os.ReadDir(s.root)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && validKey(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Promote moves a scratch's history to the key of the file it became (Save
// As, P3-5). If the target key already has history the two are merged: snapshot
// names are unique, so they are simply moved over. meta is written to the
// target. A missing source is not an error.
func (s *Store) Promote(fromKey, toKey string, meta Meta) error {
	if !validKey(fromKey) || !validKey(toKey) {
		return errors.New("history: bad key")
	}
	if fromKey == toKey {
		return nil
	}
	from, to := s.dir(fromKey), s.dir(toKey)
	if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := os.MkdirAll(s.root, dirMode); err != nil {
		return err
	}
	if _, err := os.Stat(to); errors.Is(err, fs.ErrNotExist) {
		// Fast path: one rename of the whole folder. It fails only if another
		// instance created the target just now; then we merge below.
		if err := renameRetry(from, to); err == nil {
			s.writeMeta(to, meta)
			return nil
		}
	}
	if err := os.MkdirAll(to, dirMode); err != nil {
		return err
	}
	for _, e := range s.entries(fromKey) {
		if err := renameRetry(filepath.Join(from, e.name), filepath.Join(to, e.name)); err != nil {
			return err
		}
	}
	s.writeMeta(to, meta)
	_ = os.Remove(filepath.Join(from, metaName))
	_ = os.Remove(from) // fails harmlessly if a snapshot arrived meanwhile
	return nil
}

// renameRetry renames, retrying for a short while on Windows, where another
// process (an antivirus scan, a second PAD listing the folder) may briefly
// hold the path open.
func renameRetry(src, dst string) error {
	deadline := time.Now().Add(renameWait)
	delay := 5 * time.Millisecond
	for {
		err := os.Rename(src, dst)
		if err == nil || runtime.GOOS != "windows" || errors.Is(err, fs.ErrNotExist) || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}

// removeRetry deletes a snapshot file, retrying briefly on Windows. A file
// that is already gone (the other instance pruned it too) counts as deleted.
func removeRetry(path string) error {
	deadline := time.Now().Add(renameWait)
	delay := 5 * time.Millisecond
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if runtime.GOOS != "windows" || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}

// Prune applies the retention caps (P3-5): per key, then per pool. It is safe
// to run while PAD is writing, and while another instance prunes: a file that
// is already gone is fine. Errors on single files are skipped; the first one
// is returned after the pass.
func (s *Store) Prune() error {
	lim := s.Limits
	now := s.now().UnixNano()
	var first error
	note := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}

	var all []entry // survivors of the per-key pass
	var total int64
	for _, key := range s.Keys() {
		es := s.entries(key) // newest first
		var keep []entry
		for i, e := range es {
			drop := false
			switch {
			case lim.PerKey > 0 && i >= lim.PerKey:
				drop = true
			case i >= lim.KeepNewest && lim.MaxAge > 0 && now-e.ns > int64(lim.MaxAge):
				drop = true
			}
			if drop {
				note(removeRetry(filepath.Join(s.dir(key), e.name)))
			} else {
				keep = append(keep, e)
				total += e.disk
			}
		}
		all = append(all, keep...)
		if len(keep) == 0 {
			s.removeEmpty(key)
		}
	}

	if lim.PoolMax > 0 && total > lim.PoolMax {
		sort.Slice(all, func(i, j int) bool {
			if all[i].ns != all[j].ns {
				return all[i].ns < all[j].ns
			}
			return all[i].name < all[j].name
		})
		left := map[string]int{} // key -> snapshots left
		for _, e := range all {
			left[e.key]++
		}
		for _, e := range all {
			if total <= lim.PoolTarget {
				break
			}
			if err := removeRetry(filepath.Join(s.dir(e.key), e.name)); err != nil {
				note(err)
				continue
			}
			total -= e.disk
			left[e.key]--
		}
		for key, n := range left {
			if n == 0 {
				s.removeEmpty(key)
			}
		}
	}
	return first
}

// removeEmpty deletes a key's folder when no snapshot is left. os.Remove
// refuses a folder that still has files, so a snapshot another instance wrote
// a moment ago is safe (Add rewrites meta.json when it is missing).
func (s *Store) removeEmpty(key string) {
	if len(s.entries(key)) > 0 {
		return
	}
	d := s.dir(key)
	_ = os.Remove(filepath.Join(d, metaName))
	_ = os.Remove(d)
}
