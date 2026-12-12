package transport

import (
	"bytes"
	"context"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"net/http"
	"regexp"
	"strings"
)

const googleInteractionsPath = "/interactions"

type googleProxy struct {
	tracker *inflight.Tracker
	guard   *EndpointGuard
}

func NewGoogleProxy(t *inflight.Tracker, g *EndpointGuard) usecase.GoogleProxyPort {
	return &googleProxy{t, g}
}
func (p *googleProxy) ForwardInteraction(ctx context.Context, ep vo.UpstreamEndpoint, body []byte) (*port.GoogleRelay, error) {
	relay, err := p.send(ctx, ep, googleInteractionsPath, body)
	return relay, err
}

var googleModelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (p *googleProxy) ForwardGoogleCount(ctx context.Context, ep vo.UpstreamEndpoint, body []byte) (*port.GoogleRelay, error) {
	if !googleModelID.MatchString(ep.Model) {
		return nil, ierr.New(ierr.ErrBadRequest, "invalid Google model ID")
	}
	return p.send(ctx, ep, "/models/"+ep.Model+":countTokens", body)
}
func (p *googleProxy) send(ctx context.Context, ep vo.UpstreamEndpoint, path string, body []byte) (*port.GoogleRelay, error) {
	if !p.tracker.TrackRequest(ctx) {
		return nil, ierr.New(ierr.ErrProxyRequest, "gateway draining")
	}
	ctx, cancel := p.tracker.CancelOnDrain(ctx)
	finish := func() { cancel(); p.tracker.Untrack() }
	lease, err := p.guard.Allow(ctx, ep)
	if err != nil {
		finish()
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(ep.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		lease.Done(true)
		finish()
		return nil, ierr.New(ierr.ErrProxyRequest, "invalid Google endpoint")
	}
	req.Header.Set(constant.HTTPHeaderGoogleAPIKey, ep.APIKey)
	req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	req.Header.Set(constant.HTTPHeaderAccept, constant.HTTPContentTypeJSON+", "+constant.HTTPContentTypeEventStream)
	// Never send endpoint credentials to a redirect target, or replay creation after a response.
	shared := httpclient.GetHTTPClient()
	client := http.Client{Transport: shared.Transport, Timeout: shared.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req) //nolint:bodyclose // 调用方取得 GoogleRelay.Body 所有权，在流收尾时关闭响应并释放租约。
	if err != nil {
		lease.Done(ctx.Err() != nil)
		finish()
		return nil, ierr.New(ierr.ErrProxyRequest, "Google upstream connection failed")
	}
	b := p.guard.BindLease(resp.Body, lease, resp.StatusCode < http.StatusInternalServerError)
	return &port.GoogleRelay{Status: resp.StatusCode, ContentType: resp.Header.Get(constant.HTTPHeaderContentType), Body: newDrainCancelBody(b, finish)}, nil
}
