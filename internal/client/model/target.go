// Package model 实现 aris model export：将服务端模型配置写入本地 agent harness。
package model

import (
	"os"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Target 单个 agent harness 配置写入器
type Target interface {
	// Key 用于导出选择和 aris status 的机器标识
	Key() string
	// Label 展示名
	Label() string
	// ConfigPaths 默认配置路径候选（home 注入便于测试）；调用方逐路径写入
	ConfigPaths(home string) []string
	// Write 将模型配置写入 path；已存在时先备份 .bak 再原子替换
	Write(path string, host, apiKey string, models []api.ClientModel) error
}

// Targets 返回全部支持的写入器，顺序即交互展示顺序
func Targets() []Target {
	return []Target{
		OpenCodeTarget{},
		PiTarget{},
		CodexTarget{},
		ClaudeCodeTarget{},
		DSHTarget{},
		QoderTarget{},
		MiniMaxCodeTarget{},
	}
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
		return nil, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(readConfigFileEN, readConfigFileZH))
	}
	if len(data) == emptyLength {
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
	if value <= missingLimit {
		return fallback
	}
	return value
}
