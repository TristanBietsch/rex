//go:build !windows

package tui

import (
	"os"
	"syscall"
)

// naIno is fi's inode number, 0 when its Sys is not a Stat_t.
func naIno(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
