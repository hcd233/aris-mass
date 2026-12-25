// Package update 实现 aris 客户端的使用中更新检查与 aris update 自更新。
package update

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

// parseVersion 解析 vX.Y.Z / X.Y.Z 版本号；缺省段补 0，含非数字段（如 dev、rc）即不可解析
func parseVersion(version string) ([versionParts]int, bool) {
	var parts [versionParts]int
	trimmed := strings.TrimPrefix(version, arisClientVersionPrefixV)
	if trimmed == noVersion {
		return parts, false
	}
	fields := strings.Split(trimmed, versionSeparator)
	if len(fields) > len(parts) {
		return parts, false
	}
	for index, field := range fields {
		value, err := strconv.Atoi(field)
		if err != nil || value < minVersionPart {
			return parts, false
		}
		parts[index] = value
	}
	return parts, true
}

// compareVersions 比较 latest 与 current（同 cmp.Compare 语义）；任一版本不可解析时 ok=false
func compareVersions(latest, current string) (result int, ok bool) {
	latestParts, latestOK := parseVersion(latest)
	currentParts, currentOK := parseVersion(current)
	if !latestOK || !currentOK {
		return versionsEqual, false
	}
	return slices.Compare(latestParts[:], currentParts[:]), true
}

// IsNewer 判断 latest 是否比 current 更新；任一版本不可解析时返回 false（避免误判降级与预发布）
func IsNewer(latest, current string) bool {
	result, ok := compareVersions(latest, current)
	return ok && result > versionsEqual
}

// IsUpToDate 判断 current 是否已不低于 latest；任一版本不可解析时返回 false
func IsUpToDate(latest, current string) bool {
	result, ok := compareVersions(latest, current)
	return ok && result <= versionsEqual
}

// ShouldCheck 判断当前构建与终端环境是否参与使用中更新检查
func ShouldCheck(current string, interactive bool) bool {
	if !interactive || current == noVersion || current == constant.ArisClientDevVersion {
		return false
	}
	if _, ok := parseVersion(current); !ok {
		return false
	}
	return !envTrue(constant.ArisClientNoUpdateCheckEnv)
}

// envTrue 判断布尔语义环境变量是否为真值（大小写不敏感）
func envTrue(name string) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	if value == unsetEnv {
		return false
	}
	values := strings.Split(arisClientEnvValueTrueList, arisClientEnvValueSeparator)
	return slices.Contains(values, value)
}

// ShouldCheckCommand 判断命令路径是否参与使用中更新检查：自更新、版本命令和日志查看不参与
func ShouldCheckCommand(commandPath []string) bool {
	if len(commandPath) == noCommands || slices.Equal(commandPath, []string{agentCommand, logsCommand}) {
		return false
	}
	for _, name := range commandPath {
		switch name {
		case constant.ArisClientCommandUpdate, constant.ArisClientCommandVersion:
			return false
		}
	}
	return true
}
