//go:build windows

package tui

import "os"

// naIno is 0 on Windows: os.Stat has no inode number. Size and modification
// time still tell whether the editor wrote the file.
func naIno(os.FileInfo) uint64 { return 0 }
