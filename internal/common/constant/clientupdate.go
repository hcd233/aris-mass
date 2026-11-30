package constant

import "time"

// aris 客户端自更新（aris update）与使用中更新检查常量
const (
	// ArisClientReleaseAssetFormat release 资产名模板（os, arch）
	ArisClientReleaseAssetFormat = "aris-%s-%s.tar.gz"
	// ArisClientReleaseChecksumSuffix 资产校验文件后缀
	ArisClientReleaseChecksumSuffix = ".sha256"

	// ArisClientUpdateBaseURLEnv 覆盖更新源（镜像/测试用）
	ArisClientUpdateBaseURLEnv = "ARIS_UPDATE_BASE_URL"
	// ArisClientNoUpdateCheckEnv 置为真值即关闭使用中更新检查
	ArisClientNoUpdateCheckEnv = "ARIS_NO_UPDATE_CHECK"

	// ArisClientUpdateCheckTimeout 使用中检查（HEAD 取 tag）超时
	ArisClientUpdateCheckTimeout = 1500 * time.Millisecond
	// ArisClientUpdateMaxArchiveBytes 归档下载与解包的体积上限
	ArisClientUpdateMaxArchiveBytes = 64 << 20

	// ArisClientUpdateBinaryMode 安装后的二进制权限
	ArisClientUpdateBinaryMode = 0o700

	// ArisClientDevVersion 本地构建的版本号（release 构建经 -ldflags -X main.version 覆盖）
	ArisClientDevVersion = "dev"

	// ArisClientCommandUpdate 自更新命令，不参与使用中更新检查
	ArisClientCommandUpdate = "update"
	// ArisClientCommandVersion 版本命令，不参与使用中更新检查
	ArisClientCommandVersion = "version"
)

// aris 客户端更新提示与 aris update 输出文案
const (
	ArisClientUpdateInsecureSourceFormat = "Refusing insecure update source: %s"
)
