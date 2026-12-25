package codex

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type moderation struct {
	Display struct {
		Mode string `json:"mode"`
	} `json:"display"`
}

type visibility struct {
	Moderation *moderation `json:"moderation"`
	Hidden     bool        `json:"hidden"`
	Redacted   bool        `json:"redacted"`
}

type part struct {
	visibility
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	visibility
	Content []part `json:"content"`
	IsError bool   `json:"isError"`
}

type changeKind struct {
	Type string `json:"type"`
}

// content 只在 userMessage 上解码；不要将 reasoning.content 或其他原生对象当成可见文字。
type item struct {
	Type        string                 `json:"type"`
	ID          string                 `json:"id"`
	Text        string                 `json:"text"`
	StartedAtMS int64                  `json:"startedAtMs"`
	Content     sonic.NoCopyRawMessage `json:"content"`
	visibility
	Summary      []string               `json:"summary"`
	Status       string                 `json:"status"`
	Command      string                 `json:"command"`
	Output       *string                `json:"aggregatedOutput"`
	ExitCode     *int                   `json:"exitCode"`
	Tool         string                 `json:"tool"`
	Arguments    sonic.NoCopyRawMessage `json:"arguments"`
	Result       sonic.NoCopyRawMessage `json:"result"`
	Error        sonic.NoCopyRawMessage `json:"error"`
	Success      *bool                  `json:"success"`
	ContentItems []part                 `json:"contentItems"`
	Path         string                 `json:"path"`
	Query        string                 `json:"query"`
	Action       struct {
		Type    string   `json:"type"`
		Query   string   `json:"query"`
		Queries []string `json:"queries"`
		Pattern string   `json:"pattern"`
		URL     string   `json:"url"`
	} `json:"action"`
	Changes []struct {
		visibility
		Path string                 `json:"path"`
		Kind sonic.NoCopyRawMessage `json:"kind"`
		Diff string                 `json:"diff"`
	} `json:"changes"`
}

func (i visibility) hidden() bool {
	return i.Hidden || i.Redacted || i.Moderation != nil && i.Moderation.Display.Mode != show
}

func (i item) parts(scope, cwd string, starting bool) []wire.Part {
	if i.hidden() || strings.TrimSpace(i.ID) == emptyField {
		return nil
	}
	id := native.VisibleID(scope, i.ID)
	switch i.Type {
	case agentMessage:
		if strings.TrimSpace(i.Text) == emptyField {
			return nil
		}
		return []wire.Part{{Type: enum.AgentPartText, ID: id, Text: i.Text}}
	case reasoning:
		return summaryParts(id, i.Summary)
	}
	p := wire.Part{Type: enum.AgentPartTool, ID: id, CallID: native.VisibleID(id, enum.AgentPartTool), Name: i.Type}
	p.Phase = i.phase(starting)
	switch i.Type {
	case commandExecution:
		if i.Command == emptyField && i.Status == emptyField && i.Output == nil {
			return nil
		}
		p.Input, p.Output = nonEmpty(i.Command), i.Output
	case mcpToolCall, dynamicToolCall:
		p.Name = i.Tool
		p.Input, p.Redacted = arguments(i.Arguments)
		if p.Phase != toolStarted {
			i.setToolOutput(&p)
		}
	case fileChange:
		p.Input, p.Output = i.fileDetails(cwd)
	case webSearch:
		p.Input = i.searchInput()
		var text string
		if len(i.Result) != noBytes && i.Result[firstByte] == '"' && sonic.Unmarshal(i.Result, &text) == nil {
			p.Output = &text
		}
	case collabToolCall:
		p.Name = i.Tool
	case imageView:
		name := filepath.Base(strings.ReplaceAll(i.Path, windowsSeparator, pathSeparator))
		if filepath.IsLocal(name) && name != currentDirectory && !native.HasBinaryDetail(i.Path) {
			p.Input = &name
		}
	default:
		// 未知工具只接受明确的调用标记和状态，不能从任意系统记录猜测工具或投影参数。
		if !strings.HasSuffix(i.Type, toolCallSuffix) || !knownToolStatus(i.Status) {
			return nil
		}
		p.Name = i.Tool
	}
	// 原生聚合结果和本机缓冲后补齐的结果遵守同一限制。
	if p.Output != nil && native.HasBinaryDetail(*p.Output) {
		p.Output, p.Redacted = nil, true
	}
	// 不让不合法的原生名称使整页历史不可读。
	safe, err := native.SafePart(p)
	if err != nil {
		return nil
	}
	return []wire.Part{safe}
}

func summaryParts(id string, sections []string) []wire.Part {
	// 分段边界可能位于凭据中间。仅在合并后识别到敏感内容时，使用整体清洗后的摘要。
	if len(sections) > singlePart {
		if text, hidden, cut := native.SafeDetailBlocks(sections); hidden {
			return []wire.Part{{ID: id, Type: enum.AgentPartReasoning, Text: text, Summary: true, Truncated: cut}}
		}
	}
	parts := []wire.Part{}
	for n, summary := range sections {
		if strings.TrimSpace(summary) != emptyField {
			parts = append(parts, wire.Part{
				Type: enum.AgentPartReasoning, ID: native.VisibleID(id, strconv.Itoa(n)), Text: summary, Summary: true,
			})
		}
	}
	return parts
}

func knownToolStatus(status string) bool {
	switch status {
	case inProgress, completed, succeeded, toolFailed, interrupted, declined, canceled:
		return true
	}
	return false
}

func (i item) phase(starting bool) string {
	if starting || i.Status == inProgress {
		return toolStarted
	}
	failure := i.Success != nil && !*i.Success || i.ExitCode != nil && *i.ExitCode != exitSuccess
	if failure || len(i.Error) > noBytes && string(i.Error) != jsonNull {
		return toolFailed
	}
	switch i.Status {
	case completed, succeeded, emptyField:
		return toolFinished
	case toolFailed, interrupted, declined, canceled:
		return toolFailed
	default:
		return toolStarted
	}
}

func nonEmpty(value string) *string {
	if value == emptyField {
		return nil
	}
	return &value
}

func (i item) setToolOutput(p *wire.Part) {
	content := i.ContentItems
	if i.Type == mcpToolCall {
		var result toolResult
		if sonic.Unmarshal(i.Result, &result) != nil || result.hidden() {
			return
		}
		if result.IsError {
			p.Phase = toolFailed
		}
		content = result.Content
	}
	texts := []string{}
	for _, block := range content {
		isText := block.Type == textType || i.Type == dynamicToolCall && block.Type == inputText
		// 不可见块可能包含凭据前缀，后续无标记的尾片也不能单独公开。
		if !isText || block.hidden() || native.HasBinaryDetail(block.Text) {
			p.Redacted = true
			break
		}
		texts = append(texts, block.Text)
	}
	if len(texts) == emptyList {
		return
	}
	value, hidden, cut := native.SafeDetailBlocks(texts)
	p.Output = &value
	p.Redacted = p.Redacted || hidden
	p.Truncated = p.Truncated || cut
}

func (i item) fileDetails(cwd string) (input, output *string) {
	paths, diffs := []string{}, []string{}
	for _, change := range i.Changes {
		if change.hidden() {
			continue
		}
		path := change.Path
		if filepath.IsAbs(path) {
			rel, err := filepath.Rel(cwd, path)
			if err != nil {
				continue
			}
			path = rel
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == currentDirectory {
			continue
		}
		var kind changeKind
		if sonic.Unmarshal(change.Kind, &kind) != nil && sonic.Unmarshal(change.Kind, &kind.Type) != nil {
			continue
		}
		switch kind.Type {
		case changeAdd, changeDelete, changeUpdate:
			paths = append(paths, kind.Type+changeSeparator+filepath.Clean(path))
			if change.Diff != emptyField && !native.HasBinaryDetail(change.Diff) {
				diffs = append(diffs, strings.ReplaceAll(change.Diff, cwd+pathSeparator, emptyField))
			}
		}
	}
	return nonEmpty(strings.Join(paths, detailSeparator)), nonEmpty(strings.Join(diffs, detailSeparator))
}

func (i item) searchInput() *string {
	parts := []string{}
	switch i.Action.Type {
	case search, openPage, findInPage:
		parts = append(parts, i.Action.Type)
	}
	if i.Query != emptyField {
		parts = append(parts, i.Query)
	} else if i.Action.Query != emptyField {
		parts = append(parts, i.Action.Query)
	} else {
		parts = append(parts, i.Action.Queries...)
	}
	if i.Action.Type == openPage || i.Action.Type == findInPage {
		if u, err := url.Parse(i.Action.URL); err == nil && u.Host != emptyField && (u.Scheme == schemeHTTP || u.Scheme == schemeHTTPS) {
			parts = append(parts, u.Host+u.EscapedPath())
		}
	}
	if i.Action.Pattern != emptyField {
		parts = append(parts, i.Action.Pattern)
	}
	return nonEmpty(strings.Join(parts, detailSeparator))
}
