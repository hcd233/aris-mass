package api

import (
	"time"
)

const (
	clientModelsListMaxBodyBytes = 1 << 20
	arisClientHTTPTimeout        = 5 * time.Second
	agentPollTimeout             = 25 * time.Second
	agentMaxResponseBytes        = 1 << 20
	agentDeviceHeader            = "X-Aris-Device"
	agentDeviceBytes             = 32
	agentURLSuffixes             = "?#"
	agentIPv4Loopback            = "127.0.0.1"

	// 请求动作名，拼进「create/send <action> request」「<action> rejected」错误文案
	actionHealthCheck = "health check"
	actionListModels  = "list models"
	actionCheckAPIKey = "API key check"
)

const (
	unsetTimeout       = 0
	unavailableLatency = 0
	pathSeparator      = "/"
	emptyField         = ""
	minIntervalSeconds = 1
	firstAckSeq        = 1
	firstByteIndex     = 0
	singleTraceHeader  = 1
	traceIDLength      = 36
	traceIDVersion     = 4
	overflowProbeBytes = 1

	invalidAgentOriginEN = "agent requires https or loopback http"
	invalidAgentOriginZH = "Agent 需要 HTTPS 地址或本机回环 HTTP 地址"
	invalidAgentKeyEN    = "invalid agent api key"
	invalidAgentKeyZH    = "Agent 的 API 密钥无效"
	agentFailureEN       = "Agent request failed"
	agentFailureZH       = "Agent 请求失败"
	agentRejectedEN      = "agent request rejected with status %d"
	agentRejectedZH      = "Agent 请求被拒绝，HTTP 状态码 %d"

	healthCheckZH   = "健康检查"
	listModelsZH    = "获取模型列表"
	checkKeyZH      = "API 密钥校验"
	createRequestEN = "create %s request"
	createRequestZH = "无法创建%s请求，请检查服务器地址"
	sendRequestEN   = "send %s request"
	sendRequestZH   = "无法发送%s请求，请检查网络和服务器地址"
	rejectedEN      = "%s rejected with status %d"
	rejectedZH      = "%s请求被拒绝，HTTP 状态码 %d"
	listRejectedEN  = "model list request rejected"
	listRejectedZH  = "获取模型列表请求被拒绝"
	readModelsEN    = "failed to read the model list response"
	readModelsZH    = "读取模型列表响应失败"
	decodeModelsEN  = "invalid model list response"
	decodeModelsZH  = "模型列表响应格式无效"
)
