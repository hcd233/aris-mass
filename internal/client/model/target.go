// Package model 实现 aris model export：将服务端模型配置写入本地 agent harness。
package model

import (
	"os"
	"path/filepath"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// TargetModel 写入目标的统一模型描述
type TargetModel struct {
	Alias            string
	UpstreamModel    string
	ContextLength    int
	MaxOutputTokens  int
	Capabilities     []string
	ReasoningEfforts []string    // 支持的推理强度档位（枚举序）；空表示服务端未配置
	Cost             *TargetCost // 基础档单价（USD/1M tokens）；nil 表示服务端未计价
}

// TargetCost 模型基础档单价（USD/1M tokens）
type TargetCost struct {
	Input      float64
	Output     float64
	CacheRead  float64
	CacheWrite float64
}

// Target 单个 agent harness 配置写入器
type Target interface {
	// Key 机器标识：opencode|pi|codex|claude-code|dsh
	Key() string
	// Label 展示名
	Label() string
	// ConfigPath 默认配置路径（home 注入便于测试）
	ConfigPath(home string) string
	// Write 将模型配置写入 path；已存在时先备份 .bak 再原子替换
	Write(path string, host, apiKey string, models []TargetModel) error
}

// Targets 返回全部支持的写入器，顺序即交互展示顺序
func Targets() []Target {
	return []Target{
		OpenCodeTarget{},
		PiTarget{},
		CodexTarget{},
		ClaudeCodeTarget{},
		DSHTarget{},
	}
}

// backupAndWrite 备份已有文件为 .bak 后原子写入 data（0600 私有权限）
func backupAndWrite(path string, data []byte) error {
	if original, err := os.ReadFile(path); err == nil { //nolint:gosec // path 由调用方传入固定配置路径
		if bakErr := os.WriteFile(path+".bak", original, 0o600); bakErr != nil { //nolint:gosec // path is a fixed config path from caller
			return ierr.Wrap(ierr.ErrInternal, bakErr, "backup config file")
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "create config directory")
	}
	return atomicfile.Write(path, data, 0o600)
}

// readJSONObject 读取 JSON 对象配置；文件不存在、为空或为 null 时返回空对象。
// 未知字段原样留在 map 里，写回时不丢用户配置。
func readJSONObject(path string) (map[string]any, error) {
	obj := map[string]any{}
	data, err := os.ReadFile(path) //nolint:gosec // path 由调用方传入固定配置路径
	if err != nil {
		if os.IsNotExist(err) {
			return obj, nil
		}
		return nil, ierr.Wrap(ierr.ErrInternal, err, "read config file")
	}
	if len(data) == 0 {
		return obj, nil
	}
	if err := sonicUnmarshal(data, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, nil
}

// childMap 返回 parent[key] 下的对象；缺失或类型不符时新建并挂回 parent
func childMap(parent map[string]any, key string) map[string]any {
	child, ok := parent[key].(map[string]any)
	if !ok {
		child = map[string]any{}
		parent[key] = child
	}
	return child
}

// positiveOr 服务端未下发（<=0）的长度回落到目标默认值：0 写进目标配置会被拒绝加载
func positiveOr(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}
