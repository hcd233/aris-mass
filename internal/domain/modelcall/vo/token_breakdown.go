package vo

// TokenBreakdown Token 统计值对象
//
// 覆盖 OpenAI/Anthropic/Response API 三种上游的 token 字段。
// CacheCreation 和 CacheRead 分别记录缓存写入总量和读取量。
type TokenBreakdown struct {
	input            int
	output           int
	cacheCreation    int
	cacheCreation1h  int // Anthropic 1h 档明细
	cacheCreation12h int // Responses 12h 档明细
	cacheRead        int
}

// NewTokenBreakdown 构造 Token 统计值对象
//
//   - cacheCreation：缓存创建总量
//   - cacheCreation1h：1h 档缓存创建（无分档时为 0）
func NewTokenBreakdown(input, output, cacheCreation, cacheCreation1h, cacheRead int) TokenBreakdown {
	return TokenBreakdown{input: input, output: output, cacheCreation: cacheCreation, cacheCreation1h: cacheCreation1h, cacheRead: cacheRead}
}

// WithCacheCreation12h 返回包含 Responses 12h 写入明细的副本。
func (t TokenBreakdown) WithCacheCreation12h(tokens int) TokenBreakdown {
	t.cacheCreation12h = tokens
	return t
}

// Input 返回输入 token 数
func (t TokenBreakdown) Input() int { return t.input }

// Output 返回输出 token 数
func (t TokenBreakdown) Output() int { return t.output }

// CacheCreation 返回所有时长的缓存创建 token 数。
func (t TokenBreakdown) CacheCreation() int { return t.cacheCreation }

// CacheCreation1h 返回 1h 档缓存创建 token 数（无分档时为 0）
func (t TokenBreakdown) CacheCreation1h() int { return t.cacheCreation1h }

// CacheCreation12h 返回 Responses 12h 档写入量。
func (t TokenBreakdown) CacheCreation12h() int { return t.cacheCreation12h }

// CacheRead 返回缓存读取 token 数
func (t TokenBreakdown) CacheRead() int { return t.cacheRead }

// IsZero 判断是否全零（缺失或未初始化）
func (t TokenBreakdown) IsZero() bool {
	return t.input == 0 && t.output == 0 && t.cacheCreation == 0 && t.cacheCreation1h == 0 &&
		t.cacheCreation12h == 0 && t.cacheRead == 0
}
