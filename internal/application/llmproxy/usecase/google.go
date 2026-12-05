package usecase

import (
	"context"
	"errors"
	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto/schema"
	"github.com/hcd233/aris-mass/internal/util"
	"sort"
	"strings"
)

const (
	googleFileSearch         = "file_search"
	googlePreviousID         = "previousinteractionid"
	googleContinuation       = "continuationtoken"
	googleWebhookConfig      = "webhookconfig"
	googleWebhookURI         = "webhookuri"
	googleWebhook            = "webhook"
	googleAgent              = "agent"
	googleAgentConfig        = "agentconfig"
	googleEnvironment        = "environment"
	googleEnvironmentID      = "environmentid"
	googleBackground         = "background"
	googleFalse              = "false"
	googleCountRequest       = "generateContentRequest"
	googleCountRequestSnake  = "generate_content_request"
	googleModelPrefix        = "models/"
	googleCachedContent      = "cachedContent"
	googleCachedContentSnake = "cached_content"
)

type GoogleProxyPort interface {
	ForwardInteraction(context.Context, vo.UpstreamEndpoint, []byte) (*port.GoogleRelay, error)
	ForwardGoogleCount(context.Context, vo.UpstreamEndpoint, []byte) (*port.GoogleRelay, error)
}
type GoogleNative interface {
	CreateInteraction(context.Context, []byte) (*port.GoogleRelay, error)
	CountGoogleTokens(context.Context, string, []byte) (*port.GoogleRelay, error)
	GoogleAliases(context.Context) ([]string, error)
}
type googleNative struct {
	resolver service.EndpointResolver
	proxy    GoogleProxyPort
	repo     llmproxy.EndpointReadRepository
	submit   TaskSubmitter
}

func NewGoogleNative(r service.EndpointResolver, p GoogleProxyPort, repo llmproxy.EndpointReadRepository, s TaskSubmitter) GoogleNative {
	return &googleNative{r, p, repo, s}
}

type googleToolRef struct {
	Type       string         `json:"type"`
	FileSearch schema.RawJSON `json:"fileSearch"`
}

func parseGoogle(body []byte) (map[string]schema.RawJSON, error) {
	var m map[string]schema.RawJSON
	if sonic.Unmarshal(body, &m) != nil || m == nil {
		return nil, ierr.New(ierr.ErrBadRequest, "expected a JSON object")
	}
	return m, nil
}
func googleString(raw schema.RawJSON) string {
	var s string
	if sonic.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}
func (u *googleNative) candidate(ctx context.Context, alias string) (service.Candidate, error) {
	var zero service.Candidate
	uid := util.CtxValueUint(ctx, constant.CtxKeyUserID)
	if uid == 0 {
		return zero, ierr.ErrUnauthorized
	}
	if alias == "" {
		return zero, ierr.ErrBadRequest
	}
	c, err := u.resolver.ResolveCandidates(ctx, uid, vo.EndpointAlias(alias), (*aggregate.Endpoint).SupportGoogleInteraction)
	if err != nil {
		return zero, err
	}
	if len(c) == 0 {
		return zero, ierr.ErrDataNotExists
	}
	return c[0], nil
}
func googleUpstream(c service.Candidate) vo.UpstreamEndpoint {
	return vo.UpstreamEndpoint{Model: c.Model.UpstreamModel(), BaseURL: c.Endpoint.GoogleBaseURL(), APIKey: c.Endpoint.APIKey(), AuthType: c.Endpoint.AuthType(), EndpointID: c.Endpoint.AggregateID()}
}
func (u *googleNative) CreateInteraction(ctx context.Context, body []byte) (*port.GoogleRelay, error) {
	m, err := parseGoogle(body)
	if err != nil {
		return nil, err
	}
	if raw := m["tools"]; raw != nil {
		var tools []googleToolRef
		if sonic.Unmarshal(raw, &tools) != nil {
			return nil, ierr.ErrBadRequest
		}
		for _, tool := range tools {
			if tool.Type == googleFileSearch || tool.FileSearch != nil {
				return nil, ierr.New(ierr.ErrBadRequest, "tenant-bound file search is not supported")
			}
		}
	}
	for key, v := range m {
		switch strings.ToLower(strings.ReplaceAll(key, "_", "")) {
		case googlePreviousID, googleContinuation, googleWebhookConfig, googleWebhookURI, googleWebhook, googleAgent, googleAgentConfig, googleEnvironment, googleEnvironmentID:
			return nil, ierr.New(ierr.ErrBadRequest, "stateful or agent interactions are not supported")
		case googleBackground:
			if string(v) != googleFalse {
				return nil, ierr.New(ierr.ErrBadRequest, "background interactions are not supported")
			}
		}
	}
	alias := googleString(m["model"])
	if alias == "" {
		return nil, ierr.ErrBadRequest
	}
	c, err := u.candidate(ctx, alias)
	if err != nil {
		return nil, err
	}
	ep := googleUpstream(c)
	m["model"], err = sonic.Marshal(ep.Model)
	if err != nil {
		return nil, err
	}
	body, err = sonic.Marshal(m)
	if err != nil {
		return nil, err
	}
	return u.interaction(ctx, c, ep, body)
}
func (u *googleNative) CountGoogleTokens(ctx context.Context, alias string, body []byte) (*port.GoogleRelay, error) {
	m, err := parseGoogle(body)
	if err != nil {
		return nil, err
	}
	field, nested, err := googleCountModel(m, alias)
	if err != nil {
		return nil, err
	}
	c, err := u.candidate(ctx, alias)
	if err != nil {
		return nil, err
	}
	ep := googleUpstream(c)
	if nested != nil {
		nested["model"], err = sonic.Marshal(googleModelPrefix + ep.Model)
		if err != nil {
			return nil, err
		}
		m[field], err = sonic.Marshal(nested)
		if err != nil {
			return nil, err
		}
		body, err = sonic.Marshal(m)
		if err != nil {
			return nil, err
		}
	}
	return u.proxy.ForwardGoogleCount(ctx, ep, body)
}

// 计数 API 可在请求体里再声明一次模型；必须与路径别名一致。
func googleCountModel(m map[string]schema.RawJSON, alias string) (field string, nested map[string]schema.RawJSON, err error) {
	for _, key := range []string{googleCountRequest, googleCountRequestSnake} {
		if _, ok := m[key]; !ok {
			continue
		}
		if field != "" {
			return "", nil, ierr.ErrBadRequest
		}
		field = key
	}
	if field == "" {
		return "", nil, nil
	}
	nested, err = parseGoogle(m[field])
	if err != nil {
		return "", nil, err
	}
	if raw, ok := nested["model"]; ok && strings.TrimPrefix(googleString(raw), googleModelPrefix) != alias {
		return "", nil, ierr.ErrBadRequest
	}
	for _, key := range []string{googleCachedContent, googleCachedContentSnake} {
		if _, ok := nested[key]; ok {
			return "", nil, ierr.ErrBadRequest
		}
	}
	return field, nested, nil
}
func (u *googleNative) GoogleAliases(ctx context.Context) ([]string, error) {
	uid := util.CtxValueUint(ctx, constant.CtxKeyUserID)
	if uid == 0 {
		return nil, ierr.ErrUnauthorized
	}
	all, err := u.repo.ListAliases(ctx, uid)
	if err != nil {
		return nil, err
	}
	visible := []string{}
	for _, a := range all {
		_, err = u.candidate(ctx, a.Alias)
		if errors.Is(err, ierr.ErrDataNotExists) {
			continue
		}
		if err != nil {
			return nil, err
		}
		visible = append(visible, a.Alias)
	}
	sort.Strings(visible)
	return visible, nil
}
