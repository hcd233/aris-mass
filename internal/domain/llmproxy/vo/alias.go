// Package vo llmproxy 域值对象
package vo

// EndpointAlias 模型端点别名值对象
//
// 表示客户端请求中暴露的模型名（与上游实际模型名区分），
// 是 Endpoint 聚合的业务标识。
type EndpointAlias string

// String 返回字符串形态
func (a EndpointAlias) String() string { return string(a) }

// IsEmpty 判断别名是否为空
func (a EndpointAlias) IsEmpty() bool { return string(a) == "" }
