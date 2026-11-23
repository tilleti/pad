//go:build !windows

package main

import "os"

// On non-Windows an open handle never blocks rename; only os.Open is meaningful.
func openHolder(_, path string) (*os.File, error) { return os.Open(path) }

func kinds() []string { return []string{"gostd"} }
