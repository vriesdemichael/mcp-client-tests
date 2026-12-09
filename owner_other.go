//go:build !unix

package main

import "io/fs"

// ownerOf says that a file has no owning user and group here.
func ownerOf(fs.FileInfo) (uid, gid int, owned bool) { return 0, 0, false }
