package agent

import (
	"context"
	"crypto/hmac"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

// 授权和撤销使用独立短锁，不能等待持有设备目录锁的注册进程退出。
func lockAutostart(ctx context.Context, paths config.Paths) (*os.File, error) {
	dir, err := openAgentDir(paths.Root)
	if err != nil {
		return nil, err
	}
	defer closeFile(dir)
	guard, err := privateFile(filepath.Join(dir.Name(), autostartLockName), os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if err := lockAgentDir(ctx, guard); err != nil {
		closeFile(guard)
		return nil, err
	}
	return guard, nil
}

// 同一配置的重复 start 不打断已有实例；撤销后再启动则生成新世代，旧批次不能继续接单。
func (s startup) enableAutostart(ctx context.Context, previous string) error {
	guard, err := lockAutostart(ctx, s.paths)
	if err != nil {
		return err
	}
	defer closeFile(guard)
	if !s.sameConfig(ctx) || previous != emptyField && !s.canMigrateGrant(previous) {
		return startError()
	}
	if s.autostartEnabled() {
		return nil
	}
	_, err = s.writeGrant()
	return err
}

// 调用方持有授权短锁；状态只保存随机世代，不复制校验值。
func (s startup) writeGrant() (string, error) {
	generation := uuid.NewString()
	grant := autostartVersion2 + generation + digestSeparator + s.grantDigest(generation)
	return grant, atomicfile.Write(s.marker(autostartFileName, emptyField), []byte(grant), privateFileMode)
}

func grantID(grant string) string {
	value, ok := strings.CutPrefix(grant, autostartVersion2)
	if !ok {
		return emptyField
	}
	generation, _, ok := strings.Cut(value, digestSeparator)
	if !ok {
		return emptyField
	}
	return generation
}

func (s startup) currentGrant(status Status) bool {
	grant := readAutostart(filepath.Join(s.paths.Root, agentDirName))
	return s.matchesGrant(grant) && status.GrantID == grantID(grant)
}

// 调用方已核实旧身份；在授权短锁内确认守护批次仍持锁且空标记未被撤销。
func (s startup) canMigrateGrant(boot string) bool {
	current, err := activeBoot(s.paths.Root)
	if err != nil || current != boot || stopRequested(s.marker(stopPrefix, boot)) {
		return false
	}
	file, err := privateFile(s.marker(autostartFileName, emptyField), os.O_RDONLY)
	if err != nil {
		return false
	}
	defer closeFile(file)
	info, err := file.Stat()
	return err == nil && info.Size() == fileStart
}

// disableAutostart 清除常驻授权，显式停止在重启后仍然生效。
func disableAutostart(paths config.Paths) error {
	err := os.Remove(filepath.Join(paths.Root, agentDirName, autostartFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func readAutostart(dir string) string {
	file, err := privateFile(filepath.Join(dir, autostartFileName), os.O_RDONLY)
	if err != nil {
		return emptyField
	}
	defer closeFile(file)
	data, err := io.ReadAll(io.LimitReader(file, int64(autostartMaxBytes)+autostartProbeByte))
	if err != nil {
		return emptyField
	}
	return string(data)
}

// v1 是主线已签发的授权；v2 在相同的配置身份上增加随机世代，与状态文件的 ConfigID 分域。
func (s startup) grantDigest(generation string) string {
	return s.configDigest(autostartVersion2+generation, strings.ToLower(s.origin))
}

// 普通监督启动不接受旧空标记。服务的工作目录和版本可以改变。
func (s startup) matchesGrant(grant string) bool {
	if digest, ok := strings.CutPrefix(grant, autostartVersion); ok {
		want := s.configDigest(autostartVersion, strings.ToLower(s.origin))
		return hmac.Equal([]byte(digest), []byte(want))
	}
	value, ok := strings.CutPrefix(grant, autostartVersion2)
	if !ok {
		return false
	}
	generation, digest, ok := strings.Cut(value, digestSeparator)
	return ok && wire.ValidTaskID(generation) && hmac.Equal([]byte(digest), []byte(s.grantDigest(generation)))
}

// 只在新守护进程持锁后迁移 v1；等待授权锁期间发生 stop、重新授权或切换配置时不得重授。
func (s startup) bindGrant(ctx context.Context, lock *daemonLock) bool {
	if !s.matchesGrant(lock.grant) {
		return false
	}
	if !strings.HasPrefix(lock.grant, autostartVersion) {
		return true
	}
	guard, err := lockAutostart(ctx, s.paths)
	if err != nil {
		return false
	}
	defer closeFile(guard)
	if !s.sameConfig(ctx) || !lock.valid() {
		return false
	}
	lock.grant, err = s.writeGrant()
	return err == nil
}

func (s startup) autostartEnabled() bool {
	return s.matchesGrant(readAutostart(filepath.Join(s.paths.Root, agentDirName)))
}
