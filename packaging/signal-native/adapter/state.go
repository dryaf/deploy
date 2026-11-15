//go:build deploy_signal_native

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/thehappydinoa/signal-go/internal/account"
	"github.com/thehappydinoa/signal-go/internal/store/sqlstore"
)

// Keep native state separate from Deploy's account ownership/link journal.
// Version changes require an explicit migration; signal-cli files are never read.
type nativeState struct {
	root      *os.Root
	dir, lock *os.File
	db        *sqlstore.DB
	complete  bool
}

func private(info os.FileInfo, directory bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Getuid()) && info.Mode().Perm() == map[bool]os.FileMode{true: 0700, false: 0600}[directory] &&
		((directory && info.IsDir()) || (!directory && info.Mode().IsRegular() && st.Nlink == 1))
}

func openState(path string, create bool) (_ *nativeState, err error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" || strings.ContainsAny(path, "\x00\r\n") {
		return nil, errors.New("invalid account path")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || canonical != path {
		return nil, errors.New("account path contains a symlink")
	}
	parent, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	info, err := parent.Stat(".")
	if err != nil || !private(info, true) {
		return nil, errors.New("unsafe account directory")
	}
	// Deploy owns only deploy-* entries. Anything else indicates another
	// backend or foreign state, which requires an explicit fresh directory.
	p, err := parent.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := p.ReadDir(-1)
	p.Close()
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Name() != "libsignal-v1" && !strings.HasPrefix(entry.Name(), "deploy-") {
			return nil, errors.New("foreign Signal account state")
		}
	}
	if create {
		if err := parent.Mkdir("libsignal-v1", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err = parent.Lstat("libsignal-v1")
	if err != nil || !private(info, true) {
		return nil, errors.New("unsafe native state directory")
	}
	root, err := parent.OpenRoot("libsignal-v1")
	if err != nil {
		return nil, err
	}
	s := &nativeState{root: root}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	s.dir, err = root.Open(".")
	if err != nil {
		return nil, err
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	s.lock, err = root.OpenFile("lock", flags|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	info, err = s.lock.Stat()
	if err != nil || !private(info, false) {
		return nil, errors.New("unsafe native lock")
	}
	if err = syscall.Flock(int(s.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.New("native account busy")
	}
	entries, err = s.dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "lock", "store.key", "signal.db", "signal.db-wal", "signal.db-shm", "link.started", "link.complete":
		default:
			return nil, errors.New("unknown native state entry")
		}
		info, err := root.Lstat(entry.Name())
		if err != nil || !private(info, false) {
			return nil, errors.New("unsafe native state entry")
		}
	}
	started, startErr := s.readBounded("link.started", 128)
	if startErr != nil && !errors.Is(startErr, os.ErrNotExist) {
		return nil, startErr
	}
	if startErr == nil && string(started) != version+"\n" {
		return nil, errors.New("native link state version mismatch")
	}
	marker, err := s.readBounded("link.complete", 128)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil && string(marker) != version+"\n" {
		return nil, errors.New("native state version mismatch")
	}
	s.complete = err == nil
	if s.complete {
		started, err := s.readBounded("link.started", 128)
		if err != nil || string(started) != version+"\n" {
			return nil, errors.New("native link evidence missing or changed")
		}
	}
	keyFile, err := root.OpenFile("store.key", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) && create {
		// A missing key beside an existing database is damage, not permission
		// to replace credentials and continue with unreadable state.
		if _, e := root.Lstat("signal.db"); !errors.Is(e, os.ErrNotExist) {
			return nil, errors.New("native store key missing")
		}
		var key [32]byte
		if _, err = rand.Read(key[:]); err != nil {
			return nil, err
		}
		if err = s.writeOnce("store.key", key[:]); err != nil {
			return nil, err
		}
		keyFile, err = root.OpenFile("store.key", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	}
	if err != nil {
		return nil, err
	}
	var key [32]byte
	raw, err := io.ReadAll(io.LimitReader(keyFile, 33))
	keyFile.Close()
	if err != nil || len(raw) != 32 {
		return nil, errors.New("invalid native store key")
	}
	copy(key[:], raw)
	if !create {
		if _, err := root.Lstat("signal.db"); err != nil {
			return nil, errors.New("native database missing")
		}
	}
	// Anchor SQLite and its sidecars to the open directory, including while
	// the caller retains Deploy's outer lease on the account root.
	s.db, err = sqlstore.OpenWithKey(fmt.Sprintf("/proc/self/fd/%d", s.dir.Fd()), key)
	if err != nil {
		return nil, err
	}

	return s, nil
}

func (s *nativeState) readBounded(name string, limit int64) ([]byte, error) {
	f, err := s.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !private(info, false) || info.Size() > limit {
		return nil, errors.New("invalid native state marker")
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func (s *nativeState) writeOnce(name string, data []byte) error {
	f, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return s.dir.Sync()
}

func (s *nativeState) startLink() error {
	// Refuse both a completed device and an interrupted attempt. Linking is
	// never automatically retried, including after partial registration.
	if s.complete {
		return errors.New("native account already linked")
	}
	if _, err := s.db.LoadAccount(); !errors.Is(err, account.ErrNotLinked) {
		return errors.New("native account is present or unreadable")
	}
	return s.writeOnce("link.started", []byte(version+"\n"))
}

func (s *nativeState) completeLink() error {
	if _, err := s.db.LoadAccount(); err != nil {
		return err
	}
	return s.writeOnce("link.complete", []byte(version+"\n"))
}

func (s *nativeState) Close() {
	if s.db != nil {
		_ = s.db.Close()
	}
	if s.lock != nil {
		_ = s.lock.Close()
	}
	if s.dir != nil {
		_ = s.dir.Close()
	}
	if s.root != nil {
		_ = s.root.Close()
	}
}
