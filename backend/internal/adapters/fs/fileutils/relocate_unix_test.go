//go:build !windows

package fileutils

func init() { renameFallback = reserveAndRename }
