package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/lsp"
)

// The language server manager (P4-6 to P4-11). Generic pieces (the table,
// roots, mirrors, the process, the sender, document sync) live in
// internal/lsp; this file and lsp_doc.go, lsp_request.go and lsp_info.go tie
// them to tabs.
//
// Model: one lspServer per (language, project root), holding at most one
// running instance (lspInst: a process plus its client) and the tabs attached
// to it. A tab attaches when it is shown and its extension has a server;
// every Tick reconciles each tab with what it should be attached to (so Set
// Language, Save As, "Toggle for This Tab", settings changes and crashes are
// all the same code path: the wanted state changed, so detach and attach).
//
// Threading: all state here belongs to the UI goroutine. Work that waits (a
// process start, a mirror write, a shutdown) runs on goroutines that only
// touch captured data and hand their outcome back through the results
// channel, the same as autosave. Nothing on the UI goroutine ever waits for a
// server: document changes are queued for the server's sender goroutine.
// StartLSP must be called to switch any of it on (like StartWatching), so a
// workspace in a test or a script starts no processes.

// Timing and limits (P4-6, P4-7).
const (
	// LSPFlushDelay is the longest an edit waits before it is sent to the
	// server: a burst of keys becomes one didChange.
	LSPFlushDelay = 50 * time.Millisecond
	// LSPIdleStop is how long a server runs after its last document closed.
	LSPIdleStop = 60 * time.Second
	// LSPQuitWait is how long quitting waits for servers to exit before
	// killing them, in total however many there are.
	LSPQuitWait = 500 * time.Millisecond
	// LSPMaxDocBytes is the largest buffer sent to a server.
	LSPMaxDocBytes = 10 << 20
	// LSPCrashWindow and LSPMaxRestarts: a server that crashes more than
	// LSPMaxRestarts times within LSPCrashWindow is given up on.
	LSPCrashWindow = 5 * time.Minute
	LSPMaxRestarts = 3
)

// lspState is the manager's state, all on the UI goroutine.
type lspState struct {
	on      bool // StartLSP was called
	closing bool // Shutdown began: no new work
	down    bool // the servers were shut down
	table   *lsp.Table
	dir     string // <state>/lsp
	mirrors lsp.Mirrors
	look    lsp.LookPath // exec.LookPath; tests replace it
	langs   map[string]*lspLang
	servers []*lspServer
	shown   []*Doc
	onDiag  func(*Doc) // diagnostics of a tab changed
	diagGen uint64     // last LSPDiagnostics.Gen handed out

	quit chan struct{}  // closed at shutdown: background work stops posting
	bg   sync.WaitGroup // background goroutines

	initTimeout time.Duration // tests: overrides every server's initialize limit
}

// lspLang is what is known about one language across its servers.
type lspLang struct {
	looked  bool     // cmd and found are valid
	found   bool     // a candidate command is on PATH
	cmd     []string // the command found (full path first)
	hinted  bool     // the "No X language server" hint was shown
	crashes []time.Time
	stopped bool // gave up after repeated crashes
	lastErr string
	log     *lsp.Log
}

// lspServer is one (language, root).
type lspServer struct {
	key, root string
	spec      *lsp.Spec
	fp        string // fingerprint of the spec the running instance was started with
	inst      *lspInst
	pending   *lspInst // starting
	docs      map[*Doc]bool
	byURI     map[string]*Doc
	idleSince time.Time // when its last tab detached; zero while it has tabs
}

// lspInst is one process of a server. stop is closed when the instance is
// abandoned (stopped, crashed or shut down): messages still coming from it are
// dropped, and a start in progress is cancelled.
type lspInst struct {
	srv  *lsp.Server // set when initialize succeeded
	stop chan struct{}
	once sync.Once
	name string // command name, for messages
}

func (i *lspInst) abandon() { i.once.Do(func() { close(i.stop) }) }

// StartLSP switches the language server manager on: servers start lazily when
// a tab that needs one is shown. cmd/pad calls it after the first frame, so
// startup time does not change; tests that never call it get no servers. It
// also sweeps scratch mirrors left over from deleted scratches, off the UI
// goroutine. Calling it again does nothing.
func (ws *Workspace) StartLSP() {
	st := &ws.lsp
	if st.on {
		return
	}
	st.on = true
	st.dir = filepath.Join(ws.stateDir, "lsp")
	st.mirrors = lsp.Mirrors{Root: filepath.Join(st.dir, "scratch")}
	if st.look == nil {
		st.look = exec.LookPath
	}
	st.langs = map[string]*lspLang{}
	st.quit = make(chan struct{})
	st.table = lsp.BuildTable(ws.Settings())
	ws.OnSettingsChange(ws.lspSettingsChanged)

	open := map[string]bool{}
	for _, d := range ws.docs {
		if d.Kind == Scratch && d.ID != "" {
			open[d.ID] = true
		}
	}
	ws.lspBackground(func() func() {
		// Titles are not needed, only IDs: say every title is known so the
		// listing reads no files.
		list, err := ws.pool.ListReuse(func(string, time.Time, int64) (string, bool) { return "", true })
		if err == nil {
			live := make(map[string]bool, len(list))
			for _, s := range list {
				live[s.ID] = true
			}
			st.mirrors.Sweep(func(id string) bool { return live[id] || open[id] })
		}
		return func() {}
	})
	ws.lspReconcileAll()
}

// LSPStarted reports whether StartLSP was called.
func (ws *Workspace) LSPStarted() bool { return ws.lsp.on }

// SetShownDocs tells the manager which tabs are on screen (the active one is
// always counted): a server starts for a shown tab, not for tabs left in the
// background. The UI calls it when panes change.
func (ws *Workspace) SetShownDocs(docs []*Doc) { ws.lsp.shown = docs }

func (ws *Workspace) lspShown(d *Doc) bool {
	if len(ws.docs) > 0 && ws.docs[ws.active] == d {
		return true
	}
	for _, s := range ws.lsp.shown {
		if s == d {
			return true
		}
	}
	return false
}

// lspPost hands f to the UI goroutine unless inst was abandoned or the
// workspace is shutting down; it reports whether f was queued. It blocks only
// while the results queue is full, on a goroutine of the server, never the UI.
func (ws *Workspace) lspPost(inst *lspInst, f func()) bool {
	var stop <-chan struct{}
	if inst != nil {
		stop = inst.stop
	}
	select {
	case ws.results <- f:
		return true
	case <-stop:
		return false
	case <-ws.lsp.quit:
		return false
	}
}

// lspPostAlways is lspPost for outcomes someone is waiting for (a request's
// callback): only shutdown drops them.
func (ws *Workspace) lspPostAlways(f func()) bool { return ws.lspPost(nil, f) }

// lspBackground runs t on a goroutine and applies the func it returns on the
// UI goroutine. Unlike launch it is not counted by Drain: quitting must not
// wait for it.
func (ws *Workspace) lspBackground(t task) {
	ws.lsp.bg.Add(1)
	go func() {
		defer ws.lsp.bg.Done()
		apply := t()
		ws.lspPostAlways(apply)
	}()
}

func (ws *Workspace) lspLang(key string) *lspLang {
	l := ws.lsp.langs[key]
	if l == nil {
		l = &lspLang{}
		ws.lsp.langs[key] = l
	}
	return l
}

// lspLog is the log file of a language, created lazily.
func (ws *Workspace) lspLog(key string) *lsp.Log {
	l := ws.lspLang(key)
	if l.log == nil {
		l.log = lsp.NewLog(ws.lspLogPath(key), lsp.LogMax)
	}
	return l.log
}

func (ws *Workspace) lspLogPath(key string) string {
	return filepath.Join(ws.lsp.dir, key+".log")
}

// lspFind looks for the language's command on PATH, once; a restart or a
// settings change looks again.
func (ws *Workspace) lspFind(sp *lsp.Spec) (cmd []string, ok bool) {
	l := ws.lspLang(sp.Key)
	if !l.looked {
		l.cmd, l.found = sp.Find(ws.lsp.look)
		l.looked = true
	}
	return l.cmd, l.found
}

// lspServerFor returns the (language, root) server entry, creating it.
func (ws *Workspace) lspServerFor(sp *lsp.Spec, root string) *lspServer {
	for _, s := range ws.lsp.servers {
		if s.key == sp.Key && s.root == root {
			s.spec = sp
			return s
		}
	}
	s := &lspServer{key: sp.Key, root: root, spec: sp, docs: map[*Doc]bool{}, byURI: map[string]*Doc{}}
	ws.lsp.servers = append(ws.lsp.servers, s)
	return s
}

// lspEnsureStarted starts ls's process when tabs want it and nothing runs.
func (ws *Workspace) lspEnsureStarted(ls *lspServer) {
	if ls.inst != nil || ls.pending != nil || len(ls.docs) == 0 {
		return
	}
	lang := ws.lspLang(ls.key)
	if lang.stopped {
		return
	}
	cmd, ok := ws.lspFind(ls.spec)
	if !ok {
		// A missing server is not an error: highlighting still works. Say so
		// once per language and session, unless something more urgent shows.
		if !lang.hinted && ws.Status == "" {
			lang.hinted = true
			ws.setStatus("No %s language server (LSP: Show Servers)", ls.spec.Name)
		}
		return
	}
	ws.lspStart(ls, cmd)
}

func (ws *Workspace) lspStart(ls *lspServer, cmd []string) {
	sp := ls.spec
	name := strings.TrimSuffix(filepath.Base(cmd[0]), ".exe")
	inst := &lspInst{stop: make(chan struct{}), name: name}
	ls.pending = inst
	ls.fp = sp.Fingerprint()
	timeout := sp.Timeout()
	if ws.lsp.initTimeout > 0 {
		timeout = ws.lsp.initTimeout
	}
	log := ws.lspLog(ls.key)
	dir := ls.root
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		dir = "" // a mirror folder is made when the tab opens
	}
	var env []string
	for k, v := range sp.Env {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	log.Printf("starting %s for %s", strings.Join(cmd, " "), ls.root)
	opt := lsp.ServerOptions{
		Name: name, Command: cmd, Env: env, Dir: dir,
		RootURI: lsp.PathToURI(ls.root), InitOptions: ws.lspInitOptions(sp),
		InitTimeout: timeout, Log: log, Cancel: inst.stop,
		Callbacks: lsp.Callbacks{
			Diagnostics: func(u lsp.DiagnosticsUpdate) {
				ws.lspPost(inst, func() { ws.lspDiagnostics(ls, inst, u) })
			},
			Message: func(level int, text string) {
				ws.lspPost(inst, func() { ws.setStatus("%s: %s", name, text) })
			},
			Exit: func(err error) {
				ws.lspPost(inst, func() { ws.lspEnded(ls, inst, err) })
			},
		},
	}
	ws.lsp.bg.Add(1)
	go func() {
		defer ws.lsp.bg.Done()
		srv, err := lsp.StartServer(opt)
		if !ws.lspPost(inst, func() { ws.lspStarted(ls, inst, srv, err) }) && srv != nil {
			srv.Kill() // nobody is left to use it
		}
	}()
}

// lspStarted is the outcome of a start.
func (ws *Workspace) lspStarted(ls *lspServer, inst *lspInst, srv *lsp.Server, err error) {
	if ls.pending != inst {
		// Abandoned while it was starting (settings changed, restart, idle).
		if srv != nil {
			ws.lspShutdownAsync(srv)
		}
		return
	}
	ls.pending = nil
	if err != nil {
		ws.lspCrashed(ls, inst, fmt.Errorf("could not start: %w", err))
		return
	}
	inst.srv = srv
	ls.inst = inst
	ws.lspReconcileAll() // open the tabs that were waiting
}

// lspEnded is a server that ended by itself.
func (ws *Workspace) lspEnded(ls *lspServer, inst *lspInst, err error) {
	if ls.inst != inst {
		return
	}
	ws.lspCrashed(ls, inst, err)
}

// lspCrashed records a crash or a failed start. The tabs are marked as not
// open on a server; the next reconcile starts a new process and opens them
// again with fresh versions, unless the language crashed too often.
func (ws *Workspace) lspCrashed(ls *lspServer, inst *lspInst, err error) {
	inst.abandon()
	if inst.srv != nil {
		ws.lspKillAsync(inst.srv)
	}
	if ls.inst == inst {
		ls.inst = nil
	}
	for d := range ls.docs {
		if ds := dsFor(d, ls); ds != nil {
			ds.inst, ds.opened, ds.dirty = nil, false, false
		}
	}
	lang := ws.lspLang(ls.key)
	now := ws.clock.Now()
	lang.lastErr = err.Error()
	ws.lspLog(ls.key).Printf("%s: %v", inst.name, err)
	keep := lang.crashes[:0]
	for _, t := range lang.crashes {
		if now.Sub(t) < LSPCrashWindow {
			keep = append(keep, t)
		}
	}
	lang.crashes = append(keep, now)
	if len(lang.crashes) > LSPMaxRestarts {
		lang.stopped = true
		ws.setStatus("%s stopped (crashed %d times)", inst.name, len(lang.crashes))
	}
}

// lspShutdownAsync stops a server politely on a goroutine (never the UI's).
func (ws *Workspace) lspShutdownAsync(srv *lsp.Server) {
	ws.lsp.bg.Add(1)
	go func() {
		defer ws.lsp.bg.Done()
		srv.Shutdown(LSPQuitWait)
	}()
}

func (ws *Workspace) lspKillAsync(srv *lsp.Server) {
	ws.lsp.bg.Add(1)
	go func() {
		defer ws.lsp.bg.Done()
		srv.Kill()
	}()
}

// lspStopInstance stops what runs or starts for ls, leaving its tabs
// attached (they are opened again on the next instance).
func (ws *Workspace) lspStopInstance(ls *lspServer) {
	for _, inst := range []*lspInst{ls.inst, ls.pending} {
		if inst == nil {
			continue
		}
		inst.abandon()
		if inst.srv != nil {
			ws.lspShutdownAsync(inst.srv)
		}
	}
	ls.inst, ls.pending = nil, nil
	for d := range ls.docs {
		if ds := dsFor(d, ls); ds != nil {
			ds.inst, ds.opened, ds.dirty = nil, false, false
		}
	}
}

// lspTick runs from Tick: it attaches and detaches tabs, sends due changes
// and stops servers that have been idle for a minute.
func (ws *Workspace) lspTick(now time.Time) {
	st := &ws.lsp
	if !st.on || st.closing {
		return
	}
	ws.lspReconcileAll()
	keep := st.servers[:0]
	for _, ls := range st.servers {
		if len(ls.docs) == 0 && !ls.idleSince.IsZero() && !now.Before(ls.idleSince.Add(LSPIdleStop)) {
			ws.lspStopInstance(ls)
			continue
		}
		keep = append(keep, ls)
	}
	for i := len(keep); i < len(st.servers); i++ {
		st.servers[i] = nil
	}
	st.servers = keep
	for _, d := range ws.docs {
		ws.lspFlushDue(d, now)
	}
}

// lspDeadline is the next time lspTick has something to do.
func (ws *Workspace) lspDeadline() (t time.Time, ok bool) {
	st := &ws.lsp
	if !st.on || st.closing {
		return
	}
	consider := func(x time.Time) {
		if !ok || x.Before(t) {
			t, ok = x, true
		}
	}
	for _, d := range ws.docs {
		for _, ds := range []*lspDoc{d.lsp, d.lspX} {
			if ds != nil && ds.dirty {
				consider(ds.dirtyAt.Add(LSPFlushDelay))
			}
		}
	}
	for _, ls := range st.servers {
		if len(ls.docs) == 0 && !ls.idleSince.IsZero() {
			consider(ls.idleSince.Add(LSPIdleStop))
		}
	}
	return
}

// lspSettingsChanged applies new settings: servers whose effective
// configuration changed (or that were switched off) are restarted, and the
// tabs are re-attached by extension.
func (ws *Workspace) lspSettingsChanged(s config.Settings) {
	st := &ws.lsp
	old := st.table
	st.table = lsp.BuildTable(s)
	// PATH is searched again, and a language whose command or options changed
	// gets a fresh chance if it had been given up on.
	for key, l := range st.langs {
		l.looked = false
		sp, osp := st.table.Spec(key), old.Spec(key)
		if sp == nil || osp == nil || sp.Fingerprint() != osp.Fingerprint() {
			l.stopped, l.crashes, l.lastErr = false, nil, ""
		}
	}
	for _, ls := range st.servers {
		sp := st.table.Spec(ls.key)
		switch {
		case sp == nil || !sp.Enabled || !st.table.Enabled:
			ws.lspStopInstance(ls)
		case ls.fp != "" && ls.fp != sp.Fingerprint():
			ws.lspStopInstance(ls)
			ls.spec = sp
		default:
			ls.spec = sp
		}
	}
	ws.lspReconcileAll()
}

// LSPRestart is "LSP: Restart Servers": every server is stopped and started
// again for the tabs that need one, PATH is searched again, and languages that
// were given up on get another chance.
func (ws *Workspace) LSPRestart() {
	st := &ws.lsp
	if !st.on {
		ws.setStatus("Language servers are not running")
		return
	}
	for _, l := range st.langs {
		l.looked, l.stopped, l.crashes, l.lastErr, l.hinted = false, false, nil, "", false
	}
	for _, d := range ws.docs {
		if d.lsp != nil {
			d.lsp.root = lspRootCache{} // markers may have appeared
		}
	}
	n := 0
	for _, ls := range st.servers {
		if ls.inst != nil || ls.pending != nil {
			n++
		}
		ws.lspStopInstance(ls)
	}
	ws.lspReconcileAll()
	ws.setStatus("Language servers restarted (%d)", n)
}

// lspClosing is called at the start of Shutdown: no new work is begun.
func (ws *Workspace) lspClosing() { ws.lsp.closing = true }

// lspShutdown stops every server within LSPQuitWait in total, however many
// there are: they all get shutdown+exit at once and whatever is left is
// killed when the time is up. Call it after the final save.
func (ws *Workspace) lspShutdown() {
	st := &ws.lsp
	if !st.on || st.down {
		return
	}
	st.closing, st.down = true, true
	var wg sync.WaitGroup
	for _, ls := range st.servers {
		for _, inst := range []*lspInst{ls.inst, ls.pending} {
			if inst == nil {
				continue
			}
			inst.abandon() // also cancels a start that is still going
			if inst.srv != nil {
				wg.Add(1)
				go func(srv *lsp.Server) {
					defer wg.Done()
					srv.Shutdown(LSPQuitWait)
				}(inst.srv)
			}
		}
		ls.inst, ls.pending = nil, nil
	}
	close(st.quit)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		st.bg.Wait()
		close(done)
	}()
	// Every server's Shutdown is bounded by LSPQuitWait plus a kill; this is
	// only a backstop.
	select {
	case <-done:
	case <-time.After(LSPQuitWait + 500*time.Millisecond):
	}
	// Logs are closed here; their files stay.
	for _, l := range st.langs {
		if l.log != nil {
			l.log.Close()
		}
	}
}
