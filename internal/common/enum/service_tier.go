// Package enum provides common enums for the application.
package enum

// ServiceTier 服务层级
type ServiceTier = string

const (

	// ServiceTierAuto 自动，使用项目设置中配置的服务层级
	ServiceTierAuto ServiceTier = "auto"

	// ServiceTierDefault 默认，使用标准定价和性能
	ServiceTierDefault ServiceTier = "default"

	// ServiceTierFlex 弹性处理
	ServiceTierFlex ServiceTier = "flex"

	// ServiceTierScale 规模处理
	ServiceTierScale ServiceTier = "scale"

	// ServiceTierPriority 优先处理
	ServiceTierPriority ServiceTier = "priority"
)
