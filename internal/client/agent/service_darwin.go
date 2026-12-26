//go:build darwin

package agent

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>%s</string>
    <string>%s</string>
  </array>
  <key>WorkingDirectory</key><string>%s</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key>
  <dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>%d</integer>
  <key>EnvironmentVariables</key>
  <dict><key>PATH</key><string>%s</string><key>ARIS_AGENT_FOREGROUND</key><string>1</string></dict>
</dict>
</plist>
`

func xmlEscape(value string) string {
	var buf bytes.Buffer
	if err := xml.EscapeText(&buf, []byte(value)); err != nil {
		return emptyField
	}
	return buf.String()
}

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
		// 普通 start 只唤起作业；-k 会中断运行中的任务，甚至打断已排队的拉起。
		cmd := exec.CommandContext(ctx, launchctlCommand, launchctlKickstart, job) //nolint:gosec // 固定命令与本机用户会话标识
		return requestServiceStart(ctx, cmd)
	}
	cmd := exec.CommandContext(ctx, launchctlCommand, launchctlBootstrap, session, plist) //nolint:gosec // 固定命令与私有单元路径
	if requested, err := requestServiceStart(ctx, cmd); requested {
		return true, err
	}
	cmd = exec.CommandContext(ctx, launchctlCommand, launchctlLoad, launchctlForceFlag, plist) //nolint:gosec // 固定命令与私有单元路径
	return requestServiceStart(ctx, cmd)
}
