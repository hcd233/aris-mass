package command

import (
	"context"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/apikey/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	"github.com/hcd233/aris-mass/internal/logger"
)

type revokeAPIKeyHandler struct {
	repo                apikey.APIKeyRepository
	invalidateAuthCache func(ctx context.Context, secret string)
}

// NewRevokeAPIKeyHandler 构造吊销命令处理器
//
//   - invalidateAuthCache：吊销成功后清理 Redis API Key 鉴权缓存（可为 nil）
func NewRevokeAPIKeyHandler(repo apikey.APIKeyRepository, invalidateAuthCache func(ctx context.Context, secret string)) port.RevokeAPIKeyHandler {
	return &revokeAPIKeyHandler{repo: repo, invalidateAuthCache: invalidateAuthCache}
}

// Handle 执行吊销
//
// 规则：
//
//   - Key 不存在 → ErrDataNotExists
//
//   - 非 admin 且非严格所有者（UserID != RequesterID 或 UserID==0）→ ErrNoPermission
//     （UserID==0 的 legacy Key 仅允许 admin 操作）
//
//   - 通过校验 → Delete
func (h *revokeAPIKeyHandler) Handle(ctx context.Context, cmd port.RevokeAPIKeyCommand) error {
	log := logger.WithCtx(ctx)

	key, err := h.repo.FindByID(ctx, cmd.KeyID)
	if err != nil {
		log.Error("[APIKeyCommand] FindByID failed", zap.Error(err), zap.Uint("keyID", cmd.KeyID))
		return err
	}
	if key == nil {
		log.Warn("[APIKeyCommand] API key not found", zap.Uint("keyID", cmd.KeyID))
		return ierr.New(ierr.ErrDataNotExists, "api key not found")
	}

	if cmd.RequesterPermission != enum.PermissionAdmin && !key.IsOwnedBy(cmd.RequesterID) {
		log.Warn("[APIKeyCommand] No permission to revoke api key",
			zap.Uint("keyID", cmd.KeyID),
			zap.Uint("keyOwnerID", key.UserID()),
			zap.Uint("requesterID", cmd.RequesterID))
		return ierr.New(ierr.ErrNoPermission, "no permission to revoke api key")
	}

	if err := h.repo.Delete(ctx, cmd.KeyID); err != nil {
		log.Error("[APIKeyCommand] Delete api key failed", zap.Error(err), zap.Uint("keyID", cmd.KeyID))
		return err
	}
	if h.invalidateAuthCache != nil {
		h.invalidateAuthCache(ctx, key.Secret().Raw())
	}

	masked := key.Secret().Masked()
	log.Info("[APIKeyCommand] API key revoked",
		zap.Uint("keyID", cmd.KeyID),
		zap.Uint("requesterID", cmd.RequesterID),
		zap.String("keyName", key.Name().String()),
		zap.String("masked", masked))
	return nil
}
