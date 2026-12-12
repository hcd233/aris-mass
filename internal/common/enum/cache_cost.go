package enum

// CacheCostStatus 缓存费用快照的可信度
type CacheCostStatus string

const (
	// CacheCostStatusComparable 用量与价格完整，可参与净节省统计
	CacheCostStatusComparable CacheCostStatus = "comparable"
	// CacheCostStatusReference 使用通用写入价或时长未知，仅供参考
	CacheCostStatusReference CacheCostStatus = "reference"
	// CacheCostStatusIncomplete 用量分档冲突，仅保留可用的非负统计
	CacheCostStatusIncomplete CacheCostStatus = "incomplete"
)
