package vault

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameExclusive(from *os.File, oldName string, to *os.File, newName string) error {
	return unix.Renameat2(int(from.Fd()), oldName, int(to.Fd()), newName, unix.RENAME_NOREPLACE)
}

func exchange(dir *os.File, a, b string) error {
	return unix.Renameat2(int(dir.Fd()), a, int(dir.Fd()), b, unix.RENAME_EXCHANGE)
}
