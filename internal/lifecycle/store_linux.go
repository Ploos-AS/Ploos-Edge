package lifecycle

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const stateFile = "modules-state.json"

func (s Store) Read() (Inventory, error) {
	var result Inventory
	err := s.lock(false, func(dir *os.File) error {
		var err error
		result, err = readState(dir)
		return err
	})
	return result, err
}

func (s Store) lock(write bool, action func(*os.File) error) error {
	if s.Directory == "" {
		return fmt.Errorf("state directory is required")
	}
	path, err := filepath.Abs(s.Directory)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	if resolved != path {
		return fmt.Errorf("symlinks are not allowed in the state directory path")
	}
	dir, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open state directory: %w", err)
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return fmt.Errorf("stat state directory: %w", err)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("state directory must not be group or world writable")
	}

	mode := syscall.LOCK_SH
	if write {
		mode = syscall.LOCK_EX
	}
	for {
		err = syscall.Flock(int(dir.Fd()), mode)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("lock state directory: %w", err)
	}
	// Closing this descriptor releases its advisory lock.
	return action(dir)
}

func readState(dir *os.File) (Inventory, error) {
	fd, err := syscall.Openat(int(dir.Fd()), stateFile, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return empty(), nil
	}
	if err != nil {
		return Inventory{}, fmt.Errorf("open module inventory: %w", err)
	}
	file := os.NewFile(uintptr(fd), stateFile)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return Inventory{}, fmt.Errorf("module inventory must be a regular file without group or world write access")
	}
	var result Inventory
	if err := readJSON(file, &result); err != nil {
		return Inventory{}, fmt.Errorf("invalid module inventory; preserve it and restore a validated backup: %w", err)
	}
	if err := result.Validate(); err != nil {
		return Inventory{}, fmt.Errorf("invalid module inventory; preserve it and restore a validated backup: %w", err)
	}
	return result, nil
}

// update runs a transaction under an exclusive lock. An invalid existing
// inventory is never overwritten. The revision advances for every commit.
func (s Store) update(change func(*Inventory) error) error {
	return s.lock(true, func(dir *os.File) error {
		current, err := readState(dir)
		if err != nil {
			return err
		}
		if current.Revision == ^uint64(0) {
			return fmt.Errorf("inventory revision exhausted")
		}
		if err := change(&current); err != nil {
			return err
		}
		current.Revision++
		if err := current.Validate(); err != nil {
			return err
		}
		return writeState(dir, current)
	})
}

func writeState(dir *os.File, inventory Inventory) error {
	data, err := json.MarshalIndent(inventory, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > maxJSONBytes {
		return fmt.Errorf("inventory exceeds %d bytes", maxJSONBytes)
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	name := fmt.Sprintf(".modules-state-%x.tmp", random)
	dirfd := int(dir.Fd())
	fd, err := syscall.Openat(dirfd, name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	defer syscall.Unlinkat(dirfd, name)
	file := os.NewFile(uintptr(fd), name)
	var writeErr error
	if _, err := file.Write(append(data, '\n')); err != nil {
		writeErr = err
	} else {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := syscall.Renameat(dirfd, name, dirfd, stateFile); err != nil {
		return err
	}
	return dir.Sync()
}
