package pi

import "golang.org/x/sys/unix"

func moveExclusive(from, to int, name string) error {
	return unix.Renameat2(
		from,
		name,
		to,
		name,
		unix.RENAME_NOREPLACE,
	)
}
