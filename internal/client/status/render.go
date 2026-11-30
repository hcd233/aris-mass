package status

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Render 将检查结果渲染为三节面板
func Render(w io.Writer, r *Report) error {
	indent := clientUIRowIndent
	lines := []string{clientUIStatusTitle, ""}

	lines = append(lines, ui.SectionTitle(clientUISectionServer))
	switch {
	case !r.ConfigFound:
		lines = append(lines, indent+ui.CheckRowWarn(clientUIStatusNotInitialized, clientUIStatusRunInitHint))
	case r.ServerOK:
		lines = append(lines, indent+ui.CheckRowOK(r.Host, fmt.Sprintf(constant.ArisClientReachableFormat, r.ServerLatency.Round(time.Millisecond))))
	default:
		lines = append(lines, indent+ui.CheckRowFail(r.Host, r.ServerErr))
	}

	lines = append(lines, ui.SectionTitle(clientUISectionAuth))
	switch {
	case !r.ConfigFound:
		lines = append(lines, indent+ui.CheckRowWarn(clientUIStatusNotConfigured, ""))
	case r.AuthOK:
		lines = append(lines, indent+ui.CheckRowOK(clientUIStatusKeyValid, r.AuthMaskedKey))
	default:
		lines = append(lines, indent+ui.CheckRowFail(clientUIStatusKeyInvalid, r.AuthErr))
	}

	lines = append(lines, ui.SectionTitle(clientUISectionProviders))
	if len(r.ProvidersFound) > 0 {
		detail := strings.Join(r.ProvidersFound, clientUISeparatorComma)
		if len(r.ProvidersMissing) > 0 {
			lines = append(lines, indent+ui.CheckRowWarn(clientUIStatusProvidersLabel, detail+clientUIStatusProvidersMissingPrefix+strings.Join(r.ProvidersMissing, clientUISeparatorComma)))
		} else {
			lines = append(lines, indent+ui.CheckRowOK(clientUIStatusProvidersLabel, detail))
		}
	} else {
		lines = append(lines, indent+ui.CheckRowWarn(clientUIStatusProvidersLabel, clientUIStatusProvidersNoneHint))
	}

	_, err := fmt.Fprintln(w, strings.Join(lines, "\n")) //nolint:errcheck // best-effort stdout
	return err
}

// RenderJSON 将检查结果渲染为机器可读 JSON（--json）
func RenderJSON(w io.Writer, r *Report) error {
	data, err := sonic.MarshalIndent(newJSONReport(r), "", arisClientJSONIndent)
	if err != nil {
		return ierr.Wrap(ierr.ErrDTOMarshal, err, "encode status report")
	}
	_, err = fmt.Fprintln(w, string(data)) //nolint:errcheck // best-effort stdout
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

func newJSONReport(r *Report) *jsonReport {
	return &jsonReport{
		ConfigFound:      r.ConfigFound,
		Host:             r.Host,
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
