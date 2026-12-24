package constant

const (
	ArisClientRootDirName    = ".aris"
	ArisClientConfigFileName = "config.json"
	ArisClientBinaryFileName = "aris"

	ArisClientSchemeHTTPS = "https"

	// ArisClientCheckPath 客户端校验 API Key 的绝对路径。
	//
	// 与服务端注册路径同源派生（CLI 前缀 + 组内 RoutePath），不得各自硬编码——
	// 路径改名只需改 CLIAPIPrefix 与对应 RoutePath（CR M1）。
	ArisClientCheckPath = CLIAPIPrefix + ArisClientCheckRoutePath

	ClientModelsListPath = ClientModelsAPIPrefix + ClientModelsRoutePath

	ArisClientDevTTYPath = "/dev/tty"

	ArisClientInitNonInteractiveMessage = "aris init requires an interactive terminal"

	ArisClientReachableFormat = "reachable (%s)"
)

const (
	ArisClientAgentRegisterPath = CLIAPIPrefix + AgentGroupPath + AgentRegisterRoutePath
	ArisClientAgentReportPath   = CLIAPIPrefix + AgentGroupPath + AgentReportRoutePath
	ArisClientAgentPollPath     = CLIAPIPrefix + AgentGroupPath + AgentPollRoutePath
	ArisClientAgentEventPath    = CLIAPIPrefix + AgentGroupPath + AgentEventRoutePath
	ArisClientAgentOfflinePath  = CLIAPIPrefix + AgentGroupPath + AgentOfflineRoutePath
)
