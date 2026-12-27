//go:build linux

package diskspace

import "golang.org/x/sys/unix"

// Of is the room of the disk that holds dir, or nil when it cannot be read.
func Of(dir string) *Space {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil || st.Blocks == 0 {
		return nil
	}
	return &Space{Free: st.Bavail * uint64(st.Bsize), Total: st.Blocks * uint64(st.Bsize)}
}
