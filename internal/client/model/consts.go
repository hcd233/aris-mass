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
	labelKeepEach     = "Keep each connection"
	unknownSize       = "—"
	stepModels        = "01 Models"
	stepHarness       = "02 Harness"
	stepProtocol      = "03 Protocol"
	modelsDoneFormat  = "✓ %d models"
	stepProvider      = "Provider"
	stepReview        = "! Review"
	stepSeparator     = "  ──  "
	brandTitle        = "◆ aris"
	exportTitle       = "  model export"
	reviewPrompt      = "Apply changes? [y/N]"
	reviewKeys        = "y apply · enter/esc back"
	scrollFormat      = " · ↑↓ %d/%d"
	ruleGlyph         = "─"
	ellipsis          = "…"
	caret             = "▏"
	filterPlaceholder = "Filter models"
	selectedFormat    = "%d selected"
	filterPrefix      = "/ "
	modelsHelp        = "↑↓ move · space toggle · / filter · enter next · esc back"
	compactHelp       = "↑↓  space  /  enter  esc"
	filterHelp        = "enter finish · esc stop filter"
	emptyMatches      = "No matching models"
	emptyHelp         = "Esc to clear filter"
	columnFormat      = "%10s"
	columnModel       = "MODEL"
	columnContext     = "CONTEXT"
	columnOutput      = "OUTPUT"
	listSeparator     = ", "
	actionNext        = "next"
	actionExport      = "export"
	harnessPrompt     = "Choose a harness"
	selectKeys        = "↑↓ move · esc back · enter "
	providerPrompt    = "Select provider · "
	choiceHint        = "Only the selected connection will be updated"
	providerKeys      = "↑↓ move · esc back · enter select"
	currentMark       = "  [Current]"
	defaultMark       = "  [Default]"
	protocolPrompt    = "Choose an API protocol"
	newProviderLabel  = "new provider"
	actionReview      = "review"
	affectedFormat    = "Also affected: %d"
	removedFormat     = "Remove %d unselected:"
	modelsRequired    = "Select at least one model"
	missingConnection = "No writable connection"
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

	clientModelExportNeedInitMessage       = "Not initialized. Run `aris init` first."
	clientModelExportFetchingMessage       = "Fetching models from server..."
	clientModelExportEmptyModelsMessage    = "No enabled models found on the server."
	clientModelExportWritingFormat         = "Writing %s configuration (cannot be canceled)..."
	clientModelExportDoneFormat            = "✓ %s configured with %d model(s)"
	clientModelExportConfigPathPrefix      = "Config: "
	clientModelExportDSHProfileMissing     = "DSH profile not found under ~/.dsh/profiles; run DSH once, then retry"
	clientModelQoderSettingsMissingMessage = "Qoder settings not found under ~/.qoder or ~/.qoder-cn; launch Qoder once, then retry"
)
