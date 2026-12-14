// Package command APIKey 域命令处理器
package command

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/apikey/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	"github.com/hcd233/aris-mass/internal/domain/apikey/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/apikey/service"
	"github.com/hcd233/aris-mass/internal/domain/apikey/vo"
	"github.com/hcd233/aris-mass/internal/lock"
	"github.com/hcd233/aris-mass/internal/logger"
)

// UserExistenceChecker 用户存在性校验器（跨域适配接口，避免 apikey 域强依赖 identity 域）
//
// 返回 (true, nil) 表示用户存在；(false, nil) 表示用户不存在；(_, err) 表示查询失败。
type UserExistenceChecker interface {
	Exists(ctx context.Context, userID uint) (bool, error)
}

type issueAPIKeyHandler struct {
	repo         apikey.APIKeyRepository
	generator    service.APIKeyGenerator
	userExistsCh UserExistenceChecker
	locker       lock.Locker
}

// NewIssueAPIKeyHandler 构造签发命令处理器
//
//   - userExistsCh：用户存在性校验器，若为 nil 则跳过前置存在性校验（用于测试场景）
//   - locker：按用户串行化配额检查与写入的分布式锁（可为 nil，退化无锁）
func NewIssueAPIKeyHandler(repo apikey.APIKeyRepository, generator service.APIKeyGenerator, userExistsCh UserExistenceChecker, locker lock.Locker) port.IssueAPIKeyHandler {
	return &issueAPIKeyHandler{repo: repo, generator: generator, userExistsCh: userExistsCh, locker: locker}
}

func (h *issueAPIKeyHandler) acquireQuotaLock(ctx context.Context, userID uint) (func(), error) {
	if h.locker == nil {
		return func() {}, nil
	}
	log := logger.WithCtx(ctx)
	key := fmt.Sprintf(constant.APIKeyIssueLockKeyTemplate, userID)
	value := strconv.FormatInt(time.Now().UnixNano(), constant.DecimalBase10)
	locked, err := h.locker.Lock(ctx, key, value, constant.APIKeyIssueLockTTL)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "acquire api key issue lock")
	}
	if !locked {
		return nil, ierr.New(ierr.ErrResourceLocked, "api key issue in progress, please retry")
	}
	return func() {
		if unlockErr := h.locker.Unlock(context.WithoutCancel(ctx), key, value); unlockErr != nil {
			log.Warn("[APIKeyCommand] Unlock api key issue lock failed",
				zap.Uint("userID", userID), zap.Error(unlockErr))
		}
	}, nil
}

// Handle 执行签发命令
//
// 流程：生成 Secret → 统计已有数量 → 聚合根 IssueProxyAPIKey 校验配额并记录事件 → 仓储 Save 回填 ID
func (h *issueAPIKeyHandler) Handle(ctx context.Context, cmd port.IssueAPIKeyCommand) (*port.IssueAPIKeyResult, error) {
	log := logger.WithCtx(ctx)

	// 前置：校验用户存在（与原 service.CreateAPIKey 行为对齐）
	if h.userExistsCh != nil {
		exists, err := h.userExistsCh.Exists(ctx, cmd.UserID)
		if err != nil {
			log.Error("[APIKeyCommand] Check user existence failed", zap.Error(err), zap.Uint("userID", cmd.UserID))
			return nil, err
		}
		if !exists {
			log.Warn("[APIKeyCommand] User not found when issuing api key", zap.Uint("userID", cmd.UserID))
			return nil, ierr.New(ierr.ErrDataNotExists, "user not found")
		}
	}

	unlock, lockErr := h.acquireQuotaLock(ctx, cmd.UserID)
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()

	existing, err := h.repo.CountByUser(ctx, cmd.UserID)
	if err != nil {
		log.Error("[APIKeyCommand] Count api keys failed", zap.Error(err), zap.Uint("userID", cmd.UserID))
		return nil, err
	}

	secret, err := h.generator.Generate()
	if err != nil {
		log.Error("[APIKeyCommand] Generate secret failed", zap.Error(err))
		return nil, err
	}

	key, err := aggregate.IssueProxyAPIKey(
		cmd.UserID,
		vo.APIKeyName(cmd.Name),
		secret,
		vo.DefaultAPIKeyQuota(),
		existing,
		time.Now(),
	)
	if err != nil {
		log.Warn("[APIKeyCommand] Issue aggregate failed", zap.Error(err),
			zap.Uint("userID", cmd.UserID), zap.String("name", cmd.Name))
		return nil, err
	}

	if err := h.repo.Save(ctx, key); err != nil {
		log.Error("[APIKeyCommand] Save api key failed", zap.Error(err))
		return nil, err
	}

	masked := key.Secret().Masked()
	log.Info("[APIKeyCommand] API key issued",
		zap.Uint("keyID", key.AggregateID()),
		zap.Uint("userID", key.UserID()),
		zap.String("name", key.Name().String()),
		zap.String("masked", masked))

	return &port.IssueAPIKeyResult{
		KeyID:     key.AggregateID(),
		Name:      key.Name().String(),
		Secret:    key.Secret().Raw(),
		CreatedAt: key.CreatedAt(),
	}, nil
}
