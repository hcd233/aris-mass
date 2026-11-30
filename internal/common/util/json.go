package util

import "github.com/bytedance/sonic"

// sortedJSONAPI 与 sonic.ConfigDefault 唯一区别是 SortMapKeys=true。
var sortedJSONAPI = sonic.Config{SortMapKeys: true}.Froze()

// MarshalSortedJSON 以 map key 排序的方式序列化，保证同一对象多次输出字节一致。
//
// 上游 prompt cache 依赖请求前缀（tools / system / 历史消息）跨轮次字节一致；
// JSONSchemaProperty.Properties 等 map 字段若按 Go map 随机顺序输出会让缓存全部 miss。
//
// 注意：sonic 的 SortMapKeys 不会穿透类型自定义的 MarshalJSON——
// 自定义 MarshalJSON 内部若直接调用 sonic.Marshal，其中的 map 依然无序。
// 因此上游请求链路上的 union 类型 MarshalJSON 也必须改用本函数。
//
// WARNING: SortMapKeys 有性能开销，仅用于上游请求出口，请勿全局替换 sonic.Marshal。
func MarshalSortedJSON(v any) ([]byte, error) {
	return sortedJSONAPI.Marshal(v)
}
