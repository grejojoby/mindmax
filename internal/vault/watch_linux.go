package vault

import (
	"io/fs"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type inotifyEvents struct{ fd int }

func watchTree(root string, tree manifest) folderEvents {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil
	}
	for path, entry := range tree {
		if entry.dir {
			_, _ = unix.InotifyAddWatch(fd, filepath.Join(root, path), unix.IN_ONLYDIR|unix.IN_DONT_FOLLOW|
				unix.IN_MODIFY|unix.IN_CLOSE_WRITE|unix.IN_CREATE|unix.IN_DELETE|unix.IN_MOVED_FROM|unix.IN_MOVED_TO|
				unix.IN_ATTRIB|unix.IN_DELETE_SELF|unix.IN_MOVE_SELF)
		}
	}
	return &inotifyEvents{fd: fd}
}

func (w *inotifyEvents) changed() bool {
	var events [8192]byte
	n, _ := unix.Read(w.fd, events[:])
	return n > 0
}

func (w *inotifyEvents) close() { _ = unix.Close(w.fd) }

func fileChangeTime(info fs.FileInfo) time.Time {
	s := info.Sys().(*syscall.Stat_t).Ctim
	return time.Unix(s.Sec, s.Nsec)
}
