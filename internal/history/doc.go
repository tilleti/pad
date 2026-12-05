// Package history is PAD's local history: timestamped snapshots of buffers,
// kept in the machine-local state folder (never in the pool), so an older
// version can be brought back even after a save or a reload from disk (D-27).
//
// Layout, under the root the Store is created with (<state>/history):
//
//	<key>/meta.json                       {"path" | "id", "title"} for display
//	<key>/<unix-ns>-<4 chars>.snap        one snapshot
//
// The key is the scratch ID, or the first 16 hex digits of the SHA-256 of a
// file's absolute path (the same idea as recovery copies).
//
// A .snap file is one header line followed by the text, byte for byte:
//
//	pad-snapshot 1 reason=<reason>\n
//	<text>
//
// The reason is one of the Reason constants. Files without the header (not
// written by PAD) still list and read, with an empty reason.
//
// Two PAD instances may write here at the same time. There is no shared index
// and no lock: every snapshot has a unique name and is written atomically
// (internal/store), and listing is just reading the folder.
//
// The package has no terminal imports and does not know about tabs; the app
// package decides when to snapshot.
package history
