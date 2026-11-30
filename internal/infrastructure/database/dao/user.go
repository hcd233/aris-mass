package dao

import (
	"github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

// UserDAO 用户DAO
type UserDAO struct {
	baseDAO[model.User]
}
