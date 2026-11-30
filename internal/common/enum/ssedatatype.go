package enum

// SSEDataType SSE数据类型
type SSEDataType string

const (
	// SSEDataTypeError 错误数据
	SSEDataTypeError = "error"

	// SSEDataTypeHeartBeat 心跳数据
	SSEDataTypeHeartBeat = "heartbeat"
)
