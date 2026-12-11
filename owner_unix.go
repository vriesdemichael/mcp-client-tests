//go:build unix

package main

import (
	"io/fs"
	"syscall"
)

// ownerOf is the user and group that own a file.
func ownerOf(info fs.FileInfo) (uid, gid int, owned bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(stat.Uid), int(stat.Gid), true
}
