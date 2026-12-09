package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A run's folder belongs to whoever owns the config the run reads. A
// client's container writes the folder as root, and two drivers as a user of
// their own, so on a Linux host the files would be root's and that user's:
// the person who started the run could not remove them. When the run ends,
// the container gives the folder and all it holds to the owner of the
// mounted config, which on a Linux host is the person's own file, and takes
// away the right of others to write there. Where Docker maps a mount's
// owners, as Docker Desktop does, the config is root's in the container, and
// so is the folder already.

// handOver gives the run's folder dir to the owner of the config at like,
// and says so when it cannot: the verdict is about the client, not the
// folder.
func handOver(dir, like string) {
	if err := giveToOwnerOf(dir, like); err != nil {
		fmt.Fprintf(os.Stderr, "clienttests: the run's folder is not handed to the owner of %s, so its files may be root's: %v\n", filepath.Base(like), err)
	}
}

// giveToOwnerOf gives dir and all it holds to the owner of like. On a
// system whose files have no such owner there is nothing to give.
func giveToOwnerOf(dir, like string) error {
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	uid, gid, owned := ownerOf(info)
	if !owned {
		return nil
	}
	return giveTo(dir, uid, gid, files{ownerOf, os.Lchown, os.Chmod})
}

// files is what giveTo asks of the file system.
type files struct {
	owner  func(fs.FileInfo) (uid, gid int, owned bool)
	lchown func(path string, uid, gid int) error
	chmod  func(path string, mode fs.FileMode) error
}

// giveTo makes uid and gid the owner of dir and of all it holds, and takes
// from each the right of others to write. It changes only what differs, so
// a mount that shows every file as that owner's is not written to. It goes
// on past a file it cannot change, and returns the first failure with the
// number of the others.
func giveTo(dir string, uid, gid int, on files) error {
	var first error
	failed := 0
	fail := func(err error) {
		if first == nil {
			first = err
		}
		failed++
	}
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			fail(err)
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			fail(err)
			return nil
		}
		if u, g, owned := on.owner(info); !owned || u != uid || g != gid {
			if err := on.lchown(path, uid, gid); err != nil {
				fail(err)
			}
		}
		// A link has no mode of its own: chmod would change what it names.
		if mode := info.Mode(); mode&fs.ModeSymlink == 0 && mode.Perm()&0o002 != 0 {
			if err := on.chmod(path, mode&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)&^0o002); err != nil {
				fail(err)
			}
		}
		return nil
	})
	if failed > 1 {
		return fmt.Errorf("%w (and %d more)", first, failed-1)
	}
	return first
}
