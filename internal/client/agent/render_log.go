package agent

import (
	"os"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	plainLogEncoder = newLogEncoder(false)
	colorLogEncoder = newLogEncoder(true)
)

func newLogEncoder(color bool) zapcore.Encoder {
	cfg := zap.NewDevelopmentEncoderConfig()
	cfg.SkipLineEnding = true // 命令行统一写换行并检查输出错误。
	if color {
		cfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}
	return zapcore.NewConsoleEncoder(cfg)
}

// Log 用原始事件时间和事件码回放日志，窄屏也保持每个事件一行。
func (r Renderer) Log(e LogEntry) string {
	if !e.valid() {
		return emptyField
	}
	encoder := plainLogEncoder
	if _, off := os.LookupEnv(noColorEnv); r.Color && !off {
		encoder = colorLogEncoder
	}
	level, err := zapcore.ParseLevel(e.Level)
	if err != nil {
		return emptyField
	}
	buf, err := encoder.EncodeEntry(zapcore.Entry{
		Time: e.Time.Local(), Level: level, LoggerName: logName, Message: e.Event,
	}, e.fields())
	if err != nil {
		return emptyField
	}
	defer buf.Free()
	return buf.String()
}

func (e LogEntry) fields() []zap.Field {
	fields := []zap.Field{}
	if e.PID != pendingPID {
		fields = append(fields, zap.Int(logPID, e.PID))
	}
	if e.Tool != logEmpty {
		fields = append(fields, zap.String(logTool, e.Tool))
	}
	if e.Action != logEmpty {
		fields = append(fields, zap.String(logAction, e.Action))
	}
	if e.Reason != logEmpty {
		fields = append(fields, zap.String(logReason, e.Reason))
	}
	if e.TraceID != logEmpty {
		fields = append(fields, zap.String(logTraceID, e.TraceID))
	}
	if e.Duration > logNoCount {
		fields = append(fields, zap.Duration(logDuration, e.Duration))
	}
	// 扫描中断时只有跳过数，不能把未测量的目录和会话显示成零。
	if e.Event == enum.AgentLogToolReady || e.Workspaces != logNoCount || e.Sessions != logNoCount {
		fields = append(fields, zap.Int(logWorkspaces, e.Workspaces), zap.Int(logSessions, e.Sessions))
	}
	if e.Event == enum.AgentLogToolReady || e.Event == enum.AgentLogToolDegraded {
		fields = append(fields, zap.Int(logSkipped, e.Skipped))
	}
	return fields
}
