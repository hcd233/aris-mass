package agent

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/config"
)

// enableAutostart 记录用户已授权本机 Agent 常驻；私有目录由 openAgentDir 校验。
func enableAutostart(paths config.Paths) error {
	dir, err := openAgentDir(paths.Root)
	if err != nil {
		return err
	}
	defer closeFile(dir)
	return atomicfile.Write(filepath.Join(dir.Name(), autostartFileName), nil, privateFileMode)
}

// disableAutostart 清除常驻授权，显式停止在重启后仍然生效。
func disableAutostart(paths config.Paths) error {
	err := os.Remove(filepath.Join(paths.Root, agentDirName, autostartFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func autostartEnabled(paths config.Paths) bool {
	info, err := os.Lstat(filepath.Join(paths.Root, agentDirName, autostartFileName))
	return err == nil && info.Mode().IsRegular() && ownerMatches(info)
}
