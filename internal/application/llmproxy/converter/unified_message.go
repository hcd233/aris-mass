package converter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hcd233/aris-mass/internal/dto"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/vo"
)

// ==================== Conversion: OpenAI -> Unified ====================

// FromOpenAIMessage 从 OpenAI ChatCompletionMessageParam 转换为 UnifiedMessage
func FromOpenAIMessage(msg *dto.OpenAIChatCompletionMessageParam) (*vo.UnifiedMessage, error) {
	um := &vo.UnifiedMessage{
		Role: msg.Role,
	}
	if msg.ReasoningContent != nil {
		um.ReasoningContent = *msg.ReasoningContent
	}
	if msg.Name != nil {
		um.Name = *msg.Name
	}
	if msg.ToolCallID != nil {
		um.ToolCallID = *msg.ToolCallID
	}
	if msg.Refusal != nil {
		um.Refusal = *msg.Refusal
	}

	// 转换 Content: *OpenAIMessageContent -> *UnifiedContent
	if msg.Content != nil {
		content, err := convertOpenAIContent(msg.Content)
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrDTOConvert, err, "convert openai content")
		}
		um.Content = content
	}

	// 转换 OpenAI ToolCalls -> UnifiedToolCall
	if len(msg.ToolCalls) > 0 {
		um.ToolCalls = lo.Map(msg.ToolCalls, func(tc *dto.OpenAIChatCompletionMessageToolCall, _ int) *vo.UnifiedToolCall {
			utc := &vo.UnifiedToolCall{}
			if tc.ID != nil {
				utc.ID = *tc.ID
			}
			if tc.Function != nil {
				utc.Name = tc.Function.Name
				utc.Arguments = tc.Function.Arguments
			} else if tc.Custom != nil {
				utc.Name = tc.Custom.Name
				utc.Arguments = tc.Custom.Input
			}
			return utc
		})
	}

	return um, nil
}

// convertOpenAIContent 将 OpenAI MessageContent 转换为 UnifiedContent
func convertOpenAIContent(mc *dto.OpenAIMessageContent) (*vo.UnifiedContent, error) {
	if len(mc.Parts) > 0 {
		parts := make([]*vo.UnifiedContentPart, 0, len(mc.Parts))
		for i, p := range mc.Parts {
			part, err := convertOpenAIContentPart(p)
			if err != nil {
				return nil, ierr.Wrapf(ierr.ErrDTOConvert, err, "convert content part[%d]", i)
			}
			parts = append(parts, part)
		}
		return &vo.UnifiedContent{Parts: parts}, nil
	}
	return &vo.UnifiedContent{Text: mc.Text}, nil
}

// convertOpenAIContentPart 将 OpenAI ChatCompletionContentPart 转换为 UnifiedContentPart
func convertOpenAIContentPart(p *dto.OpenAIChatCompletionContentPart) (*vo.UnifiedContentPart, error) {
	switch p.Type {
	case enum.ContentPartTypeText:
		text := ""
		if p.Text != nil {
			text = *p.Text
		}
		return &vo.UnifiedContentPart{Type: enum.ContentPartTypeText, Text: text}, nil
	case enum.ContentPartTypeRefusal:
		refusal := ""
		if p.Refusal != nil {
			refusal = *p.Refusal
		}
		return &vo.UnifiedContentPart{Type: enum.ContentPartTypeRefusal, Text: refusal}, nil
	case enum.ContentPartTypeImageURL:
		if p.ImageURL == nil {
			return nil, ierr.New(ierr.ErrDTOConvert, "image_url part missing image_url field")
		}
		return &vo.UnifiedContentPart{
			Type:        enum.ContentPartTypeImageURL,
			ImageURL:    p.ImageURL.URL,
			ImageDetail: p.ImageURL.Detail,
		}, nil
	case enum.ContentPartTypeInputAudio:
		if p.InputAudio == nil {
			return nil, ierr.New(ierr.ErrDTOConvert, "input_audio part missing input_audio field")
		}
		return &vo.UnifiedContentPart{
			Type:        enum.ContentPartTypeInputAudio,
			AudioData:   p.InputAudio.Data,
			AudioFormat: p.InputAudio.Format,
		}, nil
	case enum.ContentPartTypeFile:
		if p.File == nil {
			return nil, ierr.New(ierr.ErrDTOConvert, "file part missing file field")
		}
		fileData := ""
		if p.File.FileData != nil {
			fileData = *p.File.FileData
		}
		fileID := ""
		if p.File.FileID != nil {
			fileID = *p.File.FileID
		}
		filename := ""
		if p.File.Filename != nil {
			filename = *p.File.Filename
		}
		return &vo.UnifiedContentPart{
			Type:     enum.ContentPartTypeFile,
			FileData: fileData,
			FileID:   fileID,
			Filename: filename,
		}, nil
	default:
		return nil, ierr.Newf(ierr.ErrDTOConvert, "unknown content part type: %q", p.Type)
	}
}

// ==================== Conversion: Anthropic -> Unified ====================

func emptyAnthropicBlock(block *dto.AnthropicContentBlock) bool {
	return block == nil || block.Type == ""
}

// FromAnthropicMessageForStore 将每个 tool_result 单独存储，连续的普通用户块仍组成一条消息。
func FromAnthropicMessageForStore(msg *dto.AnthropicMessageParam) ([]*vo.UnifiedMessage, error) {
	var blocks []*dto.AnthropicContentBlock
	if msg != nil && msg.Role == enum.RoleUser && msg.Content != nil {
		blocks = msg.Content.Blocks
	}
	isResult := func(block *dto.AnthropicContentBlock) bool {
		return block != nil && block.Type == enum.AnthropicContentBlockTypeToolResult
	}
	if len(blocks) < 2 || !slices.ContainsFunc(blocks, isResult) {
		um, err := FromAnthropicMessage(msg)
		if err != nil {
			return nil, err
		}
		return []*vo.UnifiedMessage{um}, nil
	}

	messages := make([]*vo.UnifiedMessage, 0, len(blocks))
	for len(blocks) > 0 {
		um := &vo.UnifiedMessage{Role: msg.Role}
		end := slices.IndexFunc(blocks, func(block *dto.AnthropicContentBlock) bool {
			if emptyAnthropicBlock(block) {
				return false
			}
			return block.Type != enum.AnthropicContentBlockTypeText && block.Type != enum.AnthropicContentBlockTypeImage
		})
		if end < 0 {
			end = len(blocks)
		}
		if end > 0 {
			um.Content = anthropicTextAndImages(blocks[:end])
			blocks = blocks[end:]
			if um.Content == nil {
				continue
			}
		} else {
			if err := extractAnthropicBlocks(um, blocks[:1]); err != nil {
				return nil, ierr.Wrap(ierr.ErrDTOConvert, err, "extract anthropic blocks from request")
			}
			blocks = blocks[1:]
		}
		messages = append(messages, um)
	}
	return messages, nil
}

// FromAnthropicMessage 从 Anthropic 请求消息转换为 UnifiedMessage
func FromAnthropicMessage(msg *dto.AnthropicMessageParam) (*vo.UnifiedMessage, error) {
	if msg == nil {
		return nil, ierr.New(ierr.ErrDTOConvert, "nil anthropic message")
	}
	um := &vo.UnifiedMessage{
		Role: msg.Role,
	}

	if msg.Content == nil {
		return um, nil
	}

	// Content 是 *AnthropicMessageContent，可能是纯字符串或 ContentBlock 数组
	if msg.Content.Text != "" && len(msg.Content.Blocks) == 0 {
		// 纯字符串内容
		um.Content = &vo.UnifiedContent{Text: msg.Content.Text}
		return um, nil
	}

	if len(msg.Content.Blocks) > 0 {
		if err := extractAnthropicBlocks(um, msg.Content.Blocks); err != nil {
			return nil, ierr.Wrap(ierr.ErrDTOConvert, err, "extract anthropic blocks from request")
		}
		return um, nil
	}

	// 空内容
	return um, nil
}

// FromAnthropicResponse 从 Anthropic 响应消息转换为 UnifiedMessage
func FromAnthropicResponse(msg *dto.AnthropicMessage) (*vo.UnifiedMessage, error) {
	um := &vo.UnifiedMessage{
		Role: msg.Role,
	}

	if len(msg.Content) == 0 {
		return um, nil
	}

	if err := extractAnthropicBlocks(um, msg.Content); err != nil {
		return nil, ierr.Wrap(ierr.ErrDTOConvert, err, "extract anthropic blocks from response")
	}
	return um, nil
}

// extractAnthropicBlocks 从 Anthropic content blocks 中提取统一字段
func extractAnthropicBlocks(um *vo.UnifiedMessage, blocks []*dto.AnthropicContentBlock) error {
	var (
		textParts         []string
		thinkingParts     []string
		toolCalls         []*vo.UnifiedToolCall
		images            []*vo.UnifiedContentPart
		toolResultID      string
		toolResultContent *vo.UnifiedContent
	)

	var hasBlock bool
	for i, block := range blocks {
		if emptyAnthropicBlock(block) {
			continue
		}
		hasBlock = true
		switch block.Type {
		case enum.AnthropicContentBlockTypeText:
			if block.Text != nil {
				textParts = append(textParts, *block.Text)
			}

		case enum.AnthropicContentBlockTypeThinking:
			if block.Thinking != nil {
				thinkingParts = append(thinkingParts, *block.Thinking)
			}

		case enum.AnthropicContentBlockTypeRedactedThinking:
			continue

		case enum.AnthropicContentBlockTypeImage:
			if part := anthropicImagePart(block); part != nil {
				images = append(images, part)
			}

		case enum.AnthropicContentBlockTypeToolUse, enum.AnthropicContentBlockTypeServerToolUse:
			tc, err := buildToolCallFromAnthropicBlock(block, i)
			if err != nil {
				return err
			}
			toolCalls = append(toolCalls, tc)

		case enum.AnthropicContentBlockTypeToolResult:
			id, content := extractToolResultContent(block)
			if id != "" {
				toolResultID = id
			}
			toolResultContent = content

		case enum.AnthropicContentBlockTypeWebSearchToolResult, enum.AnthropicContentBlockTypeCodeExecutionToolResult, enum.AnthropicContentBlockTypeWebFetchToolResult:
			continue

		default:
			return ierr.Newf(ierr.ErrDTOConvert, "unknown anthropic content block type: %q at block[%d]", block.Type, i)
		}
	}

	if !hasBlock {
		return ierr.New(ierr.ErrDTOConvert, "empty anthropic content blocks")
	}
	if len(thinkingParts) > 0 {
		um.ReasoningContent = strings.Join(thinkingParts, "\n")
	}

	if len(toolCalls) > 0 {
		um.ToolCalls = toolCalls
	}

	if toolResultID != "" {
		um.ToolCallID = toolResultID
		um.Content = appendImages(toolResultContent, images)
	} else {
		um.Content = buildPartsContent(textParts, images)
	}

	return nil
}

func buildToolCallFromAnthropicBlock(block *dto.AnthropicContentBlock, idx int) (*vo.UnifiedToolCall, error) {
	args, err := sonic.MarshalString(block.Input)
	if err != nil {
		return nil, ierr.Wrapf(ierr.ErrDTOMarshal, err, "marshal tool_use input for block[%d]", idx)
	}
	id := ""
	if block.ID != nil {
		id = *block.ID
	}
	name := ""
	if block.Name != nil {
		name = *block.Name
	}
	return &vo.UnifiedToolCall{
		ID:        id,
		Name:      name,
		Arguments: args,
	}, nil
}

// extractToolResultContent 提取 tool_result 块的 tool_use_id 与内容（嵌套文本合并、嵌套图片转为图片部分）
func extractToolResultContent(block *dto.AnthropicContentBlock) (toolUseID string, content *vo.UnifiedContent) {
	if block.ToolUseID != nil {
		toolUseID = *block.ToolUseID
	}
	if block.Content == nil {
		return
	}
	if block.Content.Text != "" && len(block.Content.Blocks) == 0 {
		content = &vo.UnifiedContent{Text: block.Content.Text}
		return
	}
	content = anthropicTextAndImages(block.Content.Blocks)
	return
}

// anthropicTextAndImages 保留图文顺序；首张图片之前的文本仍按原格式合并，兼容纯文本校验和。
func anthropicTextAndImages(blocks []*dto.AnthropicContentBlock) *vo.UnifiedContent {
	var texts []string
	var parts []*vo.UnifiedContentPart
	for _, block := range blocks {
		if block == nil {
			continue
		}
		switch block.Type {
		case enum.AnthropicContentBlockTypeText:
			if block.Text == nil {
				continue
			}
			if len(parts) == 0 {
				texts = append(texts, *block.Text)
				continue
			}
			parts = append(parts, &vo.UnifiedContentPart{Type: enum.ContentPartTypeText, Text: *block.Text})
		case enum.AnthropicContentBlockTypeImage:
			if part := anthropicImagePart(block); part != nil {
				parts = append(parts, part)
			}
		}
	}
	return buildPartsContent(texts, parts)
}

// anthropicImagePart 将 Anthropic image 块转为统一图片部分；source 缺失或类型未知时返回 nil
func anthropicImagePart(block *dto.AnthropicContentBlock) *vo.UnifiedContentPart {
	if block.Source == nil {
		return nil
	}
	var url string
	switch block.Source.Type {
	case enum.ImageSourceTypeBase64:
		url = fmt.Sprintf(constant.DataURLTemplate, lo.FromPtr(block.Source.MediaType), lo.FromPtr(block.Source.Data))
	case enum.ImageSourceTypeURL:
		url = lo.FromPtr(block.Source.URL)
	}
	if url == "" {
		return nil
	}
	return &vo.UnifiedContentPart{Type: enum.ContentPartTypeImageURL, ImageURL: url}
}

// buildPartsContent 合并开头的文本与后续多模态部分；两者皆空时返回 nil。
func buildPartsContent(texts []string, rest []*vo.UnifiedContentPart) *vo.UnifiedContent {
	text := strings.Join(texts, "\n")
	if len(rest) == 0 {
		if text == "" {
			return nil
		}
		return &vo.UnifiedContent{Text: text}
	}
	if text == "" {
		return &vo.UnifiedContent{Parts: rest}
	}
	parts := make([]*vo.UnifiedContentPart, 0, len(rest)+1)
	parts = append(parts, &vo.UnifiedContentPart{Type: enum.ContentPartTypeText, Text: text})
	return &vo.UnifiedContent{Parts: append(parts, rest...)}
}

// appendImages 把顶层图片追加到 tool_result 内容末尾
func appendImages(content *vo.UnifiedContent, images []*vo.UnifiedContentPart) *vo.UnifiedContent {
	if len(images) == 0 {
		return content
	}
	if content == nil {
		return &vo.UnifiedContent{Parts: images}
	}
	if len(content.Parts) == 0 {
		return buildPartsContent([]string{content.Text}, images)
	}
	return &vo.UnifiedContent{Parts: append(slices.Clone(content.Parts), images...)}
}
