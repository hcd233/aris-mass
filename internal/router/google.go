package router

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"github.com/bytedance/sonic"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/middleware"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const proxyModelsPath = "/models"

type googleCreate struct{ RawBody []byte }
type googleCount struct {
	Action  string `path:"action"`
	RawBody []byte
}
type googleList struct {
	PageSize  string `query:"pageSize"`
	PageToken string `query:"pageToken"`
}
type googleModel struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Supported   []string `json:"supportedGenerationMethods"`
}
type googlePage struct {
	Models []googleModel `json:"models"`
	Next   string        `json:"nextPageToken,omitempty"`
}

func writeGoogleError(c huma.Context, code int) {
	status := map[int]string{400: "INVALID_ARGUMENT", 401: "UNAUTHENTICATED", 403: "PERMISSION_DENIED", 404: "NOT_FOUND", 429: "RESOURCE_EXHAUSTED", 502: "UNAVAILABLE", 503: "UNAVAILABLE"}[code]
	if status == "" {
		status = "INTERNAL"
	}
	c.SetStatus(code)
	c.SetHeader("Content-Type", "application/json")
	b, err := sonic.Marshal(map[string]any{"error": map[string]any{"code": code, "status": status, "message": http.StatusText(code)}})
	if err != nil {
		return
	}
	if _, err = c.BodyWriter().Write(b); err != nil {
		return
	}
}
func googleError(code int) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(c huma.Context) { writeGoogleError(c, code) }}
}
func googleFailure(code int) (*huma.StreamResponse, error) { return googleError(code), nil }
func googleReply(r *port.GoogleRelay, err error) (*huma.StreamResponse, error) {
	if err != nil {
		code := 503
		switch {
		case errors.Is(err, ierr.ErrBadRequest):
			code = 400
		case errors.Is(err, ierr.ErrUnauthorized):
			code = 401
		case errors.Is(err, ierr.ErrDataNotExists):
			code = 404
		case errors.Is(err, ierr.ErrProxyRequest):
			code = 502
		}
		return googleError(code), nil
	}
	return &huma.StreamResponse{Body: func(c huma.Context) {
		c.SetStatus(r.Status)
		c.SetHeader("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.ContentType, constant.HTTPContentTypeEventStream) {
			googleStream(c, r)
			return
		}
		defer finishGoogleRelay(r)
		c.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		if _, err := io.Copy(c.BodyWriter(), r.Body); err != nil {
			humafiber.Unwrap(c).Response().ResetBody()
			writeGoogleError(c, http.StatusBadGateway)
		}
	}}, nil
}

func finishGoogleRelay(r *port.GoogleRelay) {
	if r.Cancel != nil {
		r.Cancel()
	}
	if err := r.Body.Close(); err != nil {
		return
	}
}
func googleStream(c huma.Context, r *port.GoogleRelay) {
	c.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeEventStream)
	c.SetHeader("Cache-Control", "no-cache")
	c.SetHeader("X-Accel-Buffering", "no")
	fc := humafiber.Unwrap(c)
	fc.Response().ImmediateHeaderFlush = true
	if err := response.SendStreamWriter(fc, func(w *bufio.Writer) {
		defer finishGoogleRelay(r)
		copyGoogleStream(w, r.Body)
	}); err != nil {
		finishGoogleRelay(r)
	}
}
func copyGoogleStream(w *bufio.Writer, r io.Reader) {
	buf := make([]byte, 8192)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, e := w.Write(buf[:n]); e != nil {
				return
			}
			if e := w.Flush(); e != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// Existing auth and limiter policies are shared. Only their rejected responses are
// translated to Google status codes, before any successful response starts streaming.
func googleMiddleware(m func(huma.Context, func(huma.Context))) func(huma.Context, func(huma.Context)) {
	return func(c huma.Context, next func(huma.Context)) {
		passed := false
		m(c, func(n huma.Context) { passed = true; next(n) })
		if !passed {
			r := humafiber.Unwrap(c).Response()
			code := r.StatusCode()
			if code < 400 {
				code = 503
			}
			r.ResetBody()
			writeGoogleError(c, code)
		}
	}
}

type googlePeerKey struct{}

// 在等待上游响应头之前开始监听，结束函数交给响应体，覆盖整个调用而非仅写流阶段。
func googleForward(ctx context.Context, call func(context.Context) (*port.GoogleRelay, error)) (*huma.StreamResponse, error) {
	up, cancel := context.WithCancel(ctx)
	peer, _ := ctx.Value(googlePeerKey{}).(net.Conn)
	stop := watchGooglePeer(peer, cancel)
	finish := func() { cancel(); stop() }
	r, err := call(up)
	if err != nil {
		finish()
	} else {
		r.Cancel = finish
	}
	return googleReply(r, err)
}
func RegisterGoogleRoutes(api huma.API, native usecase.GoogleNative, db *gorm.DB, cache *redis.Client) {
	g := huma.NewGroup(api, "/api/google/v1beta")
	g.UseMiddleware(googleMiddleware(middleware.GoogleAPIKeyMiddleware(db, cache)), func(c huma.Context, next func(huma.Context)) {
		next(huma.WithValue(c, googlePeerKey{}, humafiber.Unwrap(c).RequestCtx().Conn()))
	})
	lim := googleMiddleware(middleware.TokenBucketRateLimiterMiddleware(cache, "callProxyLLM", constant.CtxKeyAPIKeyID, constant.PeriodCallProxyLLM, constant.LimitCallProxyLLM))
	tok := googleMiddleware(middleware.TokenBucketTokenRateLimiterMiddleware(cache, "callProxyLLMToken", constant.CtxKeyAPIKeyID, constant.PeriodCallProxyLLMToken, constant.LimitCallProxyLLMToken))
	huma.Register(g, huma.Operation{OperationID: "googleCreateInteraction", Method: "POST", Path: "/interactions", MaxBodyBytes: constant.MaxLLMProxyBodyBytes, Middlewares: huma.Middlewares{lim, tok}}, func(ctx context.Context, in *googleCreate) (*huma.StreamResponse, error) {
		return googleForward(ctx, func(up context.Context) (*port.GoogleRelay, error) { return native.CreateInteraction(up, in.RawBody) })
	})
	huma.Register(g, huma.Operation{OperationID: "googleCountTokens", Method: "POST", Path: "/models/{action}", MaxBodyBytes: constant.MaxLLMProxyBodyBytes, Middlewares: huma.Middlewares{lim}}, func(ctx context.Context, in *googleCount) (*huma.StreamResponse, error) {
		alias, ok := strings.CutSuffix(in.Action, ":countTokens")
		if !ok || alias == "" {
			return googleError(404), nil
		}
		return googleForward(ctx, func(up context.Context) (*port.GoogleRelay, error) {
			return native.CountGoogleTokens(up, alias, in.RawBody)
		})
	})
	huma.Register(g, huma.Operation{OperationID: "googleListModels", Method: "GET", Path: proxyModelsPath}, func(ctx context.Context, in *googleList) (*huma.StreamResponse, error) {
		size := 50
		if in.PageSize != "" {
			v, e := strconv.Atoi(in.PageSize)
			if e != nil || v < 0 {
				return googleFailure(http.StatusBadRequest)
			}
			if v > 0 {
				size = min(v, 1000)
			}
		}
		cursor, e := base64.RawURLEncoding.DecodeString(in.PageToken)
		if e != nil {
			return googleFailure(http.StatusBadRequest)
		}
		a, e := native.GoogleAliases(ctx)
		if e != nil {
			return googleReply(nil, e)
		}
		idx := sort.Search(len(a), func(i int) bool { return a[i] > string(cursor) })
		stop := min(len(a), idx+size)
		p := googlePage{Models: make([]googleModel, 0, stop-idx)}
		for _, s := range a[idx:stop] {
			p.Models = append(p.Models, googleModel{Name: "models/" + s, DisplayName: s, Supported: []string{"countTokens"}})
		}
		if stop < len(a) {
			p.Next = base64.RawURLEncoding.EncodeToString([]byte(a[stop-1]))
		}
		b, e := sonic.Marshal(p)
		if e != nil {
			return googleFailure(http.StatusInternalServerError)
		}
		return &huma.StreamResponse{Body: func(c huma.Context) {
			c.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
			if _, err := c.BodyWriter().Write(b); err != nil {
				return
			}
		}}, nil
	})
}
