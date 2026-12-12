package enum

// CacheLongTier 标识「长档」缓存写入的时长档位
type CacheLongTier int

const (
	// CacheLongTier1h Anthropic 1 小时档
	CacheLongTier1h CacheLongTier = iota
	// CacheLongTier12h Responses 12 小时档
	CacheLongTier12h
)
