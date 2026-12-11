//go:build !darwin

package main

import "os"

// awFullSync — 非 macOS 平台退回 File.Sync（语义足够：fsync 即要求落盘）。
func awFullSync(f *os.File) error { return f.Sync() }
