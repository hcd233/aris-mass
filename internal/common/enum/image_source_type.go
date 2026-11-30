// Package enum provides common enums for the application.
package enum

// ImageSourceType Anthropic 图片来源类型
type ImageSourceType = string

const (
	// ImageSourceTypeBase64 base64 编码图片
	ImageSourceTypeBase64 ImageSourceType = "base64"

	// ImageSourceTypeURL URL 引用图片
	ImageSourceTypeURL ImageSourceType = "url"
)

// JSONSchemaObjectType JSON Schema object 类型字面量
const JSONSchemaObjectType = "object"
