package pool

import (
	"errors"
	"io"
	"strings"
	"time"
)

// alphabet is Crockford base32, lowercase (no i, l, o, u). Its byte order
// matches its value order, so string order equals numeric order.
const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"

const idLen = 26

// encodeID lays out a ULID: 10 chars of 48-bit millis, 16 chars of 80 random bits.
func encodeID(ms uint64, r [10]byte) string {
	var b [idLen]byte
	for i := 9; i >= 0; i-- {
		b[i] = alphabet[ms&31]
		ms >>= 5
	}
	var acc uint
	bits, idx := 0, 10
	for _, x := range r {
		acc = acc<<8 | uint(x)
		bits += 8
		for bits >= 5 {
			bits -= 5
			b[idx] = alphabet[(acc>>uint(bits))&31]
			idx++
		}
		acc &= 1<<uint(bits) - 1
	}
	return string(b[:])
}

// NewID returns a 26-character ULID-layout ID (D-33) for time now, drawing 80
// random bits from rnd. It is stateless; Pool adds monotonic ordering.
func NewID(now time.Time, rnd io.Reader) (string, error) {
	ms := now.UnixMilli()
	if ms < 0 {
		return "", errors.New("pool: time before 1970")
	}
	var r [10]byte
	if _, err := io.ReadFull(rnd, r[:]); err != nil {
		return "", err
	}
	return encodeID(uint64(ms), r), nil
}

// IsID reports whether s is a well-formed scratch ID: 26 characters from the
// alphabet, first character at most '7' (48 bits of time fit in 50).
func IsID(s string) bool {
	if len(s) != idLen || s[0] > '7' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(alphabet, s[i]) < 0 {
			return false
		}
	}
	return true
}

// incr adds one to r as a big-endian number; false on overflow.
func incr(r *[10]byte) bool {
	for i := 9; i >= 0; i-- {
		r[i]++
		if r[i] != 0 {
			return true
		}
	}
	return false
}

// newID returns the next ID for this pool. Within one millisecond (or if the
// clock steps backwards) the random part of the previous ID is incremented, as
// in monotonic ULID, so IDs always sort in creation order.
func (p *Pool) newID() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ms := p.now().UnixMilli()
	if ms < 0 {
		return "", errors.New("pool: time before 1970")
	}
	if p.started && uint64(ms) <= p.lastMS {
		if incr(&p.lastRand) {
			return encodeID(p.lastMS, p.lastRand), nil
		}
		ms = int64(p.lastMS) + 1 // 80-bit overflow: move to the next ms
	}
	var r [10]byte
	if _, err := io.ReadFull(p.rnd, r[:]); err != nil {
		return "", err
	}
	p.started, p.lastMS, p.lastRand = true, uint64(ms), r
	return encodeID(uint64(ms), r), nil
}
