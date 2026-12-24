package handler

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

// AgentHandler 仅向应用层传递当前用户的身份。管理员沿用同一资源范围。
type AgentHandler struct {
	store      port.Store
	subscriber port.Subscriber
}

func NewAgentHandler(store port.Store, subscriber port.Subscriber) AgentHandler {
	return AgentHandler{store: store, subscriber: subscriber}
}

func agentOwner(ctx context.Context) port.Actor {
	return port.Actor{UserID: util.CtxValueUint(ctx, constant.CtxKeyUserID)}
}

func deviceCommand[I, O any](
	ctx context.Context,
	token string,
	input *I,
	run func(context.Context, port.Actor, I) (O, error),
) (O, error) {
	var empty O
	actor := agentOwner(ctx)
	actor.APIKeyID = util.CtxValueUint(ctx, constant.CtxKeyAPIKeyID)
	if actor.UserID == 0 || actor.APIKeyID == 0 {
		return empty, ierr.ErrUnauthorized
	}
	if input == nil || len(token) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return empty, ierr.ErrBadRequest
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != sha256.Size {
		return empty, ierr.ErrBadRequest
	}
	digest := sha256.Sum256(raw)
	actor.MachineID = hex.EncodeToString(digest[:])
	return run(ctx, actor, *input)
}

func agentReply[T any](ctx context.Context, rsp *T, err error) (*dto.HTTPResponse[*T], error) {
	if err != nil {
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	return response.WrapHTTPResponse(rsp, nil)
}

func (h AgentHandler) HandleRegister(ctx context.Context, req *dto.AgentRegisterReq) (*dto.HTTPResponse[*dto.AgentRegisterRsp], error) {
	out, err := deviceCommand(ctx, req.DeviceToken, req.Body, h.store.Register)
	return agentReply(ctx, &dto.AgentRegisterRsp{RegisterResult: out}, err)
}

func (h AgentHandler) HandleReport(ctx context.Context, req *dto.AgentReportReq) (*dto.HTTPResponse[*dto.AgentReportRsp], error) {
	out, err := deviceCommand(ctx, req.DeviceToken, req.Body, h.store.Report)
	return agentReply(ctx, &dto.AgentReportRsp{ReportResult: out}, err)
}

func (h AgentHandler) HandlePoll(ctx context.Context, req *dto.AgentPollReq) (*dto.HTTPResponse[*dto.AgentPollRsp], error) {
	out, err := deviceCommand(ctx, req.DeviceToken, req.Body, h.store.Poll)
	return agentReply(ctx, &dto.AgentPollRsp{PollResult: out}, err)
}

func (h AgentHandler) HandleEvent(ctx context.Context, req *dto.AgentEventReq) (*dto.HTTPResponse[*dto.AgentEventRsp], error) {
	out, err := deviceCommand(ctx, req.DeviceToken, req.Body, h.store.Append)
	return agentReply(ctx, &dto.AgentEventRsp{EventResult: out}, err)
}

func (h AgentHandler) HandleOffline(ctx context.Context, req *dto.AgentOfflineReq) (*dto.HTTPResponse[*dto.AgentOfflineRsp], error) {
	out, err := deviceCommand(ctx, req.DeviceToken, req.Body, h.store.Offline)
	return agentReply(ctx, &dto.AgentOfflineRsp{OfflineResult: out}, err)
}

func (h AgentHandler) HandleMachines(ctx context.Context, _ *dto.EmptyReq) (*dto.HTTPResponse[*dto.AgentMachineListRsp], error) {
	out, err := h.store.Machines(ctx, agentOwner(ctx))
	return agentReply(ctx, &dto.AgentMachineListRsp{MachineList: out}, err)
}

func (h AgentHandler) HandleCatalog(ctx context.Context, req *dto.AgentCatalogReq) (*dto.HTTPResponse[*dto.AgentCatalogRsp], error) {
	out, err := h.store.Catalog(ctx, agentOwner(ctx), req.CatalogQuery)
	return agentReply(ctx, &dto.AgentCatalogRsp{CatalogPage: out}, err)
}

func agentTaskReply(ctx context.Context, task *wire.TaskSummary, err error) (*dto.HTTPResponse[*dto.AgentTaskRsp], error) {
	if err == nil && task != nil && task.Reason != "" {
		logger.WithCtx(ctx).Info("[AgentHandler] Task ended", zap.String("action", task.Action), zap.String("reason", task.Reason))
	}
	return agentReply(ctx, &dto.AgentTaskRsp{TaskResult: wire.TaskResult{Task: task}}, err)
}

func (h AgentHandler) HandleSubmit(ctx context.Context, req *dto.AgentSubmitTaskReq) (*dto.HTTPResponse[*dto.AgentTaskRsp], error) {
	if req.Body == nil {
		return nil, response.NewHumaBizErrorFromModel(ctx, ierr.ErrBadRequest.BizError())
	}
	task, err := h.store.Submit(ctx, agentOwner(ctx), *req.Body)
	return agentTaskReply(ctx, &task, err)
}

func (h AgentHandler) HandleTask(ctx context.Context, req *dto.AgentTaskReq) (*dto.HTTPResponse[*dto.AgentTaskRsp], error) {
	task, err := h.store.Task(ctx, agentOwner(ctx), req.ID)
	return agentTaskReply(ctx, &task, err)
}

func (h AgentHandler) HandleLatest(ctx context.Context, req *dto.AgentLatestTaskReq) (*dto.HTTPResponse[*dto.AgentTaskRsp], error) {
	task, err := h.store.Latest(ctx, agentOwner(ctx), req.Target)
	return agentTaskReply(ctx, task, err)
}

func (h AgentHandler) HandleStream(ctx context.Context, req *dto.AgentStreamReq) (*huma.StreamResponse, error) {
	expiresAt := util.CtxValueTime(ctx, constant.CtxKeyJWTExpiresAt)
	if time.Until(expiresAt) <= 0 {
		return nil, response.NewHumaBizErrorFromModel(ctx, ierr.ErrUnauthorized.BizError())
	}
	sub, err := h.subscriber.Subscribe(ctx, agentOwner(ctx), req.StreamQuery)
	if err != nil {
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	if time.Until(expiresAt) <= 0 {
		sub.Close()
		return nil, response.NewHumaBizErrorFromModel(ctx, ierr.ErrUnauthorized.BizError())
	}
	// Fiber 的请求对象在 handler 返回后会复用。只交接已复制的值和独立截止时间。
	base, after := util.CopyContextValues(ctx), req.After
	return &huma.StreamResponse{Body: func(c huma.Context) {
		f := humafiber.Unwrap(c)
		tracker := fiber.Locals[*inflight.Tracker](f, constant.CtxKeyInflightTracker)
		stream, cancel := agentStreamContext(base, expiresAt, tracker)
		f.Request().Header.Del(constant.HTTPHeaderAcceptEncoding)
		f.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeNDJSON)
		f.Set(constant.HTTPHeaderXAccelBuffering, constant.HTTPHeaderDisabled)
		// 追尾时可能暂无新事件。立即确认握手，避免等到十秒后的保活。
		f.Response().ImmediateHeaderFlush = true
		if err := response.SendStreamWriter(f, func(w *bufio.Writer) {
			defer cancel()
			start := time.Now()
			writeErr := sub.Write(stream, w)
			last, reason := sub.Progress()
			log := logger.WithCtx(stream).With(zap.Int64("replayCount", last-after),
				zap.Int64("durationMs", time.Since(start).Milliseconds()), zap.String("reason", reason))
			log.Info("[AgentHandler] Reader stopped", logger.ErrorFields(writeErr)...)
		}); err != nil {
			cancel()
			sub.Close()
			f.Response().ResetBody()
			if writeErr := response.WriteErrorHTTPResponse(c, fiber.StatusServiceUnavailable, ierr.ErrInternal.BizError()); writeErr != nil {
				logger.WithCtx(base).Warn("[AgentHandler] Stream unavailable", logger.ErrorFields(writeErr)...)
			}
		}
	}}, nil
}

func agentStreamContext(
	ctx context.Context,
	expiresAt time.Time,
	tracker *inflight.Tracker,
) (context.Context, context.CancelFunc) {
	stream, cancel := context.WithDeadline(ctx, expiresAt)
	if tracker == nil {
		return stream, cancel
	}
	stop := tracker.OnBeginDrain(cancel)
	return stream, func() {
		stop()
		cancel()
	}
}
