//go:build darwin || linux

package link

import "golang.org/x/sys/unix"

// diskFree is the space free to this user on the disk of dir, in bytes.
func diskFree(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
