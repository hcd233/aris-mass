// Package enum provides common enums for the application.
package enum

// AudioFormat 音频输出格式
type AudioFormat = string

const (

	// AudioFormatWav WAV格式
	AudioFormatWav AudioFormat = "wav"

	// AudioFormatAac AAC格式
	AudioFormatAac AudioFormat = "aac"

	// AudioFormatMp3 MP3格式
	AudioFormatMp3 AudioFormat = "mp3"

	// AudioFormatFlac FLAC格式
	AudioFormatFlac AudioFormat = "flac"

	// AudioFormatOpus OPUS格式
	AudioFormatOpus AudioFormat = "opus"

	// AudioFormatPcm16 PCM16格式
	AudioFormatPcm16 AudioFormat = "pcm16"
)
