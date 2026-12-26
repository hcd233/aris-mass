package agent

import (
	"crypto/hmac"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/config"
)

// 常驻授权绑定配置来源、规范化的服务地址与凭据，不复用状态文件的批次标识。
func (s startup) authorization() []byte {
	return []byte(autostartVersion + s.configDigest(autostartVersion, strings.ToLower(s.origin)))
}

func (s startup) enableAutostart() error {
	dir, err := openAgentDir(s.paths.Root)
	if err != nil {
		return err
	}
	defer closeFile(dir)
	return atomicfile.Write(filepath.Join(dir.Name(), autostartFileName), s.authorization(), privateFileMode)
}

// disableAutostart 清除常驻授权，显式停止在重启后仍然生效。
func disableAutostart(paths config.Paths) error {
	err := os.Remove(filepath.Join(paths.Root, agentDirName, autostartFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// 空标记没有绑定原配置，升级后必须重新显式启动。
func (s startup) autostartEnabled() bool {
	f, err := privateFile(filepath.Join(s.paths.Root, agentDirName, autostartFileName), os.O_RDONLY)
	if err != nil {
		return false
	}
	defer closeFile(f)
	want := s.authorization()
	got, err := io.ReadAll(io.LimitReader(f, int64(len(want))+autostartProbeByte))
	return err == nil && hmac.Equal(got, want)
}
