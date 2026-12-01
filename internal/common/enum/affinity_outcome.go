package enum

// AffinityOutcome 一次请求的端点亲和判定结果（写入 llm.route.attempt 日志）
type AffinityOutcome = string

const (
	AffinityOutcomeStick      AffinityOutcome = "stick"       // 亲和命中并置顶：工具回合内，或上次缓存仍值得保留
	AffinityOutcomeCold       AffinityOutcome = "cold"        // 亲和命中但缓存已无保留价值，按调度顺序
	AffinityOutcomeYieldSpent AffinityOutcome = "yield_spent" // 亲和端点额度已用尽，让出
	AffinityOutcomeYieldSunk  AffinityOutcome = "yield_sunk"  // 亲和端点刚被上游限流沉底，让出
	AffinityOutcomeMiss       AffinityOutcome = "miss"        // 有亲和键，但无记录或记录端点不在候选内
	AffinityOutcomeNone       AffinityOutcome = "none"        // 请求没有亲和键
)
