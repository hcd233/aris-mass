package modelsdev

import (
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/samber/lo"
)

// 各字段单独解码，避免不可靠的规格被当成用户主动清空。
func decodeSpec(raw sonic.NoCopyRawMessage) port.ModelSpec {
	var rec specRecord
	if sonic.Unmarshal(raw, &rec) != nil {
		rec = specRecord{}
	}
	var limit tokenLimits
	if sonic.Unmarshal(rec.Limit, &limit) != nil {
		limit = tokenLimits{}
	}
	spec := port.ModelSpec{
		ContextLength:   positiveLimit(limit.Context),
		MaxOutputTokens: positiveLimit(limit.Output),
		InputModalities: inputModes(rec.Modalities),
	}
	if spec.ContextLength == 0 {
		spec.SpecIssues = append(spec.SpecIssues, enum.PrefillContextLength)
	}
	if spec.MaxOutputTokens == 0 {
		spec.SpecIssues = append(spec.SpecIssues, enum.PrefillMaxOutputTokens)
	}
	if len(spec.InputModalities) == 0 {
		spec.SpecIssues = append(spec.SpecIssues, enum.PrefillCapabilities)
	}
	efforts, ok := reasoningEfforts(rec.Capabilities)
	if !ok {
		spec.SpecIssues = append(spec.SpecIssues, enum.PrefillReasoningEfforts)
	}
	spec.ReasoningEfforts = efforts
	return spec
}

const maxSafeInteger int64 = 1<<53 - 1

func positiveLimit(raw sonic.NoCopyRawMessage) int64 {
	var n int64
	if sonic.Unmarshal(raw, &n) != nil || n <= 0 || n > maxSafeInteger {
		return 0
	}
	return n
}

func inputModes(raw sonic.NoCopyRawMessage) []enum.InputModality {
	var m inputModalities
	if sonic.Unmarshal(raw, &m) != nil {
		return nil
	}
	modes := make(map[string]bool)
	for _, v := range m.Input {
		if v == pdfMIME {
			modes["pdf"] = true
			continue
		}
		base, _, _ := strings.Cut(v, "/")
		modes[base] = true
	}
	return lo.Filter(enum.InputModalities, func(v enum.InputModality, _ int) bool { return modes[v] })
}

func reasoningEfforts(raw sonic.NoCopyRawMessage) ([]enum.ReasoningEffort, bool) {
	var c modelCapabilities
	if sonic.Unmarshal(raw, &c) != nil || c.Reasoning.Supported == nil {
		return nil, false
	}
	if !*c.Reasoning.Supported || len(c.Reasoning.Effort) == 0 {
		return nil, true
	}
	var values []string
	if sonic.Unmarshal(c.Reasoning.Effort, &values) != nil || values == nil {
		return nil, false
	}
	efforts := lo.Filter(enum.ReasoningEfforts, func(e enum.ReasoningEffort, _ int) bool { return slices.Contains(values, e) })
	return efforts, len(values) == 0 || len(efforts) > 0
}

type specRecord struct {
	Limit        sonic.NoCopyRawMessage `json:"limit"`
	Modalities   sonic.NoCopyRawMessage `json:"modalities"`
	Capabilities sonic.NoCopyRawMessage `json:"capabilities"`
}

type tokenLimits struct {
	Context sonic.NoCopyRawMessage `json:"context"`
	Output  sonic.NoCopyRawMessage `json:"output"`
}

type inputModalities struct {
	Input []string `json:"input"`
}

type reasoningSupport struct {
	Supported *bool                  `json:"supported"`
	Effort    sonic.NoCopyRawMessage `json:"effort"`
}

type modelCapabilities struct {
	Reasoning reasoningSupport `json:"reasoning"`
}
