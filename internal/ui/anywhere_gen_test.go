package ui

import (
	crand "crypto/rand"
	"fmt"
	mrand "math/rand"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/pool"
)

// genScratch is one generated scratch.
type genScratch struct {
	ID, Title, Path, Label string
	Mod                    time.Time
}

var (
	genNames  = strings.Fields("priya marcus chen olga dmitri aisha tom lena raj sofia ben yuki carlos nina omar hannah felix maya victor zoe")
	genTopics = strings.Fields(`invoice budget roadmap onboarding migration kubernetes postgres retro hiring offsite pricing contract audit backup
		latency dashboard billing refund webhook schema cache deploy rollback incident standup sprint estimate proposal draft outline recipe
		itinerary playlist workout taxes insurance mortgage garden bicycle camera laptop router printer thesis abstract reading podcast
		newsletter landing wireframe prototype benchmark profiling regex parser tokenizer compiler linker kernel driver firmware sensor
		telemetry alerting oncall runbook postmortem checklist glossary template snippet bookmark passport visa flight hotel wedding
		birthday groceries laundry plumber`)
	genVerbs = strings.Fields("call email fix review write plan update schedule ask buy research refactor debug test ship cancel renew compare summarize")
	genSyl   = strings.Fields("ka ve lo mi ra tu sen dor bel nex ori qua zel pho tri mon")
)

// genTitle makes a title like the first line of a real scratch: a mix of
// to-dos, meeting notes, topic lists and project-code lines.
func genTitle(r *rand.Rand) string {
	pick := func(s []string) string { return s[r.IntN(len(s))] }
	code := func() string { return pick(genSyl) + pick(genSyl) + pick(genSyl) }
	switch r.IntN(8) {
	case 0:
		return fmt.Sprintf("%s %s with %s", pick(genVerbs), pick(genTopics), pick(genNames))
	case 1:
		return fmt.Sprintf("%s notes %d", pick(genTopics), 1+r.IntN(40))
	case 2:
		return fmt.Sprintf("meeting %s %s 2026-%02d-%02d", pick(genNames), pick(genTopics), 1+r.IntN(12), 1+r.IntN(28))
	case 3:
		return fmt.Sprintf("TODO %s %s", pick(genVerbs), pick(genTopics))
	case 4:
		return fmt.Sprintf("%s %s ideas", pick(genTopics), pick(genTopics))
	case 5:
		return fmt.Sprintf("%s: %s %s", code(), pick(genTopics), pick(genVerbs))
	case 6:
		return fmt.Sprintf("%s %s %s", code(), pick(genTopics), pick(genNames))
	}
	return fmt.Sprintf("%s %s %s %s", pick(genVerbs), pick(genTopics), "and", pick(genTopics))
}

// fillPool writes n scratches straight into the pool folder (fast, no fsync):
// IDs spread over the last year, bodies bodyBytes long. labels, if given, are
// assigned round-robin to every fifth scratch.
func fillPool(t testing.TB, poolDir string, n, bodyBytes int, seed uint64, labels ...string) []genScratch {
	t.Helper()
	tr := rand.New(rand.NewPCG(seed, seed^1))
	return fillPoolWith(t, poolDir, n, bodyBytes, seed, func() string { return genTitle(tr) }, labels...)
}

// fillPoolWith is fillPool with the title source given.
func fillPoolWith(t testing.TB, poolDir string, n, bodyBytes int, seed uint64, title func() string, labels ...string) []genScratch {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	now := time.Now()
	for _, l := range labels {
		if err := os.MkdirAll(filepath.Join(poolDir, l), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	body := strings.Repeat("lorem ipsum dolor sit amet\n", bodyBytes/27+1)[:bodyBytes]
	var out []genScratch
	for i := 0; i < n; i++ {
		age := time.Duration(r.Int64N(int64(365 * 24 * time.Hour)))
		mod := now.Add(-age)
		id, err := pool.NewID(mod, cryptoReader{})
		if err != nil {
			t.Fatal(err)
		}
		g := genScratch{ID: id, Title: title(), Mod: mod}
		if len(labels) > 0 && i%5 == 0 {
			g.Label = labels[(i/5)%len(labels)]
		}
		g.Path = filepath.Join(poolDir, g.Label, id+".txt")
		if err := os.WriteFile(g.Path, []byte(g.Title+"\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(g.Path, mod, mod); err != nil {
			t.Fatal(err)
		}
		out = append(out, g)
	}
	return out
}

type cryptoReader struct{}

func (cryptoReader) Read(p []byte) (int, error) { return crand.Read(p) }

// zipfTitler models a large vocabulary: 4 000 pseudo-words (consonant-vowel
// patterns, 4 to 9 letters) drawn with a Zipf law, so a few words are very
// common and most are rare, as in real notes. A title is 2 to 6 words, now
// and then followed by a number.
func zipfTitler(seed int64) func() string {
	r := mrand.New(mrand.NewSource(seed))
	const cons, vows = "bcdfghjklmnprstvwz", "aeiou"
	vocab := make([]string, 4000)
	for i := range vocab {
		n := 4 + r.Intn(6)
		var b strings.Builder
		for j := 0; j < n; j++ {
			if j%2 == 0 {
				b.WriteByte(cons[r.Intn(len(cons))])
			} else {
				b.WriteByte(vows[r.Intn(len(vows))])
			}
		}
		vocab[i] = b.String()
	}
	z := mrand.NewZipf(r, 1.05, 10, uint64(len(vocab)-1))
	return func() string {
		n := 2 + r.Intn(5)
		parts := make([]string, n)
		for i := range parts {
			parts[i] = vocab[z.Uint64()]
		}
		switch r.Intn(6) {
		case 0:
			parts = append(parts, fmt.Sprint(1+r.Intn(500)))
		case 1, 2: // a ticket or code name: high-entropy, like real notes have
			parts = append(parts, fmt.Sprintf("%c%c%d", 'a'+r.Intn(26), 'a'+r.Intn(26), 1000+r.Intn(9000)))
		}
		return strings.Join(parts, " ")
	}
}
