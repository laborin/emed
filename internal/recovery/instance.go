package recovery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const (
	lockFileName = "lock"
	documentExt  = ".json"
)

var errInUse = errors.New("directory in use by another emed")

// instance is the locked directory of one emed process.
type instance struct {
	dir  string
	lock *os.File
}

// createInstance creates and locks a new directory under root.
func createInstance(root string) (*instance, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}

	// An emed that is starting can take the new directory for an abandoned
	// one and remove it before it is locked. Try again with another one.
	var lastErr error
	for i := 0; i < 5; i++ {
		dir, err := os.MkdirTemp(root, fmt.Sprintf("%d-", os.Getpid()))
		if err != nil {
			return nil, err
		}
		inst, err := lockInstance(dir, os.O_CREATE)
		if err == nil {
			return inst, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// lockInstance locks dir without waiting. It returns errInUse when another
// process holds the lock or has just removed the directory.
func lockInstance(dir string, flags int) (*instance, error) {
	path := filepath.Join(dir, lockFileName)
	file, err := os.OpenFile(path, os.O_RDWR|flags, 0o600)
	if err != nil {
		return nil, err
	}

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errInUse
		}
		return nil, err
	}

	locked, err := file.Stat()
	if err == nil {
		var current os.FileInfo
		current, err = os.Stat(path)
		if err == nil && os.SameFile(locked, current) {
			return &instance{dir: dir, lock: file}, nil
		}
	}
	_ = file.Close()
	return nil, errInUse
}

// documents returns the paths of the copies in the directory.
func (i *instance) documents() ([]string, error) {
	return filepath.Glob(filepath.Join(i.dir, "*"+documentExt))
}

// release unlocks the directory, and removes it when it has no copies left.
func (i *instance) release() error {
	docs, err := i.documents()
	if err == nil && len(docs) == 0 {
		err = os.RemoveAll(i.dir)
	}
	return errors.Join(err, i.lock.Close())
}
