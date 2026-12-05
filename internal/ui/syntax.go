package ui

import (
	"path/filepath"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/syntax"
	"github.com/tilleti/pad/internal/term/api"
)

// Syntax highlighting (P3-7). The lexing never runs on the event loop:
//
//	draw        notices the buffer version moved and starts a debounce timer
//	timer       (own goroutine) posts "fire" to the event loop
//	fire        (event loop) copies the buffer's lines, starts a worker
//	worker      (own goroutine) lexes the copy and posts the result
//	apply       (event loop) keeps the result if it is still wanted
//
// The result is tagged with the buffer version it was computed for. Drawing
// uses it only for lines before the first line that differs from the text it
// was computed for; later lines are plain until a newer result arrives. So a
// result is never applied to text it does not describe, and typing never
// waits for the lexer.

// synDebounce is the pause after an edit before the lexer starts (a variable
// so tests can shorten it).
var synDebounce = 30 * time.Millisecond

// synState is one tab's highlighting state. Only the event loop touches it
// (the timer and worker goroutines reach it through WS.Post).
type synState struct {
	ext string
	lex *syntax.Lexer
	gen int // bumped when the language or the toggle changes; stale results are dropped

	res     *syntax.Result
	reqVer  uint64 // buffer version of the last snapshot
	haveReq bool
	timer   bool // a debounce timer is pending
	running bool // a worker is lexing

	cut    int // first line whose spans are not valid for the current text
	cutRes *syntax.Result
	cutVer uint64
}

// lineSyn is the spans of the line being drawn.
type lineSyn struct{ sp []syntax.Span }

// at is the style of the cluster starting at byte offset off in the line.
func (l lineSyn) at(off int) api.Style {
	sp := l.sp
	lo, hi := 0, len(sp)
	for lo < hi { // first span ending after off
		m := (lo + hi) / 2
		if sp[m].End <= off {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(sp) && sp[lo].Start <= off {
		return classStyle[sp[lo].Class]
	}
	return api.StyleDefault
}

// classStyle maps token classes to terminal styles; the terminal maps those
// to its own ANSI colours (internal/term).
var classStyle = [...]api.Style{
	syntax.Plain:   api.StyleDefault,
	syntax.Keyword: api.StyleKeyword,
	syntax.String:  api.StyleString,
	syntax.Comment: api.StyleComment,
	syntax.Number:  api.StyleNumber,
	syntax.Type:    api.StyleType,
	syntax.Punct:   api.StylePunct,
}

// forLine returns the spans to draw on a line: those of the last result for
// lines before the first edited line, none after it. A nil state has none.
func (s *synState) forLine(line int) lineSyn {
	if s == nil || s.res == nil || s.res.Skipped || line >= s.cut || line >= len(s.res.Spans) {
		return lineSyn{}
	}
	return lineSyn{s.res.Spans[line]}
}

func docExt(d *app.Doc) string {
	if d.Kind == app.Scratch {
		return d.Ext
	}
	return filepath.Ext(d.Path)
}

// synPrepare runs before each draw of e: it follows the document's language
// and the toggle, works out which lines the last result still describes, and
// starts the debounce timer when the text moved on.
func (a *App) synPrepare(e *Editor, d *app.Doc) {
	if e.syn == nil {
		e.syn = &synState{}
	}
	s := e.syn
	ext := docExt(d)
	if lex := syntax.LexerFor(ext); ext != s.ext || lex != s.lex {
		s.ext, s.lex = ext, lex
		s.reset()
	}
	if e.synOff || s.lex == nil {
		if s.res != nil || s.running || s.haveReq {
			s.reset()
		}
		return
	}
	v := e.Buf.Version()
	if s.res != nil && (s.cutRes != s.res || s.cutVer != v) {
		s.cut = s.res.FirstChanged(e.Buf.LineCount(), e.Buf.Line)
		s.cutRes, s.cutVer = s.res, v
	}
	if (!s.haveReq || s.reqVer != v) && !s.timer {
		s.timer = true
		delay := synDebounce
		if !s.haveReq {
			delay = 0 // first look at this text: no need to wait for typing to settle
		}
		time.AfterFunc(delay, func() {
			a.WS.Post(func() { s.timer = false; a.synFire(e, s) })
		})
	}
}

// reset drops the result and any work in flight (their outcome is ignored).
func (s *synState) reset() {
	s.gen++
	s.res, s.cutRes, s.haveReq = nil, nil, false
}

// synFire copies the buffer's lines and lexes them on a worker goroutine.
func (a *App) synFire(e *Editor, s *synState) {
	if s.running || e.synOff || s.lex == nil {
		return // a finished worker redraws, and the next draw starts the timer again
	}
	n := e.Buf.LineCount()
	lines := make([]string, n) // strings are immutable: sharing them with the worker is safe
	for i := range lines {
		lines[i] = e.Buf.Line(i)
	}
	v, gen, lex := e.Buf.Version(), s.gen, s.lex
	s.reqVer, s.haveReq, s.running = v, true, true
	go func() {
		r := lex.Highlight(v, lines)
		a.WS.Post(func() {
			s.running = false
			if s.gen == gen && (s.res == nil || r.Version >= s.res.Version) {
				s.res = r
			}
		})
	}()
}

// idle reports that nothing is pending for a buffer at this version (for tests).
func (s *synState) idle(version uint64) bool {
	return s.lex == nil || !s.timer && !s.running && s.haveReq && s.reqVer == version
}
