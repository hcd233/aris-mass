package model

const (
	writeProbePattern = ".aris-write-*"
	tokenThousands    = 1000
	fullHelpWidth     = 58
	privateDirMode    = 0o700
	privateFileMode   = 0o600
	openCodeSettings  = "settings"
	headerAPIKey      = "x-api-key"
	keyTools          = "tools"
	keyTemperature    = "temperature"
	keyOutput         = "output"
	keyReasoning      = "reasoning"
	keySupported      = "supported"
	keyEffort         = "effort"
	keyLimit          = "limit"
	keyCapabilities   = "capabilities"
	keyCost           = "cost"
	keyCache          = "cache"
	keyRead           = "read"
	keyWrite          = "write"
	labelChat         = "OpenAI Chat Completions"
	labelResponses    = "OpenAI Responses"
	labelMessages     = "Anthropic Messages"
	unknownSize       = "—"
	millionSuffix     = "M"
	thousandSuffix    = "K"
	exactMultiple     = 0
)

const (
	emptyText        = ""
	emptyLength      = 0
	firstIndex       = 0
	indexStep        = 1
	singleChoice     = 1
	unsetProtocol    = ""
	missingLimit     = 0
	backupSuffix     = ".bak"
	hiddenFilePrefix = "."
	urlPathSeparator = "/"
)

// 向导按键与屏幕布局。按键值不随提示语言变化。
const (
	keyFilter         = "/"
	keySpace          = " "
	keyYes            = "y"
	keyYesUpper       = "Y"
	keyNo             = "n"
	keyNoUpper        = "N"
	moveUp            = -1
	moveDown          = 1
	dropRune          = -1
	minDimension      = 1
	maxListRows       = 10
	frameRows         = 7
	compactFooterRows = 2
	compactHeaderRows = 2
	compactPromptRows = 1
	noPadding         = 0
	minGap            = 1
	backspaceRunes    = 1
	centerDivisor     = 2
	minModelWidth     = 24
	columnWidth       = 10
	contextColumn     = 1
	outputColumn      = 2
	filterReserve     = 5
	stepSeparator     = "  ──  "
	brandTitle        = "◆ aris"
	scrollFormat      = " · ↑↓ %d/%d"
	ruleGlyph         = "─"
	ellipsis          = "…"
	caret             = "▏"
	filterPrefix      = "/ "
	space             = " "
	cursorPrefix      = "❯ "
	rowIndent         = "  "
	columnIndent      = "      "
	checkedBox        = "[✓] "
	uncheckedBox      = "[ ] "
	detailPrefix      = "↳ "
	detailSeparator   = " · "
	successPrefix     = "✓ "
	warningPrefix     = "! "
	homePrefix        = "~/"
	postPrefix        = "POST "
	previousPrefix    = "− "
	nextPrefix        = "+ "
	affectedPrefix    = "  · "
	removedPrefix     = "  − "
)

const (
	modelsStepIndex = iota
	harnessStepIndex
	protocolStepIndex
)

const (
	exportTitleEN       = "  model export"
	exportTitleZH       = "  模型导出"
	stepModelsEN        = "01 Models"
	stepModelsZH        = "01 模型"
	stepHarnessEN       = "02 Harness"
	stepHarnessZH       = "02 客户端"
	stepProtocolEN      = "03 Protocol"
	stepProtocolZH      = "03 协议"
	modelsDoneFormatEN  = "✓ %d models"
	modelsDoneFormatZH  = "✓ %d 个模型"
	stepProviderEN      = "Provider"
	stepProviderZH      = "服务商"
	stepReviewEN        = "! Review"
	stepReviewZH        = "! 确认更改"
	filterPlaceholderEN = "Filter models"
	filterPlaceholderZH = "筛选模型"
	selectedFormatEN    = "%d selected"
	selectedFormatZH    = "已选 %d 个"
	modelsHelpEN        = "↑↓ move · space toggle · / filter · enter next · esc back"
	modelsHelpZH        = "↑↓ 移动 · 空格勾选/取消 · / 筛选 · 回车下一步 · Esc 返回"
	compactHelpEN       = "↑↓  space  /  enter  esc"
	compactHelpZH       = "↑↓  空格  /  回车  Esc"
	filterHelpEN        = "enter finish · esc stop filter"
	filterHelpZH        = "回车完成 · Esc 退出筛选"
	emptyMatchesEN      = "No matching models"
	emptyMatchesZH      = "没有匹配的模型"
	emptyHelpEN         = "Esc to clear filter"
	emptyHelpZH         = "按 Esc 清除筛选"
	columnModelEN       = "MODEL"
	columnModelZH       = "模型"
	columnContextEN     = "CONTEXT"
	columnContextZH     = "上下文"
	columnOutputEN      = "OUTPUT"
	columnOutputZH      = "输出"
	outputHintEN        = " · out "
	outputHintZH        = " · 输出 "
	modelsRequiredEN    = "Select at least one model"
	modelsRequiredZH    = "请至少选择一个模型"
)

const (
	actionNextEN        = "next"
	actionNextZH        = "下一步"
	actionExportEN      = "export"
	actionExportZH      = "导出"
	harnessPromptEN     = "Choose a harness"
	harnessPromptZH     = "选择客户端"
	fixedProtocolEN     = " · fixed: "
	fixedProtocolZH     = " · 固定协议："
	selectKeysEN        = "↑↓ move · esc back · enter "
	selectKeysZH        = "↑↓ 移动 · Esc 返回 · 回车"
	providerPromptEN    = "Select provider · "
	providerPromptZH    = "选择服务商 · "
	choiceHintEN        = "Only the selected connection will be updated"
	choiceHintZH        = "只更新选中的连接"
	providerKeysEN      = "↑↓ move · esc back · enter select"
	providerKeysZH      = "↑↓ 移动 · Esc 返回 · 回车选择"
	currentMarkEN       = "  [Current]"
	currentMarkZH       = "  [当前]"
	defaultMarkEN       = "  [Default]"
	defaultMarkZH       = "  [默认]"
	protocolPromptEN    = "Choose an API protocol"
	protocolPromptZH    = "选择 API 协议"
	labelKeepEachEN     = "Keep each connection"
	labelKeepEachZH     = "沿用各连接的协议"
	newProviderLabelEN  = "new provider"
	newProviderLabelZH  = "新服务商"
	actionReviewEN      = "review"
	actionReviewZH      = "核对更改"
	affectedFormatEN    = "Also affected: %d"
	affectedFormatZH    = "其他受影响的模型：%d 个"
	removedFormatEN     = "Remove %d unselected:"
	removedFormatZH     = "将移除 %d 个未选中的模型："
	reviewPromptEN      = "Apply changes? [y/N]"
	reviewPromptZH      = "确认应用更改？ [y/N]"
	reviewKeysEN        = "y apply · enter/esc back"
	reviewKeysZH        = "y 应用 · 回车/Esc 返回"
	missingConnectionEN = "No writable connection"
	missingConnectionZH = "没有可写入的连接"
)

const (
	chooseProviderEN          = "select a provider before exporting"
	chooseProviderZH          = "请先选择服务商再导出"
	missingExportConnectionEN = "missing export connection"
	missingExportConnectionZH = "缺少导出连接"
	oneProviderPerFileEN      = "select one provider per file"
	oneProviderPerFileZH      = "每个文件只能选择一个服务商"
	unsupportedProtocolEN     = "unsupported export protocol"
	unsupportedProtocolZH     = "不支持此导出协议"
	unknownTargetEN           = "unknown export target"
	unknownTargetZH           = "未知的导出目标"
)

const (
	readExportFileEN             = "read export file"
	readExportFileZH             = "无法读取导出文件"
	readPreviousBackupEN         = "read previous backup"
	readPreviousBackupZH         = "无法读取上次备份"
	invalidDSHPatchEN            = "invalid dsh patch"
	invalidDSHPatchZH            = "DSH 补丁格式无效"
	invalidMiniMaxProviderEN     = "invalid MiniMax Code provider configuration"
	invalidMiniMaxProviderZH     = "MiniMax Code 服务商配置无效"
	invalidJSONEN                = "invalid JSON configuration"
	invalidJSONZH                = "JSON 配置无效"
	conflictingOpenCodeFormatsEN = "conflicting OpenCode provider formats"
	conflictingOpenCodeFormatsZH = "OpenCode 服务商配置格式冲突"
	invalidProvidersEN           = "invalid providers block"
	invalidProvidersZH           = "providers 配置段无效"
	invalidProviderEN            = "invalid provider configuration"
	invalidProviderZH            = "服务商配置无效"
	invalidLegacyProviderEN      = "invalid legacy provider"
	invalidLegacyProviderZH      = "旧版服务商配置无效"
	conflictingLegacyProtocolsEN = "conflicting legacy provider protocols"
	conflictingLegacyProtocolsZH = "新旧服务商配置的协议冲突"
	mixedAdaptersEN              = "mixed OpenCode adapter formats"
	mixedAdaptersZH              = "OpenCode 配置混用了不同的适配器格式"
	unknownProtocolEN            = "unknown provider protocol; check the existing configuration"
	unknownProtocolZH            = "无法识别服务商协议，请检查现有配置"
	invalidProviderModelEN       = "invalid provider model"
	invalidProviderModelZH       = "服务商模型配置无效"
	modelOverrideEN              = "model protocol or address override; resolve it before exporting"
	modelOverrideZH              = "模型单独指定了协议或地址，请先处理再导出"
	invalidOpenCodeModelsEN      = "invalid OpenCode models"
	invalidOpenCodeModelsZH      = "OpenCode 模型配置无效"
	invalidProviderModelsEN      = "invalid provider models"
	invalidProviderModelsZH      = "服务商模型列表无效"
	miniMaxIDTakenEN             = "MiniMax Code provider aris-mass is already in use"
	miniMaxIDTakenZH             = "MiniMax Code 服务商标识 aris-mass 已被占用"
	invalidMiniMaxProtocolEN     = "invalid MiniMax Code provider protocol or id"
	invalidMiniMaxProtocolZH     = "MiniMax Code 服务商协议或标识无效"
	unknownQoderIDEN             = "unrecognized Qoder provider id"
	unknownQoderIDZH             = "无法识别 Qoder 服务商标识"
	invalidQoderProtocolEN       = "unknown or inconsistent Qoder protocol"
	invalidQoderProtocolZH       = "Qoder 协议未知或与地址不匹配"
)

const (
	readConfigFileEN   = "read config file"
	readConfigFileZH   = "无法读取配置文件"
	decodeConfigFileEN = "decode config file"
	decodeConfigFileZH = "无法解析配置文件"
	encodeConfigFileEN = "encode config file"
	encodeConfigFileZH = "无法编码配置文件"
)

const (
	resolveConfigPathEN   = "resolve config path"
	resolveConfigPathZH   = "无法解析配置文件路径"
	statConfigDirEN       = "stat config directory"
	statConfigDirZH       = "无法检查配置目录"
	createConfigDirEN     = "create config directory"
	createConfigDirZH     = "无法创建配置目录"
	checkDestinationDirEN = "check destination directory"
	checkDestinationDirZH = "无法检查目标目录是否可写"
	cleanWriteProbeEN     = "clean up write probe"
	cleanWriteProbeZH     = "无法清理写入测试文件"
	closeWriteProbeEN     = "close write probe"
	closeWriteProbeZH     = "无法关闭写入测试文件"
	checkBackupEN         = "check backup"
	checkBackupZH         = "无法检查备份文件"
	preserveBackupEN      = "preserve previous backup"
	preserveBackupZH      = "无法保留上次备份"
)

const (
	partialWriteEN      = "already written: %s; %s"
	partialWriteZH      = "已写入：%s；%s"
	writeFailedEN       = "write failed: %s; %s"
	writeFailedZH       = "写入失败：%s；%s"
	configWrittenEN     = "config written: %s; %s"
	configWrittenZH     = "配置已写入：%s；%s"
	previewChangedEN    = "file changed after preview; retry export: %s"
	previewChangedZH    = "预览后文件已更改，请重新导出：%s"
	notRegularBackupEN  = "not a regular backup file: %s"
	notRegularBackupZH  = "备份路径不是普通文件：%s"
	checkBackupPathEN   = "check backup: %s"
	checkBackupPathZH   = "请检查备份：%s"
	restoreFailedEN     = checkBackupPathEN + "; recovery path: %s"
	restoreFailedZH     = checkBackupPathZH + "；恢复路径：%s"
	backupRetainedEN    = "backup: %s; old backup retained: %s"
	backupRetainedZH    = "备份：%s；旧备份保留在：%s"
	secureConfigDirEN   = "secure config directory"
	secureConfigDirZH   = "无法设置配置目录权限"
	statQoderSettingsEN = "stat Qoder settings"
	statQoderSettingsZH = "无法检查 Qoder 配置文件"
)

// yaml.Node 的映射内容按键、值交替排列。
const (
	yamlPairSize          = 2
	yamlValueOffset       = 1
	yamlCommentPrefix     = "#"
	yamlKeySuffix         = ":"
	yamlIndentPrefix      = " "
	yamlRefsHeader        = clientModelKeyRefs + yamlKeySuffix
	missingLine           = -1
	dshPlainScalarPattern = `^[A-Za-z0-9._~+/=:-]+$`
)

const (
	readDSHPatchEN       = "read dsh patch file"
	readDSHPatchZH       = "无法读取 DSH 补丁文件"
	parseDSHEntryEN      = "parse dsh patch entry"
	parseDSHEntryZH      = "无法解析 DSH 补丁条目"
	decodeDSHConfigEN    = "decode dsh patch config"
	decodeDSHConfigZH    = "无法解析 DSH 补丁配置"
	encodeDSHEntryEN     = "encode dsh patch entry"
	encodeDSHEntryZH     = "无法编码 DSH 补丁条目"
	closeDSHEncoderEN    = "close dsh patch encoder"
	closeDSHEncoderZH    = "无法关闭 DSH 补丁编码器"
	readDSHCredentialsEN = "read dsh credentials"
	readDSHCredentialsZH = "无法读取 DSH 凭据文件"
)

const (
	encodeMiniMaxProviderEN = "encode MiniMax Code provider"
	encodeMiniMaxProviderZH = "无法编码 MiniMax Code 服务商配置"
	encodeMiniMaxConfigEN   = "encode MiniMax Code config"
	encodeMiniMaxConfigZH   = "无法编码 MiniMax Code 配置"
	closeMiniMaxEncoderEN   = "close MiniMax Code encoder"
	closeMiniMaxEncoderZH   = "无法关闭 MiniMax Code 编码器"
	readMiniMaxConfigEN     = "read MiniMax Code config"
	readMiniMaxConfigZH     = "无法读取 MiniMax Code 配置"
	singleMiniMaxDocumentEN = "expected a single MiniMax Code YAML document"
	singleMiniMaxDocumentZH = "MiniMax Code 配置必须是单个 YAML 文档"
	miniMaxMappingEN        = "expected a mapping in MiniMax Code config"
	miniMaxMappingZH        = "MiniMax Code 配置应为键值映射"
	miniMaxScalarKeysEN     = "expected scalar keys in MiniMax Code config"
	miniMaxScalarKeysZH     = "MiniMax Code 配置的键必须是标量"
	miniMaxInheritedEN      = "cannot update inherited YAML fields in MiniMax Code config"
	miniMaxInheritedZH      = "无法更新 MiniMax Code 配置中继承的 YAML 字段"
	miniMaxSharedEN         = "cannot update shared YAML values in MiniMax Code config"
	miniMaxSharedZH         = "无法更新 MiniMax Code 配置中共享的 YAML 值"
	miniMaxAnchoredEN       = "cannot replace anchored YAML values in MiniMax Code config"
	miniMaxAnchoredZH       = "无法替换 MiniMax Code 配置中带锚点的 YAML 值"
)

// Codex TOML：保留表头、转义和字段原文，不参与界面翻译。
const (
	tomlTablePattern         = `^\s*\[{1,2}\s*[A-Za-z0-9_."'-]+(?:\s*\.\s*[A-Za-z0-9_."'-]+)*\s*\]{1,2}\s*(?:#.*)?$`
	tomlProviderPatternStart = `^\s*\[\s*model_providers\s*\.\s*(?:"?`
	tomlProviderPatternEnd   = `"?)\s*\]\s*(?:#.*)?$`
	tomlProfilesPattern      = `^\s*\[\s*profiles\s*\.`
	tomlMemoriesPattern      = `^\s*\[\s*"?memories"?\s*\]\s*(?:#.*)?$`
	tomlRootKeysPattern      = `^\s*(model|model_provider|model_context_window)\s*=`
	tomlMemoryKeyPattern     = `^\s*(?:extract_model|consolidation_model)\s*=`
	tomlRootModelPattern     = `^\s*model\s*=`
	tomlMultilineBasic       = `"""`
	tomlMultilineLiteral     = `'''`
	tomlEscapedQuote         = `\"`
	tomlAssignment           = "="
	tomlModelPrefix          = "model = "
	tomlProviderPrefix       = "model_provider = "
	tomlContextPrefix        = "model_context_window = "
	tomlProviderStart        = `[model_providers.`
	tomlTableEnd             = `]`
	tomlNamePrefix           = `name = `
	tomlBaseURLPrefix        = `base_url = `
	tomlWireAPI              = `wire_api = "responses"`
	tomlTokenPrefix          = `experimental_bearer_token = `
	tomlExtractPrefix        = "extract_model = "
	tomlConsolidationPrefix  = "consolidation_model = "
	tomlMemoriesSection      = "[memories]"
)

const (
	modelsStage = iota + 1
	harnessStage
	connectionStage
	protocolStage
	reviewStage
	finishedStage
)

const (
	defaultWidth    = 80
	defaultHeight   = 24
	apiResponses    = "openai-responses"
	apiMessages     = "anthropic-messages"
	openCodePackage = "package"
	sdkMessages     = "@ai-sdk/anthropic"
	sdkResponses    = "@ai-sdk/openai"
	modernChat      = "@opencode/ai/providers/openai-compatible"
	modernResponses = "@opencode/ai/providers/openai-compatible/responses"
	modernMessages  = "@opencode/ai/providers/anthropic-compatible"
	// clientModelProviderID 本工具写入各 harness 的 provider 标识
	clientModelProviderID = "aris-mass"
	// clientModelLegacyProviderID 品牌升级前的 provider 标识。
	// 导出时把旧键整体迁移到新键并删除旧键，避免用户配置里留下孤儿 provider。
	clientModelLegacyProviderID = "aris-proxy"
	// clientModelTargetOpenCode OpenCode 目标标识
	clientModelTargetOpenCode = "opencode"
	// clientModelTargetPi Pi 目标标识
	clientModelTargetPi = "pi"
	// clientModelTargetCodex Codex 目标标识
	clientModelTargetCodex = "codex"
	// clientModelTargetClaudeCode Claude Code 目标标识
	clientModelTargetClaudeCode = "claude-code"
	// clientModelTargetDSH DSH（DeepSeek Harness）目标标识
	clientModelTargetDSH = "dsh"
	// clientModelTargetQoder Qoder 目标标识
	clientModelTargetQoder       = "qoder"
	clientModelTargetMiniMaxCode = "minimax-code"
	// clientModelDefaultContext context 缺省值
	clientModelDefaultContext = 128000
	// clientModelOpenCodeDefaultOutput OpenCode output 缺省值
	clientModelOpenCodeDefaultOutput = 64000
	// clientModelPiDefaultMaxTokens Pi maxTokens 缺省值
	clientModelPiDefaultMaxTokens = 16384
	// clientModelOpenCodeNPM OpenCode provider npm 包名
	clientModelOpenCodeNPM = "@ai-sdk/openai-compatible"
	// clientModelOneMContext 1M 上下文阈值（达到则 Claude Code alias 加 [1m] 后缀）
	clientModelOneMContext = 1_000_000
	// clientModelClaudeOneMSuffix Claude Code 1M 上下文模型名后缀
	clientModelClaudeOneMSuffix = "[1m]"

	clientModelKeyModels = "models"
	clientModelKeyName   = "name"
	clientModelKeyAPIKey = "apiKey"
	clientModelKeyAPI    = "api"
	clientModelAPIOpenAI = "openai-completions"
	clientModelKeyID     = "id"
	// clientModelKeyProviders Pi models.json 顶层 provider 包裹键
	clientModelKeyProviders = "providers"
	// clientModelKeyBaseUrl Pi provider 的 baseUrl 字段（Pi 用小写 url，与 OpenCode 的 baseURL 不同）
	clientModelKeyBaseUrl = "baseUrl"
	// clientModelKeyProvider OpenCode opencode.json 顶层 provider 包裹键
	clientModelKeyProvider = "provider"
	// clientModelKeyNPM OpenCode provider 的 npm 包字段
	clientModelKeyNPM = "npm"
	// clientModelKeyOptions OpenCode provider 的 options 块
	clientModelKeyOptions = "options"
	// clientModelKeyBaseURL OpenCode provider 的 baseURL 字段（大小写与 Pi 的 baseUrl 不同）
	clientModelKeyBaseURL = "baseURL"
	// clientModelKeyHeaders OpenCode provider 的 headers 块
	clientModelKeyHeaders = "headers"
	// clientModelKeyContextWindow DSH 模型上下文窗口
	clientModelKeyContextWindow = "contextWindow"
	// clientModelKeyMaxTokens DSH 模型单次输出上限
	clientModelKeyMaxTokens = "maxTokens"
	// clientModelKeyInput DSH 模型输入模态
	clientModelKeyInput = "input"
	// clientModelKeyDisplayName DSH provider 展示名
	clientModelKeyDisplayName = "displayName"
	// clientModelKeyAPIKeyEnv DSH provider 的凭证引用名
	clientModelKeyAPIKeyEnv = "apiKeyEnv"
	// clientModelKeyRefs DSH 凭证文件的名字引用块
	clientModelKeyRefs = "refs"
	// clientModelKeyType Qoder provider 类型字段
	clientModelKeyType = "type"
	// clientModelKeyProtocol Qoder provider 协议字段
	clientModelKeyProtocol = "protocol"
	// clientModelKeyAuthType Qoder provider 鉴权方式字段
	clientModelKeyAuthType = "authType"
	// clientModelKeyModel Qoder 模型条目的模型名（也是 provider 的默认模型字段）
	clientModelKeyModel = "model"

	clientModelOpenCodePath      = ".config/opencode/opencode.json"
	clientModelPiPath            = ".pi/agent/models.json"
	clientModelMiniMaxDir        = ".minimax"
	clientModelMiniMaxConfig     = "config.yaml"
	clientModelMiniMaxDataEnv    = "MINIMAX_DATA_DIR"
	clientModelMavisDataEnv      = "MAVIS_DATA_DIR"
	clientModelMiniMaxCustomKind = "custom"
	clientModelMiniMaxManual     = "manual"
	qoderAnthropic               = "anthropic"
	qoderAPIKey                  = "api-key"
	// clientModelCodexPath codex config 路径
	clientModelCodexPath = ".codex/config.toml"
	// clientModelClaudeCodePath claude code settings 路径
	clientModelClaudeCodePath = ".claude/settings.json"
	// clientModelQoderPath Qoder 国际版 settings 路径（相对 home）
	clientModelQoderPath = ".qoder/settings.json"
	// clientModelQoderCNPath Qoder 国内版 settings 路径（相对 home）
	clientModelQoderCNPath = ".qoder-cn/settings.json"
	// clientModelQoderProviderPrefix Qoder 自定义 provider 键前缀（与 Qoder UI 生成的键一致）
	clientModelQoderProviderPrefix = "qoder-custom-"
	// clientModelQoderProviderType Qoder provider 类型
	clientModelQoderProviderType = "openai-compatible"
	// clientModelQoderProtocol Qoder provider 协议
	clientModelQoderProtocol = "openai"
	// clientModelQoderAuthType Qoder provider 鉴权方式
	clientModelQoderAuthType = "bearer"
	// clientModelQoderThinkingMode Qoder 思考模式（openai 协议固定 enabled）
	clientModelQoderThinkingMode = "enabled"
	// clientModelQoderDefaultOutput Qoder maxOutputTokens 缺省值
	clientModelQoderDefaultOutput = 8192
	// clientModelDSHProfilesPath DSH profile 根目录（相对 home）
	clientModelDSHProfilesPath = ".dsh/profiles"
	// clientModelDSHPatchFile DSH profile 的补丁层文件名
	clientModelDSHPatchFile = "cordis.patch.yml"
	// clientModelDSHCredentialsFile DSH 凭证文件名（相对 DSH home）
	clientModelDSHCredentialsFile = ".credentials.yaml"
	// clientModelDSHDefaultProfile 无显式 profile 时优先使用的 profile 名
	clientModelDSHDefaultProfile = "desktop"
	// clientModelDSHEntryID DSH llm provider 条目的 patch id
	clientModelDSHEntryID = "llm-pi-ai"
	// clientModelDSHEntryName 该条目对应的 DSH 插件包名
	clientModelDSHEntryName = "@deepseek-ai/dsh-llm-pi-ai"
	// clientModelDSHProviderID 本工具写入 DSH providers 的 provider 标识
	clientModelDSHProviderID = "aris"
	// clientModelDSHProviderDisplayName provider 缺省展示名
	clientModelDSHProviderDisplayName = "Aris"
	// clientModelDSHCredentialRef 凭证引用名：同时写进 apiKeyEnv 与 credentials.refs
	clientModelDSHCredentialRef = "ARIS_API_KEY"
	// clientModelDSHPatchEntryPrefix patch 条目的 id 行前缀
	clientModelDSHPatchEntryPrefix = "- id: "
	// clientModelYAMLListItemPrefix YAML 顶层列表项前缀
	clientModelYAMLListItemPrefix = "- "
	// clientModelYAMLIndent YAML 两空格缩进
	clientModelYAMLIndent = "  "
	// clientModelYAMLKeySep YAML 键值分隔符
	clientModelYAMLKeySep = ": "
	// clientModelDSHCredentialsHeader 凭证文件缺失时的最小骨架
	clientModelDSHCredentialsHeader = "version: 1\nrecords: {}\n"
	// clientModelDSHNameWordSep 模型展示名的分词分隔符（alias 按 `-` 分词后逐词首字母大写）
	clientModelDSHNameWordSep = "-"

	clientModelLabelOpenCode   = "OpenCode"
	clientModelLabelPi         = "Pi"
	clientModelLabelCodex      = "Codex"
	clientModelLabelClaudeCode = "Claude Code"
	// clientModelLabelDSH DSH 展示名
	clientModelLabelDSH = "DSH"
	// clientModelLabelQoder Qoder 展示名
	clientModelLabelQoder       = "Qoder"
	clientModelLabelMiniMaxCode = "MiniMax Code"

	clientModelAuthBearer   = "Bearer "
	clientModelParentRel    = ".."
	clientModelParentRelSep = "../"

	// clientModelLabelArisMass Codex provider 展示名
	clientModelLabelArisMass = "Aris MaaS"
	// clientModelDefaultMemoryModel memories 表模型缺省值
	clientModelDefaultMemoryModel = ""
	// clientModelKeyEnv Claude Code settings.json 的 env 键
	clientModelKeyEnv = "env"
	// clientModelKeyReasoningEfforts DSH 模型推理强度映射键（思考级别 → 上游 reasoning_effort 值）
	clientModelKeyReasoningEfforts = "reasoningEfforts"
	// clientModelThinkingLevelOff Pi / DSH 的「关闭思考」级别；对应上游 reasoning_effort=none
	clientModelThinkingLevelOff = "off"
	// clientModelYAMLNullTag YAML null 标签（DSH reasoningEfforts 的 off: null）
	clientModelYAMLNullTag = "!!null"
	// YAML 合并键不是普通字段；直接覆盖继承的映射可能丢失用户配置。
	clientModelYAMLMergeTag = "!!merge"

	claudeEnvBaseURL   = "ANTHROPIC_BASE_URL"
	claudeEnvAuthToken = "ANTHROPIC_AUTH_TOKEN"

	clientModelCRLF = "\r\n"
	clientModelLF   = "\n"
)

const (
	needInitEN             = "Not initialized. Run `aris init` first."
	needInitZH             = "尚未初始化，请先运行 `aris init`。"
	nonInteractiveZH       = "aris model export 需要交互式终端"
	fetchingEN             = "Fetching models from server..."
	fetchingZH             = "正在从服务器获取模型…"
	emptyModelsEN          = "No enabled models found on the server."
	emptyModelsZH          = "服务器上没有已启用的模型。"
	resolveHomeEN          = "resolve home directory"
	resolveHomeZH          = "无法确定用户主目录"
	runWizardEN            = "run export wizard"
	runWizardZH            = "无法运行导出向导"
	exportCanceledEN       = "export canceled; no files written"
	exportCanceledZH       = "已取消导出，未写入任何文件"
	writingFormatEN        = "Writing %s configuration (cannot be canceled)..."
	writingFormatZH        = "正在写入 %s 配置（此操作无法取消）…"
	doneFormatEN           = "✓ %s configured with %d model(s)"
	doneFormatZH           = "✓ 已为 %s 配置 %d 个模型"
	providerPrefixEN       = "Provider: "
	providerPrefixZH       = "服务商："
	protocolPrefixEN       = "Protocol: "
	protocolPrefixZH       = "协议："
	baseURLPrefixEN        = "Base URL: "
	baseURLPrefixZH        = "接口地址："
	configPrefixEN         = "Config: "
	configPrefixZH         = "配置文件："
	backupPrefixEN         = "Backup: "
	backupPrefixZH         = "备份："
	dshProfileMissingEN    = "DSH profile not found under ~/.dsh/profiles; run DSH once, then retry"
	dshProfileMissingZH    = "未在 ~/.dsh/profiles 下找到 DSH 配置，请先运行一次 DSH 再重试"
	qoderSettingsMissingEN = "Qoder settings not found under ~/.qoder or ~/.qoder-cn; launch Qoder once, then retry"
	qoderSettingsMissingZH = "未在 ~/.qoder 或 ~/.qoder-cn 下找到 Qoder 配置，请先启动 Qoder 再重试"
)
