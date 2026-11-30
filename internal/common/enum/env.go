// Package enum provides common enums for the application.
package enum

// Env 环境类型
type Env = string

const (

	// EnvProduction 生产环境
	EnvProduction Env = "production"

	// EnvDevelopment 开发环境
	EnvDevelopment Env = "development"
)
