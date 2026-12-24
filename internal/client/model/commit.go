package model

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// 所有目标都预检通过才开始写入。多文件间不宣称事务性；失败时明确已提交的路径。
func commitFiles(files []pendingFile) error {
	for _, f := range files {
		if _, err := f.original(); err != nil {
			return err
		}
	}
	// 在首次替换之前检查所有目标的目录，而不是写完第一份后才发现第二份不可写。
	for _, f := range files {
		if err := checkDestination(f.path); err != nil {
			return err
		}
	}
	written := []string{}
	for _, f := range files {
		if err := f.commit(); err != nil {
			if len(written) != 0 {
				return ierr.Wrap(ierr.ErrInternal, err, "already written: "+strings.Join(written, ", ")+"; failed: "+f.path)
			}
			return ierr.Wrap(ierr.ErrInternal, err, "write "+f.path)
		}
		written = append(written, f.path)
	}
	return nil
}

// 原子替换的是目录项，只比较父目录身份和文件名，不跟随文件本身的软链。
func checkDuplicateDestinations(connections []Connection) error {
	seen := make(map[string]os.FileInfo, len(connections))
	for _, c := range connections {
		path, err := filepath.Abs(c.Path)
		if err != nil {
			return ierr.Wrap(ierr.ErrInternal, err, "resolve config path")
		}
		dir, err := os.Stat(filepath.Dir(path))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ierr.Wrap(ierr.ErrInternal, err, "stat config directory")
		}
		for other, parent := range seen {
			sameDir := dir != nil && parent != nil && os.SameFile(dir, parent)
			if path == other || sameDir && filepath.Base(path) == filepath.Base(other) {
				return ierr.New(ierr.ErrValidation, "select one provider per file")
			}
		}
		seen[path] = dir
	}
	return nil
}

func checkDestination(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "create config directory")
	}
	probe, err := os.CreateTemp(dir, writeProbePattern)
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "check destination directory")
	}
	closeErr := probe.Close()
	if err := os.Remove(probe.Name()); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "clean up write probe")
	}
	if closeErr != nil {
		return ierr.Wrap(ierr.ErrInternal, closeErr, "close write probe")
	}
	return nil
}

func (f pendingFile) original() ([]byte, error) {
	data, now, err := readSnapshot(f.path)
	if err != nil {
		return nil, err
	}
	if now != f.before {
		return nil, ierr.New(ierr.ErrValidation, "file changed after preview; retry export: "+f.path)
	}
	return data, nil
}

func backupExists(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, ierr.Wrap(ierr.ErrInternal, err, "check backup")
	}
	if !info.Mode().IsRegular() {
		return false, ierr.New(ierr.ErrValidation, "not a regular backup file: "+path)
	}
	return true, nil
}

func (f pendingFile) commit() error {
	data, err := f.original()
	if err != nil {
		return err
	}
	if f.privateDir {
		if err := secureDefaultDir(f.path); err != nil {
			return err
		}
	}
	if !f.before.exists {
		return atomicfile.Write(f.path, f.data, privateFileMode)
	}
	backup := f.path + ".bak"
	hadBackup := f.before.hadBackup
	// 暂留上轮恢复点；磁盘满时也能用同目录 rename 恢复，不需要再写一份数据。
	saved := filepath.Join(filepath.Dir(f.path), "."+uuid.NewString())
	if hadBackup {
		if err := os.Rename(backup, saved); err != nil {
			return ierr.Wrap(ierr.ErrInternal, err, "preserve previous backup")
		}
	}
	err = atomicfile.Write(backup, data, privateFileMode)
	if err == nil {
		err = atomicfile.Write(f.path, f.data, privateFileMode)
	}
	if err != nil {
		var restoreErr error
		if hadBackup {
			restoreErr = os.Rename(saved, backup)
		} else {
			restoreErr = os.Remove(backup)
		}
		if restoreErr != nil && (hadBackup || !errors.Is(restoreErr, os.ErrNotExist)) {
			return ierr.Wrap(ierr.ErrInternal, restoreErr, "write failed; check backup: "+backup+"; recovery path: "+saved)
		}
		return err
	}
	if hadBackup {
		if err := os.Remove(saved); err != nil {
			return ierr.Wrap(ierr.ErrInternal, err, "config written; old backup retained: "+saved)
		}
	}
	return nil
}
