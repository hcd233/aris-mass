package command

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	"github.com/hcd233/aris-mass/internal/domain/session"
	sessionvo "github.com/hcd233/aris-mass/internal/domain/session/vo"
	"github.com/hcd233/aris-mass/internal/logger"
)

// scoreSessionWriter 将评分和撤销评分限制在相同的归属边界内。
type scoreSessionWriter struct {
	repo       session.SessionRepository
	apiKeyRepo apikey.APIKeyRepository
	cache      port.SessionDetailCache
}

func (w *scoreSessionWriter) checkAccess(ctx context.Context, sessionID, userID uint, permission enum.Permission) error {
	if sessionID == 0 {
		return ierr.New(ierr.ErrValidation, "sessionID must be greater than 0")
	}
	sess, err := w.repo.FindByID(ctx, sessionID)
	if err != nil {
		logger.WithCtx(ctx).Error("[SessionCommand] Find scoring session failed",
			zap.Uint("sessionID", sessionID), zap.Error(err))
		return err
	}
	if sess == nil {
		return ierr.New(ierr.ErrDataNotExists, "session not found")
	}
	if permission == enum.PermissionAdmin {
		return nil
	}
	ids, err := w.apiKeyRepo.LookupIDsByUserID(ctx, userID)
	if err != nil {
		logger.WithCtx(ctx).Error("[SessionCommand] Lookup scoring session owner ids failed",
			zap.Uint("userID", userID), zap.Error(err))
		return err
	}
	if !isOwnedByAny(sess, ids) {
		logger.WithCtx(ctx).Warn("[SessionCommand] Score access denied",
			zap.Uint("sessionID", sessionID), zap.Uint("userID", userID))
		return ierr.New(ierr.ErrDataNotExists, "session not found")
	}
	return nil
}

func (w *scoreSessionWriter) invalidateMeta(ctx context.Context, sessionID uint) {
	if err := w.cache.DeleteSessionMeta(ctx, sessionID); err != nil {
		logger.WithCtx(ctx).Warn("[SessionCommand] Score metadata cache delete failed",
			zap.Uint("sessionID", sessionID), zap.Error(err))
	}
}

type scoreSessionHandler struct{ scoreSessionWriter }

// NewScoreSessionHandler 构造评分命令处理器。
func NewScoreSessionHandler(
	repo session.SessionRepository,
	apiKeyRepo apikey.APIKeyRepository,
	cache port.SessionDetailCache,
) port.ScoreSessionHandler {
	return &scoreSessionHandler{
		scoreSessionWriter: scoreSessionWriter{repo: repo, apiKeyRepo: apiKeyRepo, cache: cache},
	}
}

func (h *scoreSessionHandler) Handle(ctx context.Context, cmd port.ScoreSessionCommand) (*time.Time, error) {
	if err := h.checkAccess(ctx, cmd.SessionID, cmd.RequesterID, cmd.RequesterPermission); err != nil {
		return nil, err
	}
	sv, err := sessionvo.NewSessionScore(cmd.Score, time.Now())
	if err != nil {
		return nil, err
	}
	if err := h.repo.UpdateScore(ctx, cmd.SessionID, sv); err != nil {
		logger.WithCtx(ctx).Error("[SessionCommand] UpdateScore failed",
			zap.Uint("sessionID", cmd.SessionID), zap.Error(err))
		return nil, err
	}
	h.invalidateMeta(ctx, cmd.SessionID)
	return sv.At(), nil
}

type deleteScoreSessionHandler struct{ scoreSessionWriter }

// NewDeleteScoreSessionHandler 构造撤销评分命令处理器。
func NewDeleteScoreSessionHandler(
	repo session.SessionRepository,
	apiKeyRepo apikey.APIKeyRepository,
	cache port.SessionDetailCache,
) port.DeleteScoreSessionHandler {
	return &deleteScoreSessionHandler{
		scoreSessionWriter: scoreSessionWriter{repo: repo, apiKeyRepo: apiKeyRepo, cache: cache},
	}
}

func (h *deleteScoreSessionHandler) Handle(ctx context.Context, cmd port.DeleteScoreSessionCommand) error {
	if err := h.checkAccess(ctx, cmd.SessionID, cmd.RequesterID, cmd.RequesterPermission); err != nil {
		return err
	}
	if err := h.repo.DeleteScore(ctx, cmd.SessionID); err != nil {
		logger.WithCtx(ctx).Error("[SessionCommand] DeleteScore failed",
			zap.Uint("sessionID", cmd.SessionID), zap.Error(err))
		return err
	}
	h.invalidateMeta(ctx, cmd.SessionID)
	return nil
}
