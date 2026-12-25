// Package atomicfile 提供 aris 客户端共用的原子写：同目录临时文件落盘后 rename 覆盖目标。
package atomicfile

import (
	"os"
	"path/filepath"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Write 原子替换 path 的内容并设置权限 perm；父目录由调用方保证存在。
//
// 先 fsync 临时文件再 rename：rename 只保证目录项原子，不保证数据落盘，
// 否则掉电后可能留下空或截断的文件。rename 之后尽力 fsync 父目录让替换本身持久化，
// 部分 darwin 卷不支持目录 fsync，失败不影响结果。
func Write(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, hiddenPrefix+filepath.Base(path)+temporaryPattern)
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(createTempEN, createTempZH))
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() //nolint:errcheck // best-effort cleanup

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close() //nolint:errcheck // already in error path
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(secureTempEN, secureTempZH))
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() //nolint:errcheck // already in error path
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(writeTempEN, writeTempZH))
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() //nolint:errcheck // already in error path
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(syncTempEN, syncTempZH))
	}
	if err := tmp.Close(); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(closeTempEN, closeTempZH))
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(replaceTargetEN, replaceTargetZH))
	}
	if handle, openErr := os.Open(dir); openErr == nil { //nolint:gosec // dir 是目标文件所在目录
		_ = handle.Sync()  //nolint:errcheck // best-effort durability
		_ = handle.Close() //nolint:errcheck // best-effort close
	}
	return nil
}
