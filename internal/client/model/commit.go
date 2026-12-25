package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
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
		if committed, err := f.commit(); err != nil {
			format := i18n.Text(writeFailedEN, writeFailedZH)
			if committed {
				format = i18n.Text(configWrittenEN, configWrittenZH)
			}
			result := fmt.Sprintf(format, plain(f.path), ui.ErrorMessage(err))
			if len(written) != emptyLength {
				previous := strings.Join(written, constant.CommaSpaceSeparator)
				result = fmt.Sprintf(i18n.Text(partialWriteEN, partialWriteZH), previous, result)
			}
			return ierr.Wrap(ierr.ErrInternal, err, result)
		}
		written = append(written, plain(f.path))
	}
	return nil
}

// 原子替换的是目录项，只比较父目录身份和文件名，不跟随文件本身的软链。
func checkDuplicateDestinations(connections []Connection) error {
	seen := make(map[string]os.FileInfo, len(connections))
	for _, c := range connections {
		path, err := filepath.Abs(c.Path)
		if err != nil {
			return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(resolveConfigPathEN, resolveConfigPathZH))
		}
		dir, err := os.Stat(filepath.Dir(path))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(statConfigDirEN, statConfigDirZH))
		}
		for other, parent := range seen {
			sameDir := dir != nil && parent != nil && os.SameFile(dir, parent)
			if path == other || sameDir && filepath.Base(path) == filepath.Base(other) {
				return ierr.New(ierr.ErrValidation, i18n.Text(oneProviderPerFileEN, oneProviderPerFileZH))
			}
		}
		seen[path] = dir
	}
	return nil
}

func checkDestination(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(createConfigDirEN, createConfigDirZH))
	}
	probe, err := os.CreateTemp(dir, writeProbePattern)
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(checkDestinationDirEN, checkDestinationDirZH))
	}
	closeErr := probe.Close()
	if err := os.Remove(probe.Name()); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(cleanWriteProbeEN, cleanWriteProbeZH))
	}
	if closeErr != nil {
		return ierr.Wrap(ierr.ErrInternal, closeErr, i18n.Text(closeWriteProbeEN, closeWriteProbeZH))
	}
	return nil
}

func (f pendingFile) original() ([]byte, error) {
	data, now, err := readSnapshot(f.path)
	if err != nil {
		return nil, err
	}
	if now != f.before {
		return nil, ierr.Newf(ierr.ErrValidation, i18n.Text(previewChangedEN, previewChangedZH), plain(f.path))
	}
	return data, nil
}

func backupExists(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(checkBackupEN, checkBackupZH))
	}
	if !info.Mode().IsRegular() {
		return false, ierr.Newf(ierr.ErrValidation, i18n.Text(notRegularBackupEN, notRegularBackupZH), plain(path))
	}
	return true, nil
}

// commit 独立返回配置是否已替换；清理旧备份失败不代表写入失败。
func (f pendingFile) commit() (committed bool, err error) {
	data, err := f.original()
	if err != nil {
		return false, err
	}
	if f.privateDir {
		if err := secureDefaultDir(f.path); err != nil {
			return false, err
		}
	}
	if !f.before.exists {
		err = atomicfile.Write(f.path, f.data, privateFileMode)
		return err == nil, err
	}
	backup := f.path + backupSuffix
	hadBackup := f.before.hadBackup
	// 暂留上轮恢复点；磁盘满时也能用同目录 rename 恢复，不需要再写一份数据。
	saved := filepath.Join(filepath.Dir(f.path), hiddenFilePrefix+uuid.NewString())
	if hadBackup {
		if err := os.Rename(backup, saved); err != nil {
			return false, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(preserveBackupEN, preserveBackupZH))
		}
	}
	err = atomicfile.Write(backup, data, privateFileMode)
	if err == nil {
		err = atomicfile.Write(f.path, f.data, privateFileMode)
	}
	if err != nil {
		if !hadBackup {
			if removeErr := os.Remove(backup); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				return false, ierr.Wrapf(
					ierr.ErrInternal,
					removeErr,
					i18n.Text(checkBackupPathEN, checkBackupPathZH),
					plain(backup),
				)
			}
			return false, err
		}
		if restoreErr := os.Rename(saved, backup); restoreErr != nil {
			return false, ierr.Wrapf(
				ierr.ErrInternal,
				restoreErr,
				i18n.Text(restoreFailedEN, restoreFailedZH),
				plain(backup),
				plain(saved),
			)
		}
		return false, err
	}
	if hadBackup {
		if err := os.Remove(saved); err != nil {
			return true, ierr.Wrapf(
				ierr.ErrInternal,
				err,
				i18n.Text(backupRetainedEN, backupRetainedZH),
				plain(backup),
				plain(saved),
			)
		}
	}
	return true, nil
}
