package dirs

import (
	"os"
	"path/filepath"
	"testing"
)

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
