package usecase

import (
	"context"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"

	"github.com/samber/lo"

	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/common/constant"
	convvo "github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

func (u *anthropicUseCase) storeAnthropicFromMsg(ctx context.Context, req *dto.AnthropicCreateMessageRequest, msg *dto.AnthropicMessage, proxyErr error, modelID string) {
	if proxyErr != nil || msg == nil || len(msg.Content) == 0 {
		return
	}
	u.storeAnthropicMessages(ctx, req, msg, modelID)
}

func (u *anthropicUseCase) storeAnthropicMessages(ctx context.Context, req *dto.AnthropicCreateMessageRequest, assistantMsg *dto.AnthropicMessage, modelID string) {
	if util.CtxValueBool(ctx, constant.CtxKeySkipStore) {
		return
	}
	log := logger.WithCtx(ctx)
	unifiedMessages, unifiedTools, inputTokens, outputTokens, err := u.convertAnthropicRequestMessages(ctx, req, assistantMsg)
	if err != nil {
		return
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
		Metadata:     withClientSession(ctx, proxyutil.ExtractAnthropicMetadata(req.Body.Metadata)),
	}); err != nil {
		log.Error("[AnthropicUseCase] Failed to submit message store task", logger.ErrorFields(err)...)
	}
}

func (u *anthropicUseCase) convertAnthropicRequestMessages(ctx context.Context, req *dto.AnthropicCreateMessageRequest, assistantMsg *dto.AnthropicMessage) (messages []*convvo.UnifiedMessage, tools []*convvo.UnifiedTool, inputTokens, outputTokens int, err error) {
	log := logger.WithCtx(ctx)
	messages = make([]*convvo.UnifiedMessage, 0, len(req.Body.Messages)+1)
	for _, msg := range req.Body.Messages {
		converted, convErr := converter.FromAnthropicMessageForStore(msg)
		if convErr != nil {
			log.Error("[AnthropicUseCase] Failed to convert anthropic message", logger.ErrorFields(convErr)...)
			return nil, nil, 0, 0, convErr
		}
		messages = append(messages, converted...)
	}

	aiMsg, convErr := converter.FromAnthropicResponse(assistantMsg)
	if convErr != nil {
		log.Error("[AnthropicUseCase] Failed to convert anthropic response", logger.ErrorFields(convErr)...)
		return nil, nil, 0, 0, convErr
	}
	messages = append(messages, aiMsg)

	tools = lo.Map(req.Body.Tools, func(tool *dto.AnthropicTool, _ int) *convvo.UnifiedTool {
		return converter.FromAnthropicTool(tool)
	})

	if assistantMsg.Usage != nil {
		inputTokens = assistantMsg.Usage.InputTokens
		outputTokens = assistantMsg.Usage.OutputTokens
	}

	return messages, tools, inputTokens, outputTokens, nil
}
