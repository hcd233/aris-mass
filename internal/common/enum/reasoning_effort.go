// Package enum provides common enums for the application.
package enum

// ReasoningEffort 推理努力级别
type ReasoningEffort = string

const (

	// ReasoningEffortNone 不执行推理
	ReasoningEffortNone ReasoningEffort = "none"

	// ReasoningEffortMinimal 最小推理努力
	ReasoningEffortMinimal ReasoningEffort = "minimal"

	// ReasoningEffortLow 低推理努力
	ReasoningEffortLow ReasoningEffort = "low"

	// ReasoningEffortMedium 中等推理努力
	ReasoningEffortMedium ReasoningEffort = "medium"

	// ReasoningEffortHigh 高推理努力
	ReasoningEffortHigh ReasoningEffort = "high"

	// ReasoningEffortXHigh 极高推理努力
	ReasoningEffortXHigh ReasoningEffort = "xhigh"

	// ReasoningEffortMax 最大推理努力
	ReasoningEffortMax ReasoningEffort = "max"
)

// ReasoningEfforts 全部已知推理强度档位（枚举序即由弱到强的规范输出序）
var ReasoningEfforts = []ReasoningEffort{
	ReasoningEffortNone, ReasoningEffortMinimal, ReasoningEffortLow, ReasoningEffortMedium,
	ReasoningEffortHigh, ReasoningEffortXHigh, ReasoningEffortMax,
}
