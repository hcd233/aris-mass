package model

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// 仅处理展示文本；写入配置的模型 ID 不做截断或改写。
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, s)
}

func protocolName(p string) string {
	switch p {
	case clientModelAPIOpenAI:
		return labelChat
	case apiResponses:
		return labelResponses
	case apiMessages:
		return labelMessages
	default:
		return labelKeepEach
	}
}

func endpoint(p string) string {
	switch p {
	case clientModelAPIOpenAI:
		return constant.OpenAIProxyPrefix + "/chat/completions"
	case apiResponses:
		return constant.OpenAIProxyPrefix + "/responses"
	case apiMessages:
		return constant.AnthropicProxyPrefix + "/messages"
	default:
		return ""
	}
}

func compactTokens(n int) string {
	switch {
	case n <= 0:
		return unknownSize
	case n%clientModelOneMContext == 0:
		return strconv.Itoa(n/clientModelOneMContext) + "M"
	case n%tokenThousands == 0:
		return strconv.Itoa(n/tokenThousands) + "K"
	default:
		return strconv.Itoa(n)
	}
}

func (w *Wizard) window() int { return max(1, min(10, w.height-7)) }

func (w *Wizard) list(count, focus int, row func(int) string) []string {
	lines := []string{}
	size := w.window()
	start := max(0, min(focus-size/2, count-size))
	for i := start; i < min(count, start+size); i++ {
		text := row(i)
		if i == focus {
			text = ui.Prompt("❯ " + text)
		} else {
			text = "  " + text
		}
		lines = append(lines, text)
	}
	return lines
}

func (w *Wizard) stepLine() string {
	steps := []string{ui.Prompt(stepModels), ui.Hint(stepHarness), ui.Hint(stepProtocol)}
	if w.page >= harnessStage {
		steps[0] = ui.Success(fmt.Sprintf(modelsDoneFormat, len(w.checked)))
		steps[1] = ui.Prompt(stepHarness)
	}
	if w.page >= connectionStage {
		steps[1] = ui.Success("✓ " + w.targets[w.target].Label())
		steps[2] = ui.Prompt(stepProtocol)
	}
	switch w.page {
	case connectionStage:
		steps[2] = ui.Prompt(stepProvider)
	case reviewStage:
		steps[2] = ui.Warning(stepReview)
	}
	joined := strings.Join(steps, ui.Hint(stepSeparator))
	if lipgloss.Width(joined) > w.width {
		return steps[min(w.page-1, 2)]
	}
	return joined
}

func (w *Wizard) View() string {
	if w.page == finishedStage {
		return ""
	}
	title := ui.Prompt(brandTitle) + exportTitle
	lines := []string{title, w.stepLine(), ""}
	var body []string
	var detail, keys string
	switch w.page {
	case modelsStage:
		body, detail, keys = w.modelView()
	case harnessStage:
		body, detail, keys = w.harnessView()
	case connectionStage:
		body, detail, keys = w.connectionView()
	case protocolStage:
		body, detail, keys = w.protocolView()
	case reviewStage:
		rows := w.reviewLines()
		start := max(0, min(w.scroll, len(rows)-w.window()))
		end := min(len(rows), start+w.window())
		body = rows[start:end]
		detail = ui.Warning(reviewPrompt)
		keys = reviewKeys
		if len(rows) > w.window() {
			keys += fmt.Sprintf(scrollFormat, end, len(rows))
		}
	}
	if w.notice != "" {
		detail = ui.Warning("! " + w.notice)
	}
	lines = w.frame(lines, body, detail, keys)
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, w.width, ellipsis)
	}
	return strings.Join(lines, "\n")
}

// 先省去装饰与标题，避免在短终端里裁掉正在操作的行。
func (w *Wizard) frame(header, body []string, detail, keys string) []string {
	if w.height <= 7 {
		if w.page == modelsStage && len(body) > 2 {
			body = append(body[:1], body[2:]...)
		}
		if w.page == protocolStage && len(body) > 2 {
			body = body[:2]
		}
		if len(body)+2 > w.height {
			body = body[len(body)-1:]
		}
		body = append(body, detail, ui.Hint(keys))
		return body[:min(w.height, len(body))]
	}
	footer := []string{detail, ui.Hint(strings.Repeat(ruleGlyph, min(w.width, defaultWidth))), ui.Hint(keys)}
	free := max(0, w.height-len(body)-len(footer))
	if free < len(header) {
		header = header[:free]
	}
	header = append(header, body...)
	return append(header, footer...)
}

func (w *Wizard) modelView() (content []string, hint, shortcuts string) {
	query := w.filter
	if w.searching {
		query += caret
	} else if query == "" {
		query = filterPlaceholder
	}
	count := fmt.Sprintf(selectedFormat, len(w.checked))
	query = ansi.Truncate(query, max(1, w.width-len(count)-5), ellipsis)
	lines := []string{ui.Prompt(filterPrefix) + query + strings.Repeat(" ", max(1, w.width-len(count)-lipgloss.Width(query)-2)) + ui.Success(count)}
	help := modelsHelp
	if w.width < fullHelpWidth {
		help = compactHelp
	}
	if w.searching {
		help = filterHelp
	}
	if len(w.visible) == 0 {
		return append(lines, emptyMatches), ui.Hint(emptyHelp), help
	}
	columns := min(2, max(0, (w.width-24)/10))
	nameWidth := max(1, w.width-6-columns*10)
	format := func(alias, ctx, out string) string {
		name := ansi.Truncate(plain(alias), nameWidth, ellipsis)
		name += strings.Repeat(" ", max(0, nameWidth-lipgloss.Width(name)))
		if columns > 0 {
			name += fmt.Sprintf(columnFormat, ctx)
		}
		if columns > 1 {
			name += fmt.Sprintf(columnFormat, out)
		}
		return name
	}
	lines = append(lines, ui.Hint("      "+format(columnModel, columnContext, columnOutput)))
	rows := w.list(len(w.visible), w.focus, func(i int) string {
		m := w.models[w.visible[i]]
		check := "[ ] "
		if w.checked[m.Alias] {
			check = ui.Success("[✓] ")
		}
		return check + format(m.Alias, compactTokens(m.ContextLength), compactTokens(m.MaxOutputTokens))
	})
	m := w.models[w.visible[w.focus]]
	detail := "↳ " + m.UpstreamModel
	if len(m.Capabilities) > 0 {
		detail += " · " + strings.Join(m.Capabilities, listSeparator)
	}
	if columns < 2 {
		detail += " · out " + compactTokens(m.MaxOutputTokens)
	}
	return append(lines, rows...), ui.Hint(plain(detail)), help
}

func (w *Wizard) harnessView() (content []string, hint, shortcuts string) {
	list := w.list(len(w.targets), w.target, func(i int) string {
		target := w.targets[i]
		options := Connection{key: target.Key()}.protocols()
		if len(options) == 1 {
			return target.Label() + ui.Hint(" · fixed: "+protocolName(options[0]))
		}
		return target.Label()
	})
	options := Connection{key: w.targets[w.target].Key()}.protocols()
	action := actionNext
	if len(options) == 1 {
		action = actionExport
	}
	return append([]string{harnessPrompt}, list...), "", selectKeys + action
}

func (w *Wizard) path(path string) string {
	if rel, ok := strings.CutPrefix(path, w.home+string(filepath.Separator)); ok {
		return "~/" + plain(rel)
	}
	return plain(path)
}

func (w *Wizard) connectionView() (content []string, hint, shortcuts string) {
	choices := w.groups[w.group]
	rows := w.list(len(choices), w.choice, func(i int) string {
		c := choices[i]
		return plain(c.ID) + " · " + protocolName(c.Current)
	})
	return append([]string{providerPrompt + w.path(choices[0].Path)}, rows...), ui.Warning(choiceHint), providerKeys
}

func (w *Wizard) protocolView() (content []string, hint, shortcuts string) {
	first := w.plan.Connections[0]
	chosen := w.options[w.protocol]
	multiple := w.options[0] == ""
	rows := w.list(len(w.options), w.protocol, func(i int) string {
		p := w.options[i]
		text := protocolName(p)
		switch {
		case multiple && p == "" || !multiple && p == first.Current:
			text += currentMark
		case !multiple && first.Current == "" && i == 0:
			text += defaultMark
		}
		return text
	})
	lines := append([]string{protocolPrompt}, rows...)
	action := actionExport
	for _, c := range w.plan.Connections {
		id := plain(c.ID)
		if c.key == clientModelTargetQoder && c.Current == "" {
			id = newProviderLabel
		}
		label := id + " · " + w.path(c.Path)
		if multiple {
			label = w.path(c.Path) + " · " + protocolName(c.Changes(w.plan.Models, "").Protocol)
		}
		lines = append(lines, ui.Hint(label))
		if c.Changes(w.plan.Models, chosen).NeedsReview() {
			action = actionReview
		}
	}
	detail := ""
	if chosen != "" {
		detail = ui.Prompt("POST " + endpoint(chosen))
	}
	return lines, detail, selectKeys + action
}

func (w *Wizard) reviewLines() []string {
	rows := []string{fmt.Sprintf(selectedFormat, len(w.plan.Models))}
	for _, c := range w.plan.Connections {
		change := c.Changes(w.plan.Models, w.plan.Protocol)
		if !change.NeedsReview() {
			continue
		}
		rows = append(rows, plain(c.ID)+" · "+w.path(c.Path))
		if change.switched {
			rows = append(rows, "− "+protocolName(c.Current), "+ "+protocolName(change.Protocol), fmt.Sprintf(affectedFormat, len(change.Affected)))
		}
		for _, id := range change.Affected {
			rows = append(rows, "  · "+plain(id))
		}
		if len(change.Removed) > 0 {
			rows = append(rows, ui.Warning(fmt.Sprintf(removedFormat, len(change.Removed))))
		}
		for _, id := range change.Removed {
			rows = append(rows, "  − "+plain(id))
		}
	}
	return rows
}
