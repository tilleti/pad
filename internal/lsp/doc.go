// Package lsp is the protocol layer of PAD's language server client: JSON-RPC
// 2.0 with Content-Length framing over any io.ReadWriteCloser (Conn), the few
// LSP messages PAD uses (types.go), conversion between PAD columns (UTF-8
// bytes) and the server's position encoding (ToLSP, FromLSP), document sync
// (Document) and the initialize/shutdown handshake (Client).
//
// It starts no processes, knows no languages and imports nothing from the UI:
// the caller supplies the pipe. Package lsptest holds a fake server for tests.
package lsp
