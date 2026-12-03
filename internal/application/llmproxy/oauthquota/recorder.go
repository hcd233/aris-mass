package oauthquota

import (
	"context"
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
// 同一订阅账号的同一窗口在本 Pod 上每 QuotaObserveInterval 最多写一次库；额度分级
// （健康 / 偏低 / 用尽）变化时不受节流限制立即写，到了用尽状态也不会每个请求都写。
// 写库异步进行、脱离请求生命周期，失败只记日志（定时探测兜底）。
type Recorder struct {
	store WindowMerger
	mu    sync.Mutex
	last  map[windowKey]recordMark
}

type windowKey struct {
	endpointID uint
	key        string
}

// recordMark 某个窗口最近一次被放行写库的时间与额度分级。
type recordMark struct {
	at   time.Time
	tier int
}

// NewRecorder 构造被动额度落库器。
func NewRecorder(store WindowMerger) *Recorder {
	return &Recorder{store: store, last: make(map[windowKey]recordMark)}
}

// Record 节流判定通过后异步合并写库。
func (r *Recorder) Record(ctx context.Context, endpointID uint, windows []vo.QuotaWindow, observedAt time.Time) {
	admitted := r.admit(endpointID, windows, observedAt)
	if len(admitted) == 0 {
		return
	}
	writeCtx, cancel := context.WithTimeout(util.CopyContextValues(ctx), constant.QuotaObserveWriteTimeout)
	go func() {
		defer cancel()
		if err := r.store.MergeQuotaWindows(writeCtx, endpointID, admitted, observedAt); err != nil {
			fields := append([]zap.Field{zap.Uint("endpointID", endpointID)}, logger.ErrorFields(err)...)
			logger.WithCtx(writeCtx).Warn("[OAuthQuota] Merge observed quota windows failed", fields...)
		}
	}()
}

func (r *Recorder) admit(endpointID uint, windows []vo.QuotaWindow, at time.Time) []vo.QuotaWindow {
	r.mu.Lock()
	defer r.mu.Unlock()
	admitted := make([]vo.QuotaWindow, 0, len(windows))
	for _, w := range windows {
		key := windowKey{endpointID: endpointID, key: w.Key}
		tier := quotaTierOf(w.UsedPercent)
		if mark, ok := r.last[key]; ok {
			if at.Before(mark.at) || (mark.tier == tier && at.Sub(mark.at) < constant.QuotaObserveInterval) {
				continue
			}
		}
		r.last[key] = recordMark{at: at, tier: tier}
		admitted = append(admitted, w)
	}
	return admitted
}

// quotaTierOf 分级阈值与调度一致：0 健康、1 偏低、2 用尽。
func quotaTierOf(used float64) int {
	switch {
	case used >= constant.SubscriptionQuotaSpentPercent:
		return 2
	case used >= constant.SubscriptionQuotaLowPercent:
		return 1
	default:
		return 0
	}
}
