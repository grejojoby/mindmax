//go:build !darwin && !linux

package vault

import (
	"io/fs"
	"os"
)

func renameExclusive(from *os.File, oldName string, to *os.File, newName string) error {
	return fs.ErrInvalid
}

func exchange(dir *os.File, a, b string) error {
	return fs.ErrInvalid
}
