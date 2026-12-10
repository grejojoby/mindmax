//go:build !darwin && !linux

package vault

import (
	"io/fs"
	"time"
)

func fileIdentity(_ fs.FileInfo) [2]uint64 { return [2]uint64{} }

func fileChangeTime(info fs.FileInfo) time.Time { return info.ModTime() }
