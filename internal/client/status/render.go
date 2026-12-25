package status

import (
	"cmp"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Render 将检查结果渲染为三节面板
func Render(w io.Writer, r *Report) error {
	indent := rowIndent
	lines := []string{i18n.Text(titleEN, titleZH), blankLine}

	lines = append(lines, ui.SectionTitle(i18n.Text(serverEN, serverZH)))
	switch {
	case !r.ConfigFound:
		lines = append(lines, indent+ui.CheckRowWarn(
			i18n.Text(notInitializedEN, notInitializedZH),
			i18n.Text(initHintEN, initHintZH),
		))
	case r.ServerOK:
		lines = append(lines, indent+ui.CheckRowOK(ui.ServerOrigin(r.Host), ui.Reachable(r.ServerLatency)))
	default:
		lines = append(lines, indent+ui.CheckRowFail(ui.ServerOrigin(r.Host), cmp.Or(r.serverDetail, r.ServerErr)))
	}

	lines = append(lines, ui.SectionTitle(i18n.Text(authEN, authZH)))
	switch {
	case !r.ConfigFound:
		lines = append(lines, indent+ui.CheckRowWarn(i18n.Text(notConfiguredEN, notConfiguredZH), noDetail))
	case r.AuthOK:
		lines = append(lines, indent+ui.CheckRowOK(i18n.Text(keyValidEN, keyValidZH), r.AuthMaskedKey))
	default:
		lines = append(lines, indent+ui.CheckRowFail(i18n.Text(keyInvalidEN, keyInvalidZH), cmp.Or(r.authDetail, r.AuthErr)))
	}

	lines = append(lines, ui.SectionTitle(i18n.Text(providersEN, providersZH)))
	separator := i18n.Text(listSeparatorEN, listSeparatorZH)
	label := i18n.Text(providerLabelEN, providerLabelZH)
	if len(r.ProvidersFound) > emptyProviderList {
		detail := strings.Join(r.ProvidersFound, separator)
		if len(r.ProvidersMissing) > emptyProviderList {
			detail += i18n.Text(missingEN, missingZH) + strings.Join(r.ProvidersMissing, separator)
			lines = append(lines, indent+ui.CheckRowWarn(label, detail))
		} else {
			lines = append(lines, indent+ui.CheckRowOK(label, detail))
		}
	} else {
		lines = append(lines, indent+ui.CheckRowWarn(label, i18n.Text(noneFoundEN, noneFoundZH)))
	}

	_, err := fmt.Fprintln(w, strings.Join(lines, lineBreak))
	return err
}

// RenderJSON 将检查结果渲染为机器可读 JSON（--json）
func RenderJSON(w io.Writer, r *Report) error {
	data, err := sonic.MarshalIndent(newJSONReport(r), jsonPrefix, jsonIndent)
	if err != nil {
		return ierr.New(ierr.ErrDTOMarshal, encodeDiagnostic)
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

type jsonReport struct {
	ConfigFound      bool     `json:"configFound"`
	Host             string   `json:"host,omitempty"`
	ServerOK         bool     `json:"serverOk"`
	ServerLatencyMs  int64    `json:"serverLatencyMs,omitempty"`
	ServerErr        string   `json:"serverErr,omitempty"`
	AuthOK           bool     `json:"authOk"`
	AuthMaskedKey    string   `json:"authMaskedKey,omitempty"`
	AuthErr          string   `json:"authErr,omitempty"`
	ProvidersFound   []string `json:"providersFound,omitempty"`
	ProvidersMissing []string `json:"providersMissing,omitempty"`
}

// 正常地址原样保留，包括配置的服务路径；只为 JSON 投影去掉凭据、查询和片段。
func jsonHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == absentHost {
		return absentHost
	}
	if parsed.User == nil && !strings.ContainsAny(raw, hostSuffixes) {
		return raw
	}
	safe := url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: parsed.Path, RawPath: parsed.RawPath}
	return safe.String()
}

func newJSONReport(r *Report) *jsonReport {
	return &jsonReport{
		ConfigFound:      r.ConfigFound,
		Host:             jsonHost(r.Host),
		ServerOK:         r.ServerOK,
		ServerLatencyMs:  r.ServerLatency.Milliseconds(),
		ServerErr:        r.ServerErr,
		AuthOK:           r.AuthOK,
		AuthMaskedKey:    r.AuthMaskedKey,
		AuthErr:          r.AuthErr,
		ProvidersFound:   r.ProvidersFound,
		ProvidersMissing: r.ProvidersMissing,
	}
}
