//go:build darwin

package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func renderPlist(home, exe string, pathDirs []string) []byte {
	return fmt.Appendf(
		nil,
		plistTemplate,
		xmlEscape(serviceLabel),
		xmlEscape(exe),
		xmlEscape(agentDirName),
		xmlEscape(startCommand),
		xmlEscape(home),
		serviceThrottleSeconds,
		xmlEscape(strings.Join(pathDirs, plistPathSep)),
	)
}

func installPlatformService(home, exe string, pathDirs []string) error {
	dir := filepath.Join(home, darwinAgentsDir)
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return err
	}
	return writeServiceFile(filepath.Join(dir, plistFileName), renderPlist(home, exe, pathDirs))
}

func activatePlatformService(ctx context.Context, home string) (bool, error) {
	uid := strconv.Itoa(os.Getuid())
	session := launchctlGUI + uid
	job := session + launchctlSep + serviceLabel
	plist := filepath.Join(home, darwinAgentsDir, plistFileName)
	if exec.CommandContext(ctx, launchctlCommand, launchctlPrint, job).Run() == nil { //nolint:gosec // 固定命令与本机用户会话标识
		return exec.CommandContext(ctx, launchctlCommand, launchctlKickstart, launchctlKillFlag, job).Run() == nil, nil //nolint:gosec // 固定命令与本机用户会话标识
	}
	if err := exec.CommandContext(ctx, launchctlCommand, launchctlBootstrap, session, plist).Run(); err == nil { //nolint:gosec // 固定命令与私有单元路径
		return true, nil
	}
	return exec.CommandContext(ctx, launchctlCommand, launchctlLoad, launchctlForceFlag, plist).Run() == nil, nil //nolint:gosec // 固定命令与私有单元路径
}
