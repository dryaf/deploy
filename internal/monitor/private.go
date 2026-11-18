package monitor

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/dryaf/deploy/internal/safefs"
	"golang.org/x/sys/unix"
)

func readPrivate(path string, limit int64) ([]byte, error) {
	d, err := safefs.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	f, err := d.Open(filepath.Base(path), os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Getuid()) || info.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("monitor input must be owned and mode 0600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, fmt.Errorf("monitor input exceeds bound")
	}
	return raw, nil
}

func lockDirectory(d *safefs.Directory, create bool) (*os.File, error) {
	return openLease(d, create, false)
}

func openLease(d *safefs.Directory, create, readOnly bool) (*os.File, error) {
	flags := os.O_RDWR
	if readOnly {
		flags = os.O_RDONLY
	}
	if create {
		flags |= os.O_CREATE
	}
	mode := uint32(0)
	if create {
		mode = 0600
	}
	f, err := d.Open("lease", flags, mode)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Getuid()) || info.Mode().Perm() != 0600 {
		f.Close()
		return nil, fmt.Errorf("unsafe monitor lease")
	}
	if !readOnly {
		if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			f.Close()
			return nil, fmt.Errorf("monitor operation already running")
		}
	}
	return f, nil
}
