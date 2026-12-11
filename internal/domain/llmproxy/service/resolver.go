package service

import (
	"cmp"
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// Candidate 端点解析候选：一次 alias 解析中可用的 (Endpoint, Model) 组合。
type Candidate struct {
	Endpoint *aggregate.Endpoint
	Model    *aggregate.Model
	// Sched 订阅候选的调度快照（额度、沉底、在途）；api_key 候选为零值
	Sched CandidateSched
}

// AffinityRecord 亲和映射记录：上次成功回答该对话的端点，以及那次调用的缓存价值（token）。
type AffinityRecord struct {
	EndpointID uint
	Worth      int
}

// EndpointAffinity 端点亲和映射（实现在 infrastructure/cache，读写失败均 fail-open）。
type EndpointAffinity interface {
	// Get 读取亲和记录；未命中或读失败返回 false。
	Get(ctx context.Context, userID uint, alias, key string) (AffinityRecord, bool)
	// Put 写入/刷新亲和记录，ttl 即该对话缓存的变冷时间；失败仅告警。
	Put(ctx context.Context, userID uint, alias, key string, rec AffinityRecord, ttl time.Duration)
}

// AffinityHint 一次请求的亲和输入。
type AffinityHint struct {
	// Key 亲和键；空串表示不参与亲和
	Key string
	// WithinTurn 本次请求是 agent 回传工具结果（同一轮内），此时总是粘住上次的端点
	WithinTurn bool
}

// EndpointResolver 模型端点解析领域服务
//
// 按 alias 查询 model 表 → 过滤可用 endpoint → 按调度优先级有序返回候选。
type EndpointResolver interface {
	ResolveCandidates(ctx context.Context, userID uint, alias vo.EndpointAlias, matcher func(*aggregate.Endpoint) bool) ([]Candidate, error)
	// ResolveCandidatesWithAffinity 在 ResolveCandidates 基础上按亲和判定把上次的端点提到最前，
	// 并返回判定结果。hint.Key 为空串或 affinity 为 nil 时等价 ResolveCandidates。
	ResolveCandidatesWithAffinity(ctx context.Context, userID uint, alias vo.EndpointAlias, hint AffinityHint, matcher func(*aggregate.Endpoint) bool) ([]Candidate, enum.AffinityOutcome, error)
}

type endpointResolver struct {
	endpointRepo llmproxy.EndpointRepository
	modelRepo    llmproxy.ModelRepository
	// sharedPoolFallback 用户租户未命中 alias 时回退查共享池（多租户化过渡开关）
	sharedPoolFallback bool
	affinity           EndpointAffinity // 可为 nil（无亲和）
	signals            SchedulingSignals
}

// NewEndpointResolver 构造领域服务
//
// sharedPoolFallback 由装配层从配置（gateway.shared_pool_fallback）注入，
// domain 层不直接依赖 config。
func NewEndpointResolver(
	endpointRepo llmproxy.EndpointRepository,
	modelRepo llmproxy.ModelRepository,
	sharedPoolFallback bool,
	affinity EndpointAffinity,
	signals SchedulingSignals,
) EndpointResolver {
	return &endpointResolver{
		endpointRepo:       endpointRepo,
		modelRepo:          modelRepo,
		sharedPoolFallback: sharedPoolFallback,
		affinity:           affinity,
		signals:            signals,
	}
}

// ResolveCandidatesWithAffinity 在 ResolveCandidates 基础上按亲和判定置顶上次的端点。
//
// 置顶条件：记录端点仍在候选内、未用尽、未沉底，且本次是工具回合内（WithinTurn）
// 或上次调用的缓存价值不低于 AffinityWorthMinTokens。记录端点不在候选
// （被禁用/被 matcher 过滤/已删除）时忽略亲和按序返回；读失败 fail-open。
func (r *endpointResolver) ResolveCandidatesWithAffinity(ctx context.Context, userID uint, alias vo.EndpointAlias, hint AffinityHint, matcher func(*aggregate.Endpoint) bool) ([]Candidate, enum.AffinityOutcome, error) {
	cands, err := r.ResolveCandidates(ctx, userID, alias, matcher)
	if err != nil {
		return nil, enum.AffinityOutcomeNone, err
	}
	if hint.Key == "" || r.affinity == nil {
		return cands, enum.AffinityOutcomeNone, nil
	}
	rec, ok := r.affinity.Get(ctx, userID, alias.String(), hint.Key)
	if !ok {
		return cands, enum.AffinityOutcomeMiss, nil
	}
	i := slices.IndexFunc(cands, func(c Candidate) bool { return c.Endpoint.AggregateID() == rec.EndpointID })
	if i < 0 {
		return cands, enum.AffinityOutcomeMiss, nil
	}
	if r.signals.Health != nil && r.signals.Health.Unavailable(ctx, cands[i].Endpoint.AggregateID(), cands[i].Model.UpstreamModel()) {
		return cands, enum.AffinityOutcomeMiss, nil
	}
	pinned := cands[i]
	switch {
	case pinned.Sched.Spent():
		return cands, enum.AffinityOutcomeYieldSpent, nil
	case pinned.Sched.Sunk():
		return cands, enum.AffinityOutcomeYieldSunk, nil
	case !hint.WithinTurn && rec.Worth < constant.AffinityWorthMinTokens:
		return cands, enum.AffinityOutcomeCold, nil
	}
	return slices.Insert(slices.Delete(cands, i, i+1), 0, pinned), enum.AffinityOutcomeStick, nil
}

// ResolveCandidates 按 alias 解析出全部可用候选，按调度优先级有序返回。
//
//  1. 查 model 表（按 alias，限定用户租户）→ 收集所有 endpointID
//
//  2. 自有租户未命中时无条件回查公开池（visibility=public 的端点），
//     公开模型按各自 owner（model.user_id）加 scope 取端点，不同 admin 的公开模型互不串用
//
//  3. 公开池也未命中且开启共享池回退（gateway.shared_pool_fallback）时，
//     回查共享池（user_id=0 的存量/共享配置），供多租户化过渡期兜底；
//     共享池命中的模型只允许解析到共享池自己的 endpoint，避免借用任意用户的 endpoint
//
//  4. 过滤 enabled 与 matcher（matcher 为 nil 表示不筛选）
//
//  5. priority 升序分档（数字小=优先级高）；同档内按 weight 做 A-Res 加权洗牌
//     （key = rand^(1/weight)，key 大者在前）
//
//  6. 同档内订阅候选按额度、沉底与在途数重排（OrderSubscriptions），api_key 位置不变
//
//  7. 无候选返回 ErrDataNotExists
//
//     - userID：请求用户（多租户隔离）
//     - alias：模型别名
//     - 返回 []Candidate：有序候选（首选在前）
func (r *endpointResolver) ResolveCandidates(ctx context.Context, userID uint, alias vo.EndpointAlias, matcher func(*aggregate.Endpoint) bool) ([]Candidate, error) {
	if alias.IsEmpty() {
		return nil, ierr.New(ierr.ErrValidation, "endpoint alias is empty")
	}
	cands, err := r.collectCandidates(ctx, userID, alias, matcher)
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, ierr.Newf(ierr.ErrDataNotExists, "model %q has no endpoint supporting requested API", alias.String())
	}
	orderByScheduling(cands)
	r.attachSched(ctx, cands)
	OrderSubscriptions(cands)
	r.orderUnavailableLast(ctx, cands)
	return cands, nil
}

// orderUnavailableLast 把有「模型不存在」证据的候选稳定排到末尾。
// 全部候选都有证据时保持原顺序（fail-open），避免证据把流量完全掐断。
func (r *endpointResolver) orderUnavailableLast(ctx context.Context, cands []Candidate) {
	if r.signals.Health == nil {
		return
	}
	available := make([]Candidate, 0, len(cands))
	unavailable := make([]Candidate, 0, len(cands))
	for _, cand := range cands {
		if r.signals.Health.Unavailable(ctx, cand.Endpoint.AggregateID(), cand.Model.UpstreamModel()) {
			unavailable = append(unavailable, cand)
			continue
		}
		available = append(available, cand)
	}
	if len(available) == 0 || len(unavailable) == 0 {
		return
	}
	copy(cands, append(available, unavailable...))
}

// attachSched 为订阅候选填充调度快照：额度来自端点投影，在途来自 Load，沉底来自 Sink（一次批量读取）。
func (r *endpointResolver) attachSched(ctx context.Context, cands []Candidate) {
	now := time.Now()
	var ids []uint
	for i := range cands {
		ep := cands[i].Endpoint
		if !ep.AuthType().IsOAuth() {
			continue
		}
		id := ep.AggregateID()
		ids = append(ids, id)
		cands[i].Sched.Quota = ep.OAuthQuota().ReadingFor(cands[i].Model.UpstreamModel(), now)
		if r.signals.Load != nil {
			cands[i].Sched.InFlight = r.signals.Load.InFlight(id)
			cands[i].Sched.Full = r.signals.Load.Full(id)
		}
	}
	if len(ids) == 0 || r.signals.Sink == nil {
		return
	}
	sunk := r.signals.Sink.SunkAt(ctx, ids)
	for i := range cands {
		if at, ok := sunk[cands[i].Endpoint.AggregateID()]; ok {
			cands[i].Sched.SunkAt = at
		}
	}
}

// collectCandidates 查找并过滤候选：多租户 + 共享池回退 + enabled/matcher 过滤。
func (r *endpointResolver) collectCandidates(ctx context.Context, userID uint, alias vo.EndpointAlias, matcher func(*aggregate.Endpoint) bool) ([]Candidate, error) {
	tenantID := userID
	models, err := r.modelRepo.FindByAlias(ctx, alias, &tenantID)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		// 公开池无条件回退：公开端点本就是给所有用户用的，不受 shared_pool_fallback 控制。
		models, err = r.modelRepo.FindPublicByAlias(ctx, alias)
		if err != nil {
			return nil, err
		}
	}
	if len(models) == 0 && r.sharedPoolFallback {
		sharedPoolID := constant.SharedPoolUserID
		models, err = r.modelRepo.FindByAlias(ctx, alias, &sharedPoolID)
		if err != nil {
			return nil, err
		}
	}
	if len(models) == 0 {
		return nil, ierr.Newf(ierr.ErrDataNotExists, "model %q not found", alias.String())
	}

	cands := make([]Candidate, 0, len(models))
	for _, m := range models {
		if !m.Enabled() {
			continue
		}
		// 逐模型取归属做 scope：公开模型可能来自多个 admin，models[0] 不再代表全部；
		// 同时保留共享池「不得借用任意用户 endpoint」的保护。
		owner := m.UserID()
		ep, findErr := r.endpointRepo.FindByID(ctx, m.EndpointID(), &owner)
		if findErr != nil {
			return nil, findErr
		}
		if ep == nil {
			continue
		}
		// OAuth 订阅端点凭据失效（reauth_required 或缺凭据行）时 fail-closed 剔除：
		// 失效 token 每请求必失败，剔除让 fallback 立即切备选端点（效果同端点被禁用）。
		if ep.AuthType().IsOAuth() && ep.OAuthStatus() != enum.OAuthCredentialStatusActive {
			continue
		}
		if matcher == nil || matcher(ep) {
			cands = append(cands, Candidate{Endpoint: ep, Model: m})
		}
	}
	return cands, nil
}

// orderByScheduling 原地按调度优先级排序：priority 升序分档（数字小=优先级高）；
// 同档内按 weight 做 A-Res 加权洗牌（key = rand^(1/weight)，key 大者在前）。
func orderByScheduling(cands []Candidate) {
	keys := make(map[*aggregate.Model]float64, len(cands))
	for _, c := range cands {
		keys[c.Model] = math.Pow(rand.Float64(), 1/float64(c.Model.Weight())) //nolint:gosec // 调度洗牌无需加密随机
	}
	slices.SortStableFunc(cands, func(a, b Candidate) int {
		return cmp.Or(
			cmp.Compare(a.Model.Priority(), b.Model.Priority()),
			cmp.Compare(keys[b.Model], keys[a.Model]),
		)
	})
}
