// Package executable 解析当前 aris 可执行文件的真实路径。
//
// 供 `aris update` 自替换使用；独立成包，避免自更新反向依赖其他客户端包。
package executable

import (
	"os"
	"path/filepath"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Path 返回当前可执行文件的绝对路径（解析符号链接）
func Path() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return unresolvedPath, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(resolvePathEN, resolvePathZH))
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return unresolvedPath, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(resolveLinksEN, resolveLinksZH))
	}
	return resolved, nil
}
