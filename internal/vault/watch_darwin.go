package vault

import (
	"io/fs"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// kqueue keeps the macOS server free of a C toolchain. The fallback covers
// large folder trees beyond the descriptor budget.
type kqueueEvents struct {
	fd    int
	files []int
}

func watchTree(root string, tree manifest) folderEvents {
	fd, err := unix.Kqueue()
	if err != nil {
		return nil
	}
	unix.CloseOnExec(fd)
	w := &kqueueEvents{fd: fd}
	paths := make([]string, 0, len(tree))
	for path := range tree {
		paths = append(paths, path)
	}
	sort.Slice(paths, func(i, j int) bool {
		if tree[paths[i]].dir != tree[paths[j]].dir {
			return tree[paths[i]].dir
		}
		return paths[i] < paths[j]
	})
	for _, path := range paths[:min(len(paths), 256)] {
		file, err := unix.Open(filepath.Join(root, path), unix.O_EVTONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			continue
		}
		event := unix.Kevent_t{Ident: uint64(file), Filter: unix.EVFILT_VNODE, Flags: unix.EV_ADD | unix.EV_CLEAR,
			Fflags: unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_ATTRIB | unix.NOTE_EXTEND | unix.NOTE_REVOKE}
		if _, err := unix.Kevent(fd, []unix.Kevent_t{event}, nil, nil); err != nil {
			unix.Close(file)
			continue
		}
		w.files = append(w.files, file)
	}
	return w
}

func (w *kqueueEvents) changed() bool {
	var events [64]unix.Kevent_t
	n, _ := unix.Kevent(w.fd, nil, events[:], &unix.Timespec{})
	return n > 0
}

func (w *kqueueEvents) close() {
	_ = unix.Close(w.fd)
	for _, file := range w.files {
		_ = unix.Close(file)
	}
}

func fileChangeTime(info fs.FileInfo) time.Time {
	s := info.Sys().(*syscall.Stat_t).Ctimespec
	return time.Unix(s.Sec, s.Nsec)
}
