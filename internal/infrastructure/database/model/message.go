// Package model defines the database schema for the model.
package model

import "github.com/hcd233/aris-mass/internal/common/vo"

// Message 消息数据库模型
type Message struct {
	BaseModel
	ID       uint               `json:"id" gorm:"column:id;primary_key;auto_increment;comment:消息ID"`
	ModelID  string             `json:"model_id" gorm:"column:model_id;not null;default:'';comment:业务模型ID(创建默认=alias)"`
	Message  *vo.UnifiedMessage `json:"message" gorm:"column:message;not null;comment:消息;serializer:json"`
	CheckSum string             `json:"check_sum" gorm:"column:check_sum;not null;default:'';uniqueIndex:idx_message_checksum,comment:校验和"`
}
