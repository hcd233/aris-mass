package setup

import "github.com/hcd233/aris-mass/internal/common/constant"

const (
	connectStep = iota + 1
	apiKeyStep
	saveStep
	totalSteps = saveStep
)

const (
	defaultRoot     = ""
	noAPIKey        = ""
	noDetail        = ""
	apiKeyEnv       = "ARIS_API_KEY"
	maxAttempts     = 5
	lastAttempt     = maxAttempts - 1
	emptyInput      = ""
	blankLine       = ""
	schemeSeparator = "://"
	httpPrefix      = constant.HTTPSchemeHTTP + schemeSeparator
	httpsPrefix     = constant.ArisClientSchemeHTTPS + schemeSeparator
	pathSeparator   = "/"
	hostPlaceholder = "https://aris.example.com"
)

const (
	terminalRequiredZH = "aris init 需要交互式终端"
	connectTitleEN     = "Connect to server"
	connectTitleZH     = "连接服务器"
	hostPromptEN       = "Server host"
	hostPromptZH       = "服务器地址"
	hostRequiredEN     = "host is required"
	hostRequiredZH     = "请输入服务器地址"
	hostSchemeEN       = "host must start with http:// or https://"
	hostSchemeZH       = "服务器地址必须以 http:// 或 https:// 开头"
	connectingEN       = "Connecting to %s..."
	connectingZH       = "正在连接 %s…"
	retryConnectionEN  = "Connection failed. Retry?"
	retryConnectionZH  = "连接失败。是否重试？"
	checkAddressEN     = "Too many failed attempts. Re-run `aris init --host <url>` with a corrected address."
	checkAddressZH     = "多次连接失败。请检查地址后重新运行 `aris init --host <url>`。"
	keyTitleEN         = "Configure API key"
	keyTitleZH         = "配置 API 密钥"
	keyPromptEN        = "API key"
	keyPromptZH        = "API 密钥"
	keyRequiredEN      = "api key is required"
	keyRequiredZH      = "请输入 API 密钥"
	keepKeyEN          = "press Enter to keep current"
	keepKeyZH          = "按回车保留当前密钥"
	validatingKeyEN    = "Validating API key..."
	validatingKeyZH    = "正在校验 API 密钥…"
	keyFailureEN       = "API key validation failed"
	keyFailureZH       = "API 密钥校验失败"
	retryKeyEN         = "Retry API key?"
	retryKeyZH         = "是否重新校验 API 密钥？"
	checkKeyEN         = "Too many failed attempts. Re-run `aris init` or set ARIS_API_KEY with a valid key."
	checkKeyZH         = "多次校验失败。请重新运行 `aris init` 或将 ARIS_API_KEY 设为有效密钥。"
	continueEN         = "Continue"
	continueZH         = "继续"
	cancelEN           = "Cancel"
	cancelZH           = "取消"
	canceledEN         = "setup canceled"
	canceledZH         = "已取消初始化"
	formFailedEN       = "unable to read terminal input"
	formFailedZH       = "无法读取终端输入"
	saveTitleEN        = "Save configuration"
	saveTitleZH        = "保存配置"
	savingEN           = "Saving configuration..."
	savingZH           = "正在保存配置…"
	doneEN             = "Configuration completed"
	doneZH             = "配置完成"
	configFileEN       = "Config: %s"
	configFileZH       = "配置文件：%s"
	nextStepEN         = "Next: aris model export    # configure models for your agents"
	nextStepZH         = "下一步：aris model export    # 为本机 Agent 配置模型"
)
