// Package enum provides common enums for the application.
package enum

// ToolChoice 工具选择模式
type ToolChoice = string

const (

	// ToolChoiceNone 模型不会调用任何工具，而是生成消息
	ToolChoiceNone ToolChoice = "none"

	// ToolChoiceAuto 模型可以在生成消息和调用一个或多个工具之间选择
	ToolChoiceAuto ToolChoice = "auto"

	// ToolChoiceRequired 模型必须调用一个或多个工具
	ToolChoiceRequired ToolChoice = "required"
)
