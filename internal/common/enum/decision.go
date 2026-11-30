// Package enum provides common enums for the application.
package enum

// DecisionAnswerType Decision API 答案类型
type DecisionAnswerType = string

const (
	// DecisionAnswerTypeRefusal 模型拒答（触发词拦截时代答亦使用该类型）
	DecisionAnswerTypeRefusal DecisionAnswerType = "refusal"
)
