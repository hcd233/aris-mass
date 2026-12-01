package oauthquota

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

// WindowMerger 额度窗口的合并写入能力（llmproxy.OAuthCredentialRepository 满足）。
type WindowMerger interface {
	MergeQuotaWindows(ctx context.Context, endpointID uint, windows []vo.QuotaWindow, at time.Time) error
}

// Recorder 响应头被动额度的落库器（实现 service.QuotaRecorder）。
//
// 同一订阅账号在本 Pod 上每 QuotaObserveInterval 最多写一次库；额度分级
// （健康 / 偏低 / 用尽）变化时不受节流限制立即写，到了用尽状态也不会每个请求都写。
// 写库异步进行、脱离请求生命周期，失败只记日志（定时探测兜底）。
type Recorder struct {
	store WindowMerger
	mu    sync.Mutex
	last  map[uint]recordMark
}

// recordMark 某账号最近一次被放行写库的时间与当时的额度分级。
type recordMark struct {
	at   time.Time
	tier int
}

// NewRecorder 构造被动额度落库器。
func NewRecorder(store WindowMerger) *Recorder {
	return &Recorder{store: store, last: make(map[uint]recordMark)}
}

// Record 节流判定通过后异步合并写库。
func (r *Recorder) Record(ctx context.Context, endpointID uint, windows []vo.QuotaWindow) {
	if len(windows) == 0 {
		return
	}
	now := time.Now()
	if !r.admit(endpointID, quotaTierOf(windows), now) {
		return
	}
	writeCtx, cancel := context.WithTimeout(util.CopyContextValues(ctx), constant.QuotaObserveWriteTimeout)
	go func() {
		defer cancel()
		if err := r.store.MergeQuotaWindows(writeCtx, endpointID, windows, now); err != nil {
			fields := append([]zap.Field{zap.Uint("endpointID", endpointID)}, logger.ErrorFields(err)...)
			logger.WithCtx(writeCtx).Warn("[OAuthQuota] Merge observed quota windows failed", fields...)
		}
	}()
}

func (r *Recorder) admit(endpointID uint, tier int, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if mark, ok := r.last[endpointID]; ok && mark.tier == tier && now.Sub(mark.at) < constant.QuotaObserveInterval {
		return false
	}
	r.last[endpointID] = recordMark{at: now, tier: tier}
	return true
}

// quotaTierOf 按最大用量分级：0 健康、1 偏低、2 用尽（阈值与调度一致）。
func quotaTierOf(windows []vo.QuotaWindow) int {
	used := slices.MaxFunc(windows, func(a, b vo.QuotaWindow) int { return cmp.Compare(a.UsedPercent, b.UsedPercent) }).UsedPercent
	switch {
	case used >= constant.SubscriptionQuotaSpentPercent:
		return 2
	case used >= constant.SubscriptionQuotaLowPercent:
		return 1
	default:
		return 0
	}
}
