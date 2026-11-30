package update

import (
	"time"
)

const (
	// arisClientReleaseBaseURL release 资产源；与 install_aris_client.sh.tmpl 的 gh_base 同源
	arisClientReleaseBaseURL = "https://github.com/hcd233/aris-mass/releases/latest/download"
	// arisClientReleaseDownloadSegment 重定向地址中携带 tag 的路径段：releases/download/<tag>/<asset>
	arisClientReleaseDownloadSegment = "download"
	// arisClientEnvValueTrueList 环境变量视为真值的取值（大小写不敏感）
	arisClientEnvValueTrueList = "1,true,yes,on"
	// arisClientEnvValueSeparator 真值列表分隔符
	arisClientEnvValueSeparator = ","
	// arisClientUpdateProbeTimeout aris update 解析最新 tag 的超时（显式命令容忍慢网络）
	arisClientUpdateProbeTimeout = 30 * time.Second
	// arisClientUpdateNoticeWait 命令结束后等待提示的最长时间
	arisClientUpdateNoticeWait = 400 * time.Millisecond
	// arisClientUpdateDownloadTimeout 下载、校验与替换的整体超时
	arisClientUpdateDownloadTimeout = 5 * time.Minute
	// arisClientUpdateMaxRedirects 更新源重定向跳数上限（默认 10 跳）
	arisClientUpdateMaxRedirects = 10
	// arisClientLoopbackHost 允许 http 更新的本地主机名（mirror/测试）
	arisClientLoopbackHost = "localhost"
	// arisClientUpdateProbePattern 目标目录可写性预检临时文件模板
	arisClientUpdateProbePattern = ".aris-update-probe-*"
	// arisClientVersionPrefixV 版本 tag 的 v 前缀
	arisClientVersionPrefixV = "v"

	arisClientUpdateAvailableFormat           = "! A new version %s is available (current %s) — run `aris update`"
	arisClientUpdateUpToDateFormat            = "aris is up to date (%s)"
	arisClientUpdateDoneFormat                = "Updated aris %s → %s (%s)"
	arisClientUpdateDownloadingFormat         = "Downloading aris %s..."
	arisClientUpdateVersionUnknownMessage     = "Failed to determine the latest aris version."
	arisClientUpdateChecksumMessage           = "Checksum verification failed."
	arisClientUpdateChecksumFormatMessage     = "Invalid checksum file."
	arisClientUpdateArchiveMemberMessage      = "Downloaded archive does not contain the aris binary."
	arisClientUpdateUnsupportedPlatformFormat = "Unsupported platform: %s/%s"
	arisClientUpdateTooManyRedirectsMessage   = "Too many redirects while fetching the release asset."
	arisClientUpdateAssetStatusFormat         = "Release asset %s returned status %d."
	arisClientUpdateArchiveTooLargeFormat     = "Downloaded release asset exceeds the %d byte limit."
	arisClientUpdateBinaryTooLargeFormat      = "Extracted aris binary exceeds the %d byte limit."

	arisClientOSDarwin  = "darwin"
	arisClientOSLinux   = "linux"
	arisClientArchAMD64 = "amd64"
	arisClientArchARM64 = "arm64"
)
