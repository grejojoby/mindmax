//go:build darwin || linux

package vault

import (
	"io/fs"
	"syscall"
)

func fileIdentity(info fs.FileInfo) [2]uint64 {
	stat := info.Sys().(*syscall.Stat_t)
	return [2]uint64{uint64(stat.Dev), uint64(stat.Ino)}
}
