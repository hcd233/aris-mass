// Package enum provides common enums for the application.
package enum

// ModalityType 模态类型（输出类型）
type ModalityType = string

const (

	// ModalityTypeText 文本输出
	ModalityTypeText ModalityType = "text"

	// ModalityTypeAudio 音频输出
	ModalityTypeAudio ModalityType = "audio"
)
