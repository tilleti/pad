package app

import (
	"runtime"
	"sort"

	"github.com/tilleti/pad/internal/lsp"
)

// LSPServerInfo is one row of "LSP: Show Servers" (P4-11).
type LSPServerInfo struct {
	Key  string // the settings key, [lsp.<Key>]
	Name string // "Python"
	// Enabled is false when LSP or this language is switched off in
	// settings.toml.
	Enabled bool
	// Found: a command is on PATH. Command is it (the program's full path
	// first); empty when not found.
	Found   bool
	Command []string
	// Hint is how to install it on this OS, shown when it is not found.
	Hint string
	// Roots are the project roots with a running or starting process.
	Roots    []string
	Starting bool
	// Stopped: crashed too often, until LSP: Restart Servers.
	Stopped bool
	// LastError is the last crash or failed start, "" if none.
	LastError string
	// LogPath is the language's log file (it may not exist yet).
	LogPath string
	// ByExtension is false for a server not started by file extension
	// (Harper).
	ByExtension bool
	// Extensions are the file extensions it serves.
	Extensions []string
}

// LSPServers lists every language in the table (plus those added in
// settings.toml), in table order. It looks for each command on PATH afresh, so
// it shows a server installed since PAD started.
func (ws *Workspace) LSPServers() []LSPServerInfo {
	st := &ws.lsp
	if !st.on {
		return nil
	}
	look := st.look
	var out []LSPServerInfo
	for _, sp := range st.table.Specs {
		l := ws.lspLang(sp.Key)
		l.cmd, l.found = sp.Find(look)
		l.looked = true
		info := LSPServerInfo{
			Key: sp.Key, Name: sp.Name, Enabled: sp.Enabled && st.table.Enabled,
			Found: l.found, Command: l.cmd, LogPath: ws.lspLogPath(sp.Key),
			Stopped: l.stopped, LastError: l.lastErr,
			ByExtension: !sp.NoExtStart, Extensions: sp.Extensions,
		}
		if !l.found {
			info.Hint = sp.InstallHint(runtime.GOOS)
		}
		for _, ls := range st.servers {
			if ls.key != sp.Key {
				continue
			}
			if ls.pending != nil {
				info.Starting = true
			}
			if ls.inst != nil || ls.pending != nil {
				info.Roots = append(info.Roots, ls.root)
			}
		}
		sort.Strings(info.Roots)
		out = append(out, info)
	}
	return out
}

// LSPEnabledFor reports whether language servers may be used for d: false
// after "LSP: Toggle for This Tab".
func (ws *Workspace) LSPEnabledFor(d *Doc) bool { return d.lsp == nil || !d.lsp.off }

// LSPToggle is "LSP: Toggle for This Tab": the tab is taken off its server
// (or put back) until it is closed. It returns the new state, true meaning
// language servers are on for the tab.
func (ws *Workspace) LSPToggle(d *Doc) bool {
	ds := ws.lspDocOf(d)
	ds.off = !ds.off
	if ds.off {
		ws.lspDetach(d)
	} else {
		ds.mirrorFailed = false
		ws.lspReconcile(d)
	}
	return !ds.off
}

// LSPAttached reports whether d is open on a running language server, and
// which language it is (its table key).
func (ws *Workspace) LSPAttached(d *Doc) (key string, ok bool) {
	ds := d.lsp
	if ds == nil || ds.ls == nil || !ds.opened || ds.inst == nil || ds.ls.inst != ds.inst {
		return "", false
	}
	return ds.ls.key, true
}

// LSPEncoding is the position encoding of the server d is attached to.
func (ws *Workspace) LSPEncoding(d *Doc) (lsp.Encoding, bool) {
	if _, ok := ws.LSPAttached(d); !ok {
		return lsp.UTF16, false
	}
	return d.lsp.inst.srv.Encoding(), true
}
