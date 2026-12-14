//go:build linux

package store

import "golang.org/x/sys/unix"

// mountID names the mount a file was reached through. unique is the
// kernel's never-reused number (6.8 and later); otherwise the plain one,
// which a later mount may be given again once this one is gone.
type mountID struct {
	id     uint64
	unique bool
	known  bool
}

func mountOf(path string) mountID {
	var st unix.Statx_t

	err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_MNT_ID|unix.STATX_MNT_ID_UNIQUE, &st)
	if err != nil {
		return mountID{}
	}

	switch {
	case st.Mask&unix.STATX_MNT_ID_UNIQUE != 0:
		return mountID{id: st.Mnt_id, unique: true, known: true}
	case st.Mask&unix.STATX_MNT_ID != 0:
		return mountID{id: st.Mnt_id, known: true}
	}

	return mountID{}
}

// same: two mounts are told apart only when both are known, and of the
// same kind; a look that could not say counts as the same mount.
func (m mountID) same(o mountID) bool {
	if !m.known || !o.known || m.unique != o.unique {
		return true
	}

	return m.id == o.id
}
