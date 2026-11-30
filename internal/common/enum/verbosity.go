// Package enum provides common enums for the application.
package enum

// Verbosity 详细程度
type Verbosity = string

const (

	// VerbosityLow 简洁响应
	VerbosityLow Verbosity = "low"

	// VerbosityMedium 中等详细程度
	VerbosityMedium Verbosity = "medium"

	// VerbosityHigh 详细响应
	VerbosityHigh Verbosity = "high"
)
