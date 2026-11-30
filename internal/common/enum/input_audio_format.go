// Package enum provides common enums for the application.
package enum

// InputAudioFormat 音频输入格式
type InputAudioFormat = string

const (

	// InputAudioFormatWav WAV格式
	InputAudioFormatWav InputAudioFormat = "wav"

	// InputAudioFormatMp3 MP3格式
	InputAudioFormatMp3 InputAudioFormat = "mp3"
)
