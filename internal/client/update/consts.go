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

	arisClientOSDarwin  = "darwin"
	arisClientOSLinux   = "linux"
	arisClientArchAMD64 = "amd64"
	arisClientArchARM64 = "arm64"
)

const (
	versionParts      = 3
	versionSeparator  = "."
	minVersionPart    = 0
	versionsEqual     = 0
	noVersion         = ""
	unsetEnv          = ""
	noCommands        = 0
	agentCommand      = "agent"
	logsCommand       = "logs"
	checkResultBuffer = 1

	noAsset            = ""
	defaultBinaryPath  = ""
	unsetSource        = ""
	schemeSeparator    = "://"
	pathSeparator      = "/"
	lastRequestOffset  = 1
	firstPathSegment   = 0
	tagOffset          = 1
	lineBreak          = "\n"
	noDigest           = ""
	emptyLineFields    = 0
	fieldsWithFilename = 2
	digestField        = 0
	filenameField      = 1
	binaryFileMarker   = "*"
	overflowProbeBytes = 1
	noBytes            = 0
)

const (
	availableEN           = "! A new version %s is available (current %s) — run `aris update`\n"
	availableZH           = "! 发现新版本 %s（当前 %s），请运行 `aris update`\n"
	upToDateEN            = "aris is up to date (%s)\n"
	upToDateZH            = "aris 已是最新版本（%s）\n"
	updatedEN             = "Updated aris %s → %s (%s)\n"
	updatedZH             = "aris 已更新：%s → %s（%s）\n"
	downloadingEN         = "Downloading aris %s..."
	downloadingZH         = "正在下载 aris %s…"
	unknownVersionEN      = "Failed to determine the latest aris version."
	unknownVersionZH      = "无法确定 aris 的最新版本。"
	invalidChecksumEN     = "Checksum verification failed."
	invalidChecksumZH     = "校验和不匹配，未安装更新。"
	invalidChecksumFileEN = "Invalid checksum file."
	invalidChecksumFileZH = "校验和文件格式无效。"
	missingBinaryEN       = "Downloaded archive does not contain the aris binary."
	missingBinaryZH       = "下载的压缩包中没有 aris 可执行文件。"
	unsupportedPlatformEN = "Unsupported platform: %s/%s"
	unsupportedPlatformZH = "不支持的平台：%s/%s"
	redirectLimitEN       = "Too many redirects while fetching the release asset."
	redirectLimitZH       = "获取更新文件时重定向次数过多。"
	insecureSourceZH      = "拒绝不安全的更新源：%s"
	assetRejectedEN       = "Release asset request returned status %d."
	assetRejectedZH       = "下载更新文件失败，HTTP 状态码 %d。"
	archiveTooLargeEN     = "Downloaded release asset exceeds the %d byte limit."
	archiveTooLargeZH     = "下载的更新文件超过 %d 字节的大小限制。"
	binaryTooLargeEN      = "Extracted aris binary exceeds the %d byte limit."
	binaryTooLargeZH      = "解压出的 aris 可执行文件超过 %d 字节的大小限制。"
	createProbeEN         = "failed to create the latest release request"
	createProbeZH         = "无法创建最新版本查询请求"
	probeFailedEN         = "failed to request the latest release; check your network and update source"
	probeFailedZH         = "查询最新版本失败，请检查网络和更新源"
	createDownloadEN      = "failed to create the download request"
	createDownloadZH      = "无法创建更新文件下载请求"
	downloadFailedEN      = "failed to download the release asset"
	downloadFailedZH      = "下载更新文件失败"
	readFailedEN          = "failed to read the release asset"
	readFailedZH          = "读取更新文件失败"
	openArchiveEN         = "failed to open the release archive"
	openArchiveZH         = "无法打开更新压缩包"
	readArchiveEN         = "failed to read the release archive"
	readArchiveZH         = "读取更新压缩包失败"
	extractFailedEN       = "failed to extract the aris binary"
	extractFailedZH       = "解压 aris 可执行文件失败"
	readOnlyEN            = "target directory is not writable"
	readOnlyZH            = "安装目录不可写，请检查目录权限"
	parseSourceEN         = "invalid update source URL"
	parseSourceZH         = "更新源地址格式无效"
)
