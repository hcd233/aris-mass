package constant

const (
	RoutePathRoot                      = "/"
	RoutePathHealth                    = "/health"
	RoutePathReady                     = "/ready"
	RoutePathSSEHealth                 = "/ssehealth"
	RoutePathMetrics                   = "/metrics"
	RoutePathFavicon                   = "/favicon.ico"
	RoutePathRobots                    = "/robots.txt"
	RoutePathAppleTouchIcon            = "/apple-touch-icon.png"
	RoutePathAppleTouchIconPrecomposed = "/apple-touch-icon-precomposed.png"
	RoutePathWellKnownSecurity         = "/.well-known/security.txt"
)

const (
	AgentProtocolVersion      = 1
	AgentDeviceHeader         = "X-Aris-Device"
	AgentGroupPath            = "/agent"
	AgentRegisterRoutePath    = "/register"
	AgentReportRoutePath      = "/report"
	AgentPollRoutePath        = "/poll"
	AgentEventRoutePath       = "/event"
	AgentOfflineRoutePath     = "/offline"
	AgentMachineListRoutePath = "/machine/list"
	AgentCatalogRoutePath     = "/catalog"
	AgentTaskRoutePath        = "/task"
	AgentTaskLatestRoutePath  = "/task/latest"
	AgentTaskStreamRoutePath  = "/task/stream"
)
