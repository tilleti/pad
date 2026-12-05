package history

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// clock is a hand-moved time source (app.FakeClock cannot be imported here:
// app imports history).
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	return New(filepath.Join(t.TempDir(), "history"), c.Now), c
}

func mustAdd(t *testing.T, s *Store, key, text string, r Reason) Snapshot {
	t.Helper()
	sn, added, err := s.Add(key, Meta{ID: key, Title: "T"}, []byte(text), r)
	if err != nil {
		t.Fatal(err)
	}
	if !added {
		t.Fatalf("snapshot %q not added", text)
	}
	return sn
}

func TestNamesAndReadList(t *testing.T) {
	s, c := newStore(t)
	a := mustAdd(t, s, "k1", "one\n", Opened)
	c.Advance(time.Second)
	b := mustAdd(t, s, "k1", "two\n", Saved)

	re := regexp.MustCompile(`^\d{19}-[a-z0-9]{4}\.snap$`)
	for _, sn := range []Snapshot{a, b} {
		if !re.MatchString(sn.Name) {
			t.Errorf("bad name %q", sn.Name)
		}
	}
	if !strings.HasPrefix(a.Name, fmt.Sprint(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC).UnixNano())) {
		t.Errorf("name %q does not start with the clock's unix ns", a.Name)
	}

	l := s.List("k1")
	if len(l) != 2 || l[0].Name != b.Name || l[1].Name != a.Name {
		t.Fatalf("want newest first [b a], got %+v", l)
	}
	if l[0].Reason != Saved || l[1].Reason != Opened {
		t.Errorf("reasons: %+v", l)
	}
	if l[0].Size != 4 || !l[0].Time.Equal(b.Time) {
		t.Errorf("size/time: %+v vs %+v", l[0], b)
	}
	got, err := s.Read("k1", l[1].Name)
	if err != nil || string(got) != "one\n" {
		t.Errorf("Read = %q, %v", got, err)
	}
	if m := s.ReadMeta("k1"); m.ID != "k1" || m.Title != "T" {
		t.Errorf("meta = %+v", m)
	}
	if s.List("nope") != nil {
		t.Error("unknown key should list nothing")
	}
	if _, err := s.Read("k1", "../x"); err == nil {
		t.Error("path traversal accepted")
	}
	if _, _, err := s.Add("../x", Meta{}, []byte("x"), Idle); err == nil {
		t.Error("bad key accepted")
	}
}

func TestTextIsKeptByteForByte(t *testing.T) {
	s, _ := newStore(t)
	text := "pad-snapshot 1 reason=fake\r\n\x00 ünï\n"
	sn := mustAdd(t, s, "k", text, Idle)
	got, err := s.Read("k", sn.Name)
	if err != nil || string(got) != text {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestDedupe(t *testing.T) {
	s, c := newStore(t)
	mustAdd(t, s, "k", "same", Opened)
	c.Advance(time.Second)
	sn, added, err := s.Add("k", Meta{}, []byte("same"), Idle)
	if err != nil || added {
		t.Fatalf("identical text stored again: added=%v err=%v", added, err)
	}
	if sn.Reason != Opened {
		t.Errorf("dedupe should return the newest existing snapshot, got %+v", sn)
	}
	mustAdd(t, s, "k", "different", Idle)
	// Only the newest is compared: going back to the first text is a change.
	mustAdd(t, s, "k", "same", Saved)
	if n := len(s.List("k")); n != 3 {
		t.Errorf("want 3 snapshots, got %d", n)
	}
}

func TestPerKeyCaps(t *testing.T) {
	s, c := newStore(t)
	// 120 snapshots, one per minute: the 100 newest stay.
	for i := 0; i < 120; i++ {
		mustAdd(t, s, "k", fmt.Sprint("v", i), Idle)
		c.Advance(time.Minute)
	}
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	l := s.List("k")
	if len(l) != 100 {
		t.Fatalf("kept %d, want 100", len(l))
	}
	if got, _ := s.Read("k", l[0].Name); string(got) != "v119" {
		t.Errorf("newest = %q", got)
	}
	if got, _ := s.Read("k", l[99].Name); string(got) != "v20" {
		t.Errorf("oldest kept = %q", got)
	}
}

func TestAgeCapKeepsNewestTen(t *testing.T) {
	s, c := newStore(t)
	for i := 0; i < 15; i++ {
		mustAdd(t, s, "old", fmt.Sprint("o", i), Idle)
		c.Advance(time.Minute)
	}
	c.Advance(31 * 24 * time.Hour) // everything above is now older than 30 days
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	l := s.List("old")
	if len(l) != 10 {
		t.Fatalf("old key kept %d, want the newest 10", len(l))
	}
	if got, _ := s.Read("old", l[0].Name); string(got) != "o14" {
		t.Errorf("newest = %q", got)
	}

	// A mix: 3 fresh snapshots on top of 15 old ones. The 10 newest are kept
	// regardless of age, so 3 fresh + 7 old.
	for i := 0; i < 15; i++ {
		mustAdd(t, s, "mix", fmt.Sprint("m", i), Idle)
		c.Advance(time.Minute)
	}
	c.Advance(31 * 24 * time.Hour)
	for i := 0; i < 3; i++ {
		mustAdd(t, s, "mix", fmt.Sprint("f", i), Idle)
		c.Advance(time.Minute)
	}
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List("mix")); n != 10 {
		t.Errorf("mix kept %d, want 10", n)
	}
	// And one that has 12 recent snapshots keeps all 12 (age rule not hit).
	for i := 0; i < 12; i++ {
		mustAdd(t, s, "fresh", fmt.Sprint("x", i), Idle)
		c.Advance(time.Minute)
	}
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if n := len(s.List("fresh")); n != 12 {
		t.Errorf("fresh kept %d, want 12", n)
	}
}

func TestPoolCap(t *testing.T) {
	s, c := newStore(t)
	s.Limits.PoolMax = 1000
	s.Limits.PoolTarget = 600
	big := strings.Repeat("x", 100)
	// Interleave two keys so "oldest across all keys" is observable.
	for i := 0; i < 8; i++ {
		for _, k := range []string{"a", "b"} {
			mustAdd(t, s, k, fmt.Sprintf("%s%d%s", k, i, big), Idle)
			c.Advance(time.Second)
		}
	}
	if total := diskTotal(t, s); total <= 1000 {
		t.Fatalf("setup: %d bytes, want over the cap", total)
	}
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if total := diskTotal(t, s); total > 600 {
		t.Errorf("after prune %d bytes, want at most 600", total)
	}
	// What is left is the newest: both keys still have their last snapshot,
	// and the oldest are gone.
	la, lb := s.List("a"), s.List("b")
	if len(la) == 0 || len(lb) == 0 {
		t.Fatalf("a=%d b=%d", len(la), len(lb))
	}
	if got, _ := s.Read("a", la[0].Name); !strings.HasPrefix(string(got), "a7") {
		t.Errorf("newest a = %.3s", got)
	}
	if len(la)+len(lb) >= 16 || len(la) < 2 {
		t.Errorf("unexpected survivors a=%d b=%d", len(la), len(lb))
	}

	// A key emptied by the pool cap loses its folder.
	s.Limits.PoolTarget = 0
	s.Limits.PoolMax = 1
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if k := s.Keys(); len(k) != 0 {
		t.Errorf("keys left: %v", k)
	}
}

func diskTotal(t *testing.T, s *Store) int64 {
	t.Helper()
	var n int64
	for _, k := range s.Keys() {
		for _, e := range s.entries(k) {
			n += e.disk
		}
	}
	return n
}

func TestPromoteRename(t *testing.T) {
	s, c := newStore(t)
	mustAdd(t, s, "scratch1", "a", Opened)
	c.Advance(time.Second)
	mustAdd(t, s, "scratch1", "b", Idle)
	fk := FileKey("/work/notes.txt")
	if len(fk) != 16 {
		t.Fatalf("file key %q", fk)
	}
	meta := Meta{Path: "/work/notes.txt", Title: "notes.txt"}
	if err := s.Promote("scratch1", fk, meta); err != nil {
		t.Fatal(err)
	}
	if s.List("scratch1") != nil {
		t.Error("source history still there")
	}
	if _, err := os.Stat(s.dir("scratch1")); !os.IsNotExist(err) {
		t.Error("source folder not gone")
	}
	if l := s.List(fk); len(l) != 2 {
		t.Fatalf("target has %d snapshots", len(l))
	}
	if m := s.ReadMeta(fk); m != meta {
		t.Errorf("meta = %+v", m)
	}
	// A missing source is fine.
	if err := s.Promote("gone", fk, meta); err != nil {
		t.Errorf("missing source: %v", err)
	}
}

func TestPromoteMerges(t *testing.T) {
	s, c := newStore(t)
	fk := FileKey("/work/f.txt")
	mustAdd(t, s, fk, "file-old", Opened)
	c.Advance(time.Second)
	mustAdd(t, s, "scr", "scratch-text", Idle)
	c.Advance(time.Second)
	mustAdd(t, s, fk, "file-new", Saved)
	meta := Meta{Path: "/work/f.txt", Title: "f.txt"}
	if err := s.Promote("scr", fk, meta); err != nil {
		t.Fatal(err)
	}
	l := s.List(fk)
	if len(l) != 3 {
		t.Fatalf("merged has %d", len(l))
	}
	var texts []string
	for _, sn := range l {
		b, _ := s.Read(fk, sn.Name)
		texts = append(texts, string(b))
	}
	if strings.Join(texts, ",") != "file-new,scratch-text,file-old" {
		t.Errorf("order %v", texts)
	}
	if _, err := os.Stat(s.dir("scr")); !os.IsNotExist(err) {
		t.Error("source folder not removed")
	}
	if s.ReadMeta(fk) != meta {
		t.Errorf("meta %+v", s.ReadMeta(fk))
	}
}

// Two stores (two instances) writing into one folder at the same moment, with
// the same clock reading: names must still be unique and nothing lost.
func TestTwoWritersAtOnce(t *testing.T) {
	s1, _ := newStore(t)
	frozen := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s1.now = func() time.Time { return frozen }
	s2 := New(s1.Root(), func() time.Time { return frozen })

	const n = 25
	var wg sync.WaitGroup
	for w, s := range []*Store{s1, s2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < n; i++ {
				text := fmt.Sprintf("w%d-%d", w, i)
				if _, _, err := s.Add("shared", Meta{ID: "shared"}, []byte(text), Idle); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	l := s1.List("shared")
	if len(l) != 2*n {
		t.Fatalf("%d snapshots, want %d", len(l), 2*n)
	}
	seen := map[string]bool{}
	for _, sn := range l {
		b, err := s1.Read("shared", sn.Name)
		if err != nil {
			t.Fatal(err)
		}
		seen[string(b)] = true
	}
	if len(seen) != 2*n {
		t.Errorf("%d distinct texts, want %d", len(seen), 2*n)
	}
}

func TestPruneWhileWriting(t *testing.T) {
	s, c := newStore(t)
	for i := 0; i < 30; i++ {
		mustAdd(t, s, "k", fmt.Sprint(i), Idle)
		c.Advance(time.Minute)
	}
	s.Limits.PerKey = 5
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = s.Prune()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if _, _, err := s.Add("k", Meta{}, []byte(fmt.Sprint("n", i)), Idle); err != nil {
				t.Error(err)
			}
		}
	}()
	wg.Wait()
	if len(s.List("k")) == 0 {
		t.Error("history vanished")
	}
}

func TestForeignFilesTolerated(t *testing.T) {
	s, _ := newStore(t)
	dir := s.dir("k")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "5-abcd.snap"), []byte("plain text"), 0o600) // no header
	os.WriteFile(filepath.Join(dir, "junk.txt"), []byte("x"), 0o600)
	l := s.List("k")
	if len(l) != 1 || l[0].Reason != "" || l[0].Size != 10 {
		t.Fatalf("list = %+v", l)
	}
	if b, _ := s.Read("k", l[0].Name); string(b) != "plain text" {
		t.Errorf("read %q", b)
	}
}

// TestSameNameIsNotReused: a snapshot name already on disk (another instance,
// same nanosecond, same random letters) is never written over.
func TestSameNameIsNotReused(t *testing.T) {
	s, _ := newStore(t)
	frozen := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return frozen }
	names := []string{"aaaa", "aaaa", "bbbb"}
	old := randName
	randName = func() string { n := names[0]; names = names[1:]; return n }
	defer func() { randName = old }()

	for _, text := range []string{"first", "second"} {
		if _, _, err := s.Add("k", Meta{ID: "k"}, []byte(text), Idle); err != nil {
			t.Fatal(err)
		}
	}
	l := s.List("k")
	if len(l) != 2 {
		t.Fatalf("%d snapshots, want 2", len(l))
	}
	for _, want := range []string{"first", "second"} {
		found := false
		for _, sn := range l {
			if b, _ := s.Read("k", sn.Name); string(b) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q lost", want)
		}
	}
}
