package enum

// CacheSavingsGroup 缓存净节省的分组维度
type CacheSavingsGroup string

const (
	// CacheSavingsGroupModel 按业务模型 ID 分组
	CacheSavingsGroupModel CacheSavingsGroup = "model"
	// CacheSavingsGroupEndpoint 按端点名称快照分组（同名合并，改名分开）
	CacheSavingsGroupEndpoint CacheSavingsGroup = "endpoint"
)

// Valid 是否为受支持的分组维度
func (g CacheSavingsGroup) Valid() bool {
	return g == CacheSavingsGroupModel || g == CacheSavingsGroupEndpoint
}
