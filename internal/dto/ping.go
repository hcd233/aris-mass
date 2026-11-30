package dto

// PingRsp 健康检查响应
type PingRsp struct {
	CommonRsp
	Status string `json:"status,omitempty" doc:"Status of the ping response"`
}
