package storage

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var filePreparation sync.Mutex

func prepareDirectory(path string) error {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe directory")
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if err := prepareDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	// Recheck after a competing opener created the same directory.
	return prepareDirectory(path)
}

func secureFile(path string, create bool) error {
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if !create {
			return nil
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if os.IsExist(err) {
			return secureFile(path, false)
		}
		if err != nil {
			return err
		}
		return file.Close()
	}
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return errors.New("unsafe file")
	}
	// Do not open/close an existing SQLite file: close can release another
	// connection's process-scoped POSIX locks. Direct chmod avoids that hazard.
	if err := os.Chmod(path, 0600); err != nil {
		if !create && os.IsNotExist(err) {
			return nil
		} // SQLite removed a sidecar.
		return err
	}
	after, err := os.Lstat(path)
	if !create && os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || !after.Mode().IsRegular() {
		return errors.New("file changed")
	}
	return nil
}

func prepareFiles(filename string) error {
	// Initial create/close must finish before another opener in this process
	// can hand the file to SQLite and acquire process-scoped locks.
	filePreparation.Lock()
	defer filePreparation.Unlock()
	// Validate every existing ancestor again; never change their permissions.
	for path := filepath.Dir(filename); ; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return errors.New("unsafe directory")
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	if err := prepareDirectory(filepath.Dir(filename)); err != nil {
		return err
	}
	if err := secureFile(filename, true); err != nil {
		return err
	}
	return secureSidecars(filename)
}

func secureSidecars(filename string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := secureFile(filename+suffix, false); err != nil {
			return err
		}
	}
	return nil
}
