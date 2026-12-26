package usecase

import (
	"context"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"

	"github.com/samber/lo"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

// storeOpenAIChatFromCompletion 原生 OpenAI 响应 → 消息存储
func (u *openAIUseCase) storeOpenAIChatFromCompletion(ctx context.Context, req *dto.OpenAIChatCompletionRequest, completion *dto.OpenAIChatCompletion, proxyErr error, modelID string) {
	if proxyErr != nil || completion == nil || len(completion.Choices) == 0 || completion.Choices[0].Message == nil {
		return
	}
	u.storeOpenAIChatMessages(ctx, req, completion.Choices[0].Message, modelID, completion.Usage)
}

// storeOpenAIChatMessages ChatCompletion 存储基元：req.Messages + assistantMsg → UnifiedMessage 列表
func (u *openAIUseCase) storeOpenAIChatMessages(ctx context.Context, req *dto.OpenAIChatCompletionRequest, assistantMsg *dto.OpenAIChatCompletionMessageParam, modelID string, usage *dto.OpenAICompletionUsage) {
	if util.CtxValueBool(ctx, constant.CtxKeySkipStore) {
		return
	}
	log := logger.WithCtx(ctx)
	unifiedMessages, unifiedTools, err := u.convertRequestMessages(ctx, req)
	if err != nil {
		return
	}

	aiMsg, err := converter.FromOpenAIMessage(assistantMsg)
	if err != nil {
		log.Error("[OpenAIUseCase] Failed to convert ai response message", logger.ErrorFields(err)...)
		return
	}
	unifiedMessages = append(unifiedMessages, aiMsg)

	var inputTokens, outputTokens int
	if usage != nil {
		inputTokens = usage.PromptTokens
		outputTokens = usage.CompletionTokens
	}

	if err := u.taskSubmitter.SubmitMessageStoreTask(&dto.MessageStoreTask{
		Ctx:          util.CopyContextValues(ctx),
		APIKeyName:   util.CtxValueString(ctx, constant.CtxKeyAPIKeyName),
		APIKeyID:     util.CtxValueUint(ctx, constant.CtxKeyAPIKeyID),
		ModelID:      modelID,
		Messages:     unifiedMessages,
		OutputCount:  1,
		Tools:        unifiedTools,
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		Metadata:     withClientSession(ctx, req.Body.Metadata),
	}); err != nil {
		log.Error("[OpenAIUseCase] Failed to submit message store task", logger.ErrorFields(err)...)
	}
}

// convertRequestMessages 将 OpenAI 请求消息和工具转换为统一格式
func (u *openAIUseCase) convertRequestMessages(ctx context.Context, req *dto.OpenAIChatCompletionRequest) ([]*vo.UnifiedMessage, []*vo.UnifiedTool, error) {
	log := logger.WithCtx(ctx)
	unifiedMessages := make([]*vo.UnifiedMessage, 0, len(req.Body.Messages))
	for _, msg := range req.Body.Messages {
		um, err := converter.FromOpenAIMessage(msg)
		if err != nil {
			log.Error("[OpenAIUseCase] Failed to convert openai message", logger.ErrorFields(err)...)
			return nil, nil, err
		}
		unifiedMessages = append(unifiedMessages, um)
	}
	unifiedTools := lo.Map(req.Body.Tools, func(tool dto.OpenAIChatCompletionTool, _ int) *vo.UnifiedTool {
		return converter.FromOpenAITool(&tool)
	})
	return unifiedMessages, unifiedTools, nil
}

// ==================== Store Helpers: Response API 路径 ====================

// storeResponseFromRsp Response API 原生响应 → 消息存储
func (u *openAIUseCase) storeResponseFromRsp(ctx context.Context, req *dto.OpenAICreateResponseRequest, rsp *dto.OpenAICreateResponseRsp, proxyErr error, modelID string) {
	if util.CtxValueBool(ctx, constant.CtxKeySkipStore) {
		return
	}
	log := logger.WithCtx(ctx)
	if proxyErr != nil || rsp == nil {
		log.Warn("[OpenAIUseCase] storeResponseFromRsp skipped: proxyErr or rsp nil",
			zap.NamedError("proxyErr", proxyErr),
			zap.Bool("rspIsNil", rsp == nil))
		return
	}
	switch rsp.Status {
	case "",
		enum.ResponseStatusCompleted,
		enum.ResponseStatusIncomplete:
		// persistable
	default:
		log.Warn("[OpenAIUseCase] storeResponseFromRsp skipped: non-persistable status",
			zap.String("status", rsp.Status),
			zap.String("responseID", rsp.ID))
		return
	}

	unifiedMessages, ok := buildResponseRequestUnifiedMessages(ctx, req)
	if !ok {
		log.Warn("[OpenAIUseCase] storeResponseFromRsp skipped: buildRequestMessages failed",
			zap.String("responseID", rsp.ID))
		return
	}

	outputMsgs, ok := convertResponseOutput(rsp)
	if !ok {
		outputTypes := lo.FilterMap(rsp.Output, func(item *dto.ResponseInputItem, _ int) (string, bool) {
			if item == nil || item.Type == nil {
				return "", false
			}
			return *item.Type, true
		})
		log.Warn("[OpenAIUseCase] storeResponseFromRsp skipped: convertResponseOutput failed",
			zap.String("responseID", rsp.ID),
			zap.Int("outputCount", len(rsp.Output)),
			zap.Strings("outputTypes", outputTypes))
		return
	}
	unifiedMessages = append(unifiedMessages, outputMsgs...)

	var inputTokens, outputTokens int
	if rsp.Usage != nil {
		inputTokens = rsp.Usage.InputTokens
		outputTokens = rsp.Usage.OutputTokens
	}

	submitResponseMessageStoreTask(ctx, u.taskSubmitter, req, modelID, unifiedMessages, len(outputMsgs), inputTokens, outputTokens)
}

// convertResponseOutput 将 Response API 响应输出项转换为统一消息格式
//
//   - 返回 []*vo.UnifiedMessage：转换后的统一消息列表
//   - 返回 bool：是否转换成功
func convertResponseOutput(rsp *dto.OpenAICreateResponseRsp) ([]*vo.UnifiedMessage, bool) {
	log := logger.Logger()
	outputMsgs, err := converter.FromResponseAPIOutputItems(rsp.Output)
	if err != nil {
		log.Error("[OpenAIUseCase] Failed to convert response output items", logger.ErrorFields(err)...)
		return nil, false
	}
	if len(outputMsgs) == 0 {
		outputTypes := lo.FilterMap(rsp.Output, func(item *dto.ResponseInputItem, _ int) (string, bool) {
			if item == nil || item.Type == nil {
				return "", false
			}
			return *item.Type, true
		})
		log.Warn("[OpenAIUseCase] convertResponseOutput: no storable messages from output",
			zap.Int("outputCount", len(rsp.Output)),
			zap.Strings("outputTypes", outputTypes))
		return nil, false
	}
	return outputMsgs, true
}

// buildResponseRequestUnifiedMessages Response API 请求 → UnifiedMessage 前置列表
//
// 返回 (messages, ok)：ok=false 表示 input.Items 转换失败；ok=true 时 messages 可能为空。
func buildResponseRequestUnifiedMessages(ctx context.Context, req *dto.OpenAICreateResponseRequest) ([]*vo.UnifiedMessage, bool) {
	log := logger.WithCtx(ctx)
	var messages []*vo.UnifiedMessage

	if req.Body.Instructions != nil && *req.Body.Instructions != "" {
		messages = append(messages, &vo.UnifiedMessage{
			Role:    enum.RoleSystem,
			Content: &vo.UnifiedContent{Text: *req.Body.Instructions},
		})
	}

	if req.Body.Input != nil {
		if len(req.Body.Input.Items) > 0 {
			inputMsgs, err := converter.FromResponseAPIInputItems(req.Body.Input.Items)
			if err != nil {
				log.Error("[OpenAIUseCase] Failed to convert response input items", logger.ErrorFields(err)...)
				return nil, false
			}
			messages = append(messages, inputMsgs...)
		} else if req.Body.Input.Text != "" {
			messages = append(messages, &vo.UnifiedMessage{
				Role:    enum.RoleUser,
				Content: &vo.UnifiedContent{Text: req.Body.Input.Text},
			})
		}
	}

	return messages, true
}

// submitResponseMessageStoreTask Response API 路径统一的消息存储投递
func submitResponseMessageStoreTask(ctx context.Context, submitter TaskSubmitter, req *dto.OpenAICreateResponseRequest, modelID string, messages []*vo.UnifiedMessage, outputCount, inputTokens, outputTokens int) {
	log := logger.WithCtx(ctx)
	if err := submitter.SubmitMessageStoreTask(&dto.MessageStoreTask{
		Ctx:          util.CopyContextValues(ctx),
		APIKeyName:   util.CtxValueString(ctx, constant.CtxKeyAPIKeyName),
		APIKeyID:     util.CtxValueUint(ctx, constant.CtxKeyAPIKeyID),
		ModelID:      modelID,
		Messages:     messages,
		OutputCount:  outputCount,
		Tools:        converter.FromResponseAPITools(req.Body.Tools),
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		Metadata:     withClientSession(ctx, req.Body.Metadata),
	}); err != nil {
		log.Error("[OpenAIUseCase] Failed to submit response message store task", logger.ErrorFields(err)...)
	}
}
