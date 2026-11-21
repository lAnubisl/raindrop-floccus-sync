package helpers

import (
	"fmt"
	"os"
	"path/filepath"
)

func AtomicWrite(path string, data []byte) error {
	if err := CheckRegularPath(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("cannot create synchronization directory")
	}
	temp, err := os.CreateTemp(dir, ".raindrop-sync-*.tmp")
	if err != nil {
		return fmt.Errorf("cannot prepare atomic write")
	}
	name := temp.Name()
	defer os.Remove(name)
	err = temp.Chmod(0600)
	if err == nil {
		_, err = temp.Write(data)
	}
	if err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("cannot flush synchronization file")
	}
	if err = replaceFile(name, path); err != nil {
		return fmt.Errorf("cannot atomically replace synchronization file: %w", err)
	}
	return syncDirectory(dir)
}
func CheckRegularPath(path string) error {
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("cannot inspect synchronization path")
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("synchronization paths must not contain symbolic links")
		}
		if p == path && err == nil && !info.Mode().IsRegular() {
			return fmt.Errorf("synchronization path must be a regular file")
		}
		if p != path && err == nil && !info.IsDir() {
			return fmt.Errorf("synchronization path parent must be a directory")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func ReadOptionalFile(path string, limit int64) (*string, error) {
	if err := CheckRegularPath(path); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read synchronization file")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() > limit {
		return nil, fmt.Errorf("synchronization file exceeds size limit or cannot be inspected")
	}
	data, err := readBounded(file, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot read bounded synchronization file")
	}
	text := string(data)
	return &text, nil
}
