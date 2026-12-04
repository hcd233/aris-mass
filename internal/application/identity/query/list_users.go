// Package query Identity 域查询处理器
package query

import (
	"context"

	"github.com/samber/lo"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/identity/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/identity"
	"github.com/hcd233/aris-mass/internal/domain/identity/aggregate"
	"github.com/hcd233/aris-mass/internal/logger"
)

var validSortFields = map[string]bool{
	constant.FieldID:         true,
	constant.FieldName:       true,
	constant.FieldEmail:      true,
	constant.FieldPermission: true,
	constant.FieldCreatedAt:  true,
	constant.FieldLastLogin:  true,
}

type listUsersHandler struct {
	repo identity.UserRepository
}

// NewListUsersHandler 构造
func NewListUsersHandler(repo identity.UserRepository) port.ListUsersHandler {
	return &listUsersHandler{repo: repo}
}

// Handle 执行用户列表查询（管理员视图）
func (h *listUsersHandler) Handle(ctx context.Context, q port.ListUsersQuery) ([]*port.UserView, *model.PageInfo, error) {
	if q.SortField != "" && !validSortFields[q.SortField] {
		logger.WithCtx(ctx).Warn("[UserQuery] Invalid sort field", zap.String("sortField", q.SortField))
		return nil, nil, ierr.New(ierr.ErrValidation, "invalid sort field: "+q.SortField)
	}

	users, pageInfo, err := h.repo.ListUsers(ctx, q.CommonParam, q.Permission)
	if err != nil {
		return nil, nil, err
	}
	views := lo.Map(users, func(u *aggregate.User, _ int) *port.UserView {
		return &port.UserView{
			ID:         u.AggregateID(),
			Name:       u.Name().String(),
			Email:      u.Email().String(),
			Avatar:     u.Avatar().String(),
			Permission: u.Permission(),
			CreatedAt:  u.CreatedAt(),
			LastLogin:  u.LastLogin(),
		}
	})
	return views, pageInfo, nil
}
