//go:build windows

package lock

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/celer-pkg/celer/internal/dirs"
	"golang.org/x/sys/windows"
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

	// Lock byte 0 (offset 0, length 1) as a cross-process mutex. The exclusive,
	// non-blocking flags make a second caller fail with ERROR_LOCK_VIOLATION
	// immediately instead of waiting.
	//
	// LockFileEx takes the 64-bit length as two 32-bit parts: low=1, high=0
	// gives (0<<32)|1 = 1 byte. The zero-value Overlapped has Offset and
	// OffsetHigh set to 0, so the lock starts at byte 0 of the file.
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(
		windows.Handle(file.Fd()), // handle of the file to lock
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, // exclusive, non-blocking
		0, // reserved, must be 0
		1, // lock length low 32 bits
		0, // lock length high 32 bits (1,0 together = 1 byte)
		&overlapped,
	); err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return file, true, nil
}

// unlockFile Unlock the same byte 0 range (offset 0, length 1) used in tryLockFile.
func unlockFile(f *os.File) {
	var overlapped windows.Overlapped
	_ = windows.UnlockFileEx(
		windows.Handle(f.Fd()),
		0, // reserved, must be 0
		1, // lock length low 32 bits
		0, // lock length high 32 bits (1,0 together = 1 byte)
		&overlapped,
	)
	_ = f.Close()
}
