package vo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/encoder"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/samber/lo"
)

// ToolSchemaMap 工具名 → 参数 Schema 的映射表，用于 schema-aware checksum 计算
type ToolSchemaMap map[string]*JSONSchemaProperty

// messageChecksumWire 用于稳定 message checksum 序列化的内部结构体
type messageChecksumWire struct {
	ModelID          string             `json:"model_id"`
	Role             enum.Role          `json:"role"`
	Content          *UnifiedContent    `json:"content,omitempty"`
	ReasoningContent string             `json:"reasoning_content,omitempty"`
	Name             string             `json:"name,omitempty"`
	ToolCalls        []*UnifiedToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string             `json:"tool_call_id,omitempty"`
	Refusal          string             `json:"refusal,omitempty"`
}

type storedMessageWire struct {
	Owner   uint           `json:"owner"`
	Model   string         `json:"model"`
	Message UnifiedMessage `json:"message"`
}

// ComputeStoredMessageChecksum 将持久化身份与语义规范化分开。旧助手摘要曾丢失工具
// 编号、默认参数与推理形态，不能拿它直接复用原文。未归属的历史还要按 Key 隔离。
func ComputeStoredMessageChecksum(msg *UnifiedMessage, modelID string, ownerID uint) string {
	if msg.Role != enum.RoleAssistant && len(msg.ToolCalls) == 0 {
		return ComputeMessageChecksum(msg, modelID, nil)
	}
	if modelID != "" {
		ownerID = 0
	}
	payload := *msg
	payload.Content = normalizeImageParts(msg.Content)
	wire := storedMessageWire{Owner: ownerID, Model: modelID, Message: payload}
	hash := sha256.Sum256(lo.Must1(encoder.Encode(wire, encoder.SortMapKeys)))
	return constant.StoredAssistantPrefix + hex.EncodeToString(hash[:])
}

// ComputeMessageChecksum 计算语义校验和。含工具参数时不能代替原始消息的持久化身份。
//
// 对 UnifiedMessage 做规范化处理，确保语义相同但表示不同的消息产生相同的 checksum：
//
//   - 纳入 modelID：相同内容由不同模型生成时产生不同 checksum
//
//   - 不在正文与推理内容间转移文本。工具编号属于这次调用，不能被全局内容去重抹去。
//
//   - 保留 ToolCallID（工具结果消息中引用的调用 ID，用于区分不同的工具调用结果）
//
//   - 移除 ToolCall arguments 中等于 schema default 的非 required 字段（需提供 toolSchemas）
//
//   - 序列化规范化后的结构体，计算 SHA256
//
//   - modelID：业务模型ID（非 assistant 消息可为空字符串）
//
//   - toolSchemas：工具 Schema 映射表（可为 nil，nil 时退化为无 schema 模式）
func ComputeMessageChecksum(msg *UnifiedMessage, modelID string, toolSchemas ToolSchemaMap) string {
	normalized := *msg

	normalized.Content = normalizeImageParts(normalized.Content)

	if len(normalized.ToolCalls) > 0 {
		cleanedCalls := make([]*UnifiedToolCall, len(normalized.ToolCalls))
		for i, tc := range normalized.ToolCalls {
			if tc == nil {
				continue
			}
			var schema *JSONSchemaProperty
			if toolSchemas != nil {
				schema = toolSchemas[tc.Name]
			}
			cleanedCalls[i] = &UnifiedToolCall{
				ID:        tc.ID,
				Name:      tc.Name,
				Arguments: normalizeArgumentsWithSchema(tc.Arguments, schema),
			}
		}
		normalized.ToolCalls = cleanedCalls
	}

	wire := messageChecksumWire{
		ModelID:          modelID,
		Role:             normalized.Role,
		Content:          normalized.Content,
		ReasoningContent: normalized.ReasoningContent,
		Name:             normalized.Name,
		ToolCalls:        normalized.ToolCalls,
		ToolCallID:       normalized.ToolCallID,
		Refusal:          normalized.Refusal,
	}

	hash := sha256.Sum256(lo.Must1(encoder.Encode(wire, encoder.SortMapKeys)))
	return hex.EncodeToString(hash[:])
}

// normalizeImageParts 把 data URI 与引用形态的图片统一映射为 sha256:<hex>
//
//	同一张图无论以 base64 还是以引用存储，checksum 都一致；ImageMime/ImageSize 不参与。
//	没有托管图片时返回原指针，保证不含图片的消息 checksum 逐字节不变；有图片时返回副本，不修改入参。
func normalizeImageParts(content *UnifiedContent) *UnifiedContent {
	if content == nil {
		return nil
	}
	var parts []*UnifiedContentPart
	for i, p := range content.Parts {
		if p == nil || p.Type != enum.ContentPartTypeImageURL {
			continue
		}
		key, ok := imageChecksumKey(p.ImageURL)
		if !ok {
			continue
		}
		if parts == nil {
			parts = slices.Clone(content.Parts)
		}
		cp := *p
		cp.ImageURL, cp.ImageMime, cp.ImageSize = key, "", 0
		parts[i] = &cp
	}
	if parts == nil {
		return content
	}
	return &UnifiedContent{Text: content.Text, Parts: parts}
}

// normalizeArgumentsWithSchema 根据 tool schema 规范化 arguments JSON 字符串
//
// 移除 arguments 中满足以下全部条件的字段：
//   - 不在 schema.Required 中
//   - schema.Properties[key] 存在 Default 值
//   - arguments 中该字段的值等于 Default 值
//
// schema 为 nil 时仅做键排序规范化，行为等价于旧的 normalizeJSONString。
//
// 容错策略（防止外部上游 tool_call arguments 异常 JSON 触发 panic）：
//
//   - args 解析失败 → 直接回退返回原始字符串（checksum 仍稳定，仅失去规范化能力）
//
//   - schema.Default 解析失败 → 跳过该字段的 default 比对（不影响其他字段）
//
//   - 最终 encode 失败 → 回退原始字符串
//
//   - args：arguments JSON 字符串
//
//   - schema：工具参数 schema（可为 nil）
//
//   - 返回 string：规范化后的 JSON 字符串
func normalizeArgumentsWithSchema(args string, schema *JSONSchemaProperty) string {
	// 此处使用 map[string]any 是故意的：JSON 反序列化到未知结构的参数
	// 没有静态类型可表达，属于 JSON Schema 表示的必要豁免。
	var obj map[string]any
	if err := sonic.UnmarshalString(args, &obj); err != nil {
		return args
	}

	if schema != nil && schema.Properties != nil && *schema.Properties != nil {
		requiredSet := lo.SliceToMap(schema.Required, func(r string) (string, bool) {
			return r, true
		})

		for key, val := range obj {
			if requiredSet[key] {
				continue
			}
			prop, hasProp := (*schema.Properties)[key]
			if !hasProp || prop.Default == nil {
				continue
			}
			var defaultVal any
			if err := sonic.Unmarshal(prop.Default, &defaultVal); err != nil {
				continue
			}
			if jsonEqual(val, defaultVal) {
				delete(obj, key)
			}
		}
	}

	encoded, err := encoder.Encode(obj, encoder.SortMapKeys)
	if err != nil {
		return args
	}
	return string(encoded)
}

// jsonEqual 比较两个通过 JSON 反序列化得到的值是否语义相等
func jsonEqual(a, b any) bool {
	aBytes := lo.Must1(encoder.Encode(a, encoder.SortMapKeys))
	bBytes := lo.Must1(encoder.Encode(b, encoder.SortMapKeys))
	return bytes.Equal(aBytes, bBytes)
}

// toolChecksumWire is the JSON-shaped payload for stable tool checksum hashing.
type toolChecksumWire struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Parameters  *JSONSchemaProperty `json:"parameters"`
}

// ComputeToolChecksum 计算工具校验和，基于工具名、工具级描述和完整参数 Schema
//
// 使用 encoder.Encode + SortMapKeys 对 Name、Description 和 Parameters 进行规范化序列化，
// 确保 map key 顺序稳定，完整捕获所有层级参数结构的差异。
//
// Description 参与计算：同名同参数 Schema 但描述不同的工具（不同客户端或不同版本对同一
// 工具的 prompt 调优）视为不同工具，不再被去重合并。
func ComputeToolChecksum(tool *UnifiedTool) string {
	data := toolChecksumWire{
		Name:        tool.Name,
		Description: tool.Description,
		Parameters:  tool.Parameters,
	}

	hash := sha256.Sum256(lo.Must1(encoder.Encode(data, encoder.SortMapKeys)))
	return hex.EncodeToString(hash[:])
}
