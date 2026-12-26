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
	invalidateAuthCache func(context.Context, string)
	blockAccess         func(context.Context, uint, uint, string) error
}

// NewRevokeAPIKeyHandler 构造吊销命令处理器
//
//   - invalidateAuthCache：吊销成功后清理 Redis API Key 鉴权缓存（可为 nil）
//   - blockAccess：删除前阻止在途设备写入及旧身份回填，写入失败时保留数据库记录供重试
func NewRevokeAPIKeyHandler(
	repo apikey.APIKeyRepository,
	invalidateAuthCache func(context.Context, string),
	blockAccess func(context.Context, uint, uint, string) error,
) port.RevokeAPIKeyHandler {
	return &revokeAPIKeyHandler{repo: repo, invalidateAuthCache: invalidateAuthCache, blockAccess: blockAccess}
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

	// 若删除失败，由短期标记自行到期，避免误清并发吊销的保护。
	if h.blockAccess != nil {
		if err := h.blockAccess(ctx, key.UserID(), cmd.KeyID, key.Secret().Raw()); err != nil {
			return ierr.Wrap(ierr.ErrInternal, err, "block pending api key access")
		}
	}
	if err := h.repo.Delete(ctx, cmd.KeyID); err != nil {
		log.Error("[APIKeyCommand] Delete api key failed", zap.Error(err), zap.Uint("keyID", cmd.KeyID))
		return err
	}
	if h.invalidateAuthCache != nil {
		h.invalidateAuthCache(context.WithoutCancel(ctx), key.Secret().Raw())
	}

	masked := key.Secret().Masked()
	log.Info("[APIKeyCommand] API key revoked",
		zap.Uint("keyID", cmd.KeyID),
		zap.Uint("requesterID", cmd.RequesterID),
		zap.String("keyName", key.Name().String()),
		zap.String("masked", masked))
	return nil
}
