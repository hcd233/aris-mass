package enum

// RoutingAction 是请求失败后实际执行的后续动作。
type RoutingAction string

const (
	RoutingActionRetry    RoutingAction = "retry"
	RoutingActionFallback RoutingAction = "fallback"
)

// RoutingFailure 是可写入审计的失败分类。
type RoutingFailure string

const (
	RoutingFailureHTTP       RoutingFailure = "http_error"
	RoutingFailureConnection RoutingFailure = "connection_error"
	RoutingFailureCircuit    RoutingFailure = "circuit_open"
	RoutingFailureBusy       RoutingFailure = "endpoint_busy"
	RoutingFailureOAuth      RoutingFailure = "oauth_credential"
	RoutingFailureOther      RoutingFailure = "other"
)
