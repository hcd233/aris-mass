//go:build linux

package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

const unitTemplate = `[Unit]
Description=Aris local Agent
[Service]
Type=simple
WorkingDirectory=%s
ExecStart=%s
Environment=%s
Environment=` + foregroundEnvEntry + `
Restart=on-failure
RestartSec=%ds
[Install]
WantedBy=default.target
`

func renderUnit(home, exe string, pathDirs []string) []byte {
	command := fmt.Sprintf(unitQuoteFormat, exe) + unitArgSep + agentDirName + unitArgSep + startCommand
	env := fmt.Sprintf(unitQuoteFormat, fmt.Sprintf(envPathFormat, strings.Join(pathDirs, plistPathSep)))
	return fmt.Appendf(
		nil,
		unitTemplate,
		home,
		command,
		env,
		serviceThrottleSeconds,
	)
}

func installPlatformService(home, exe string, pathDirs []string) error {
	dir := filepath.Join(home, systemdUserDir)
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return err
	}
	if err := writeServiceFile(filepath.Join(dir, serviceUnitName), renderUnit(home, exe, pathDirs)); err != nil {
		return err
	}
	wants := filepath.Join(dir, systemdWantsDir)
	if err := os.MkdirAll(wants, privateDirMode); err != nil {
		return err
	}
	link := filepath.Join(wants, serviceUnitName)
	if target, err := os.Readlink(link); err == nil && target == unitWantsTarget {
		return nil
	}
	if info, err := os.Lstat(link); err == nil {
		if info.Mode()&os.ModeSymlink == noSymlinkBits {
			return ierr.New(ierr.ErrValidation, serviceUnitConflictZH)
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	}
	return os.Symlink(unitWantsTarget, link)
}

func activatePlatformService(ctx context.Context, _ string) (bool, error) {
	if err := exec.CommandContext(ctx, systemctlCommand, systemctlUserFlag, systemctlReload).Run(); err != nil {
		return false, err
	}
	return exec.CommandContext(ctx, systemctlCommand, systemctlUserFlag, startCommand, serviceUnitName).Run() == nil, nil
}
