package lock

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/celer-pkg/celer/internal/dirs"
)

// Acquire must hold the workspace lock, reject a second caller while it is
// held, and allow re-acquisition after the release func runs.
func TestAcquire(t *testing.T) {
	origTmpDir := dirs.TmpDir
	dirs.TmpDir = t.TempDir()
	t.Cleanup(func() { dirs.TmpDir = origTmpDir })

	unlock1, ok, err := Acquire()
	if err != nil || !ok {
		t.Fatalf("first Acquire() ok=%v err=%v, want ok=true", ok, err)
	}

	unlock2, ok, err := Acquire()
	if err != nil {
		t.Fatalf("second Acquire() err=%v, want nil", err)
	}
	if ok {
		unlock2()
		t.Fatalf("second Acquire() ok=true, want false while lock is held")
	}

	unlock1()

	unlock3, ok, err := Acquire()
	if err != nil || !ok {
		t.Fatalf("Acquire() after release ok=%v err=%v, want ok=true", ok, err)
	}
	unlock3()
}

// Acquire must report the error when dirs.TmpDir cannot be created.
func TestAcquire_MkdirAllError(t *testing.T) {
	parentFile := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(parentFile, nil, 0o644); err != nil {
		t.Fatalf("write parent file: %v", err)
	}

	// "tmp" should be a dir, now we make it can not be created in right way.
	origTmpDir := dirs.TmpDir
	dirs.TmpDir = filepath.Join(parentFile, "tmp")
	t.Cleanup(func() { dirs.TmpDir = origTmpDir })

	unlock, ok, err := Acquire()
	if err == nil {
		t.Fatalf("Acquire() err=nil when tmp dir path is invalid")
	}
	if unlock != nil || ok {
		t.Fatalf("Acquire() unlock=%v ok=%v, want nil and false on error", unlock != nil, ok)
	}
}

func TestTryLockFile(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "lock")

	firstFile, firstLocked, err := tryLockFile(lockFile)
	if err != nil || !firstLocked {
		t.Fatalf("first tryLockFile() locked=%v err=%v, want locked=true", firstLocked, err)
	}

	secondFile, secondLocked, err := tryLockFile(lockFile)
	if err != nil {
		t.Fatalf("second tryLockFile() err=%v, want nil while already locked", err)
	}
	if secondLocked || secondFile != nil {
		if secondFile != nil {
			unlockFile(secondFile)
		}
		t.Fatalf("second tryLockFile() locked=%v file=%v, want locked=false and nil file", secondLocked, secondFile)
	}

	unlockFile(firstFile)

	thirdFile, thirdLocked, err := tryLockFile(lockFile)
	if err != nil || !thirdLocked {
		t.Fatalf("third tryLockFile() locked=%v err=%v, want locked=true after unlock", thirdLocked, err)
	}
	unlockFile(thirdFile)
}

func TestTryLockFile_FileNotExist(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "missing", "lock")

	lockFile, locked, err := tryLockFile(filePath)
	if err == nil {
		t.Fatalf("tryLockFile() err=nil for nonexistent parent path")
	}
	if locked || lockFile != nil {
		t.Fatalf("tryLockFile() locked=%v file=%v, want false and nil on open error", locked, lockFile)
	}
	if _, statErr := os.Stat(filePath); !os.IsNotExist(statErr) {
		t.Fatalf("lock file %q should not exist after open error, stat err=%v", filePath, statErr)
	}
}
