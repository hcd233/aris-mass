package config

const (
	// arisClientLegacyConfigDirName 旧版客户端配置目录名，仅用于兼容读取。
	arisClientLegacyConfigDirName = "trace"
)

const (
	noConfigSource       = ""
	emptyConfigBytes     = 0
	privateDirectoryMode = 0o700
	privateFileMode      = 0o600
)

const (
	resolveHomeEN        = "resolve user home directory"
	resolveHomeZH        = "无法确定用户主目录"
	readConfigEN         = "read aris client config"
	readConfigZH         = "无法读取 Aris 客户端配置"
	readLegacyEN         = "read aris client legacy config"
	readLegacyZH         = "无法读取旧版 Aris 客户端配置"
	decodeClientConfigEN = "decode aris client config"
	decodeClientConfigZH = "Aris 客户端配置格式无效，请重新运行 aris init"
	encodeConfigEN       = "encode aris client config"
	encodeConfigZH       = "无法编码 Aris 客户端配置"
	createDirectoryEN    = "create private directory"
	createDirectoryZH    = "无法创建私有配置目录"
	secureDirectoryEN    = "secure private directory"
	secureDirectoryZH    = "无法设置私有配置目录权限"
)
