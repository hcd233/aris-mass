// Package enum provides common enums for the application.
package enum

// ImageDetail 图片细节级别
type ImageDetail = string

const (

	// ImageDetailAuto 自动选择细节级别
	ImageDetailAuto ImageDetail = "auto"

	// ImageDetailLow 低细节级别
	ImageDetailLow ImageDetail = "low"

	// ImageDetailHigh 高细节级别
	ImageDetailHigh ImageDetail = "high"
)
