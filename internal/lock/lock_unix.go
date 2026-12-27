//go:build !windows

package lock

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/celer-pkg/celer/internal/dirs"
	"golang.org/x/sys/unix"
)

// Acquire takes an exclusive, non-blocking lock for the workspace.
// It returns a release function and true when the lock is held. If another
// celer process already holds it, ok is false and err is nil.
func Acquire() (unlock func(), ok bool, err error) {
	if err := os.MkdirAll(dirs.TmpDir, os.ModePerm); err != nil {
		return nil, false, err
	}

	file, locked, err := tryLockFile(filepath.Join(dirs.TmpDir, ".celer.lock"))
	if err != nil || !locked {
		return nil, false, err
	}
	return func() { unlockFile(file) }, true, nil
}

// tryLockFile takes an exclusive, non-blocking whole-file flock. A second
// caller fails immediately instead of waiting.
func tryLockFile(path string) (*os.File, bool, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}

	// LOCK_EX: exclusive lock; LOCK_NB: non-blocking, return an error if held.
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		// EWOULDBLOCK and EAGAIN are aliases on some systems; both mean the
		// file is already locked by another open file description.
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return file, true, nil
}

// unlockFile Release the flock (closing the descriptor also releases it).
func unlockFile(f *os.File) {
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	_ = f.Close()
}
