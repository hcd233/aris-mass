package agent

import (
	"bytes"
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// trustedPathDirs 只保留绝对目录并去重，与后台进程启动时的 PATH 过滤一致。
func trustedPathDirs(raw string) []string {
	seen := map[string]bool{}
	dirs := []string{}
	for dir := range strings.SplitSeq(raw, string(os.PathListSeparator)) {
		if dir == emptyField || !filepath.IsAbs(dir) || seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

func installService(exe string, pathDirs []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return installPlatformService(home, exe, pathDirs)
}

// activateService 仅在真实用户目录下调用系统服务管理器，避免测试临时 HOME 影响真实服务。
func activateService(ctx context.Context, paths config.Paths) (bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	if paths.Root != filepath.Join(home, constant.ArisClientRootDirName) {
		return false, nil
	}
	return activatePlatformService(ctx, home)
}

func writeServiceFile(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) { //nolint:gosec // 固定服务目录下的私有单元文件
		return nil
	}
	return atomicfile.Write(path, content, privateFileMode)
}

func xmlEscape(value string) string {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(value)); err != nil {
		return emptyField
	}
	return buf.String()
}
