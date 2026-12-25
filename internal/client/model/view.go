package model

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// 仅处理展示文本；写入配置的模型 ID 不做截断或改写。
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return dropRune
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
		return i18n.Text(labelKeepEachEN, labelKeepEachZH)
	}
}

func endpoint(p string) string {
	switch p {
	case clientModelAPIOpenAI:
		return constant.OpenAIProxyPrefix + constant.UpstreamPathOpenAIChatCompletions
	case apiResponses:
		return constant.OpenAIProxyPrefix + constant.UpstreamPathOpenAIResponses
	case apiMessages:
		return constant.AnthropicProxyPrefix + constant.UpstreamPathAnthropicMessages
	default:
		return emptyText
	}
}

func compactTokens(n int) string {
	switch {
	case n <= missingLimit:
		return unknownSize
	case n%clientModelOneMContext == exactMultiple:
		return strconv.Itoa(n/clientModelOneMContext) + millionSuffix
	case n%tokenThousands == exactMultiple:
		return strconv.Itoa(n/tokenThousands) + thousandSuffix
	default:
		return strconv.Itoa(n)
	}
}

func (w *Wizard) window() int { return max(minDimension, min(maxListRows, w.height-frameRows)) }

func (w *Wizard) list(count, focus int, row func(int) string) []string {
	lines := []string{}
	size := w.window()
	start := max(firstIndex, min(focus-size/centerDivisor, count-size))
	for i := start; i < min(count, start+size); i++ {
		text := row(i)
		if i == focus {
			text = ui.Prompt(cursorPrefix + text)
		} else {
			text = rowIndent + text
		}
		lines = append(lines, text)
	}
	return lines
}

func (w *Wizard) stepLine() string {
	harness := i18n.Text(stepHarnessEN, stepHarnessZH)
	protocol := i18n.Text(stepProtocolEN, stepProtocolZH)
	steps := []string{ui.Prompt(i18n.Text(stepModelsEN, stepModelsZH)), ui.Hint(harness), ui.Hint(protocol)}
	if w.page >= harnessStage {
		steps[modelsStepIndex] = ui.Success(fmt.Sprintf(i18n.Text(modelsDoneFormatEN, modelsDoneFormatZH), len(w.checked)))
		steps[harnessStepIndex] = ui.Prompt(harness)
	}
	if w.page >= connectionStage {
		steps[harnessStepIndex] = ui.Success(successPrefix + w.targets[w.target].Label())
		steps[protocolStepIndex] = ui.Prompt(protocol)
	}
	switch w.page {
	case connectionStage:
		steps[protocolStepIndex] = ui.Prompt(i18n.Text(stepProviderEN, stepProviderZH))
	case reviewStage:
		steps[protocolStepIndex] = ui.Warning(i18n.Text(stepReviewEN, stepReviewZH))
	}
	joined := strings.Join(steps, ui.Hint(stepSeparator))
	if lipgloss.Width(joined) > w.width {
		return steps[min(w.page-modelsStage, protocolStepIndex)]
	}
	return joined
}

func (w *Wizard) View() string {
	if w.page == finishedStage {
		return emptyText
	}
	title := ui.Prompt(brandTitle) + i18n.Text(exportTitleEN, exportTitleZH)
	lines := []string{title, w.stepLine(), emptyText}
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
		start := max(firstIndex, min(w.scroll, len(rows)-w.window()))
		end := min(len(rows), start+w.window())
		body = rows[start:end]
		detail = ui.Warning(i18n.Text(reviewPromptEN, reviewPromptZH))
		keys = i18n.Text(reviewKeysEN, reviewKeysZH)
		if len(rows) > w.window() {
			keys += fmt.Sprintf(scrollFormat, end, len(rows))
		}
	}
	if w.notice != emptyText {
		detail = ui.Warning(warningPrefix + w.notice)
	}
	lines = w.frame(lines, body, detail, keys)
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, w.width, ellipsis)
	}
	return strings.Join(lines, clientModelLF)
}

// 先省去装饰与标题，避免在短终端里裁掉正在操作的行。
func (w *Wizard) frame(header, body []string, detail, keys string) []string {
	if w.height <= frameRows {
		if w.page == modelsStage && len(body) > compactHeaderRows {
			body = append(body[:compactPromptRows], body[compactHeaderRows:]...)
		}
		if w.page == protocolStage && len(body) > compactHeaderRows {
			body = body[:compactHeaderRows]
		}
		if len(body)+compactFooterRows > w.height {
			body = body[len(body)-indexStep:]
		}
		body = append(body, detail, ui.Hint(keys))
		return body[:min(w.height, len(body))]
	}
	footer := []string{detail, ui.Hint(strings.Repeat(ruleGlyph, min(w.width, defaultWidth))), ui.Hint(keys)}
	free := max(noPadding, w.height-len(body)-len(footer))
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
	} else if query == emptyText {
		query = i18n.Text(filterPlaceholderEN, filterPlaceholderZH)
	}
	count := fmt.Sprintf(i18n.Text(selectedFormatEN, selectedFormatZH), len(w.checked))
	countWidth := lipgloss.Width(count)
	query = ansi.Truncate(query, max(minDimension, w.width-countWidth-filterReserve), ellipsis)
	gap := max(minGap, w.width-countWidth-lipgloss.Width(query)-lipgloss.Width(filterPrefix))
	lines := []string{ui.Prompt(filterPrefix) + query + strings.Repeat(space, gap) + ui.Success(count)}
	help := i18n.Text(modelsHelpEN, modelsHelpZH)
	if w.width < fullHelpWidth {
		help = i18n.Text(compactHelpEN, compactHelpZH)
	}
	if w.searching {
		help = i18n.Text(filterHelpEN, filterHelpZH)
	}
	if len(w.visible) == emptyLength {
		return append(lines, i18n.Text(emptyMatchesEN, emptyMatchesZH)), ui.Hint(i18n.Text(emptyHelpEN, emptyHelpZH)), help
	}
	columns := min(outputColumn, max(emptyLength, (w.width-minModelWidth)/columnWidth))
	nameWidth := max(minDimension, w.width-len(columnIndent)-columns*columnWidth)
	padColumn := func(text string) string {
		return strings.Repeat(space, max(noPadding, columnWidth-lipgloss.Width(text))) + text
	}
	format := func(alias, ctx, out string) string {
		name := ansi.Truncate(plain(alias), nameWidth, ellipsis)
		name += strings.Repeat(space, max(noPadding, nameWidth-lipgloss.Width(name)))
		if columns >= contextColumn {
			name += padColumn(ctx)
		}
		if columns >= outputColumn {
			name += padColumn(out)
		}
		return name
	}
	header := format(
		i18n.Text(columnModelEN, columnModelZH),
		i18n.Text(columnContextEN, columnContextZH),
		i18n.Text(columnOutputEN, columnOutputZH),
	)
	lines = append(lines, ui.Hint(columnIndent+header))
	rows := w.list(len(w.visible), w.focus, func(i int) string {
		m := w.models[w.visible[i]]
		check := uncheckedBox
		if w.checked[m.Alias] {
			check = ui.Success(checkedBox)
		}
		return check + format(m.Alias, compactTokens(m.ContextLength), compactTokens(m.MaxOutputTokens))
	})
	m := w.models[w.visible[w.focus]]
	detail := detailPrefix + m.UpstreamModel
	if len(m.Capabilities) > emptyLength {
		detail += detailSeparator + strings.Join(m.Capabilities, constant.CommaSpaceSeparator)
	}
	if columns < outputColumn {
		detail += i18n.Text(outputHintEN, outputHintZH) + compactTokens(m.MaxOutputTokens)
	}
	return append(lines, rows...), ui.Hint(plain(detail)), help
}

func (w *Wizard) harnessView() (content []string, hint, shortcuts string) {
	list := w.list(len(w.targets), w.target, func(i int) string {
		target := w.targets[i]
		options := Connection{key: target.Key()}.protocols()
		if len(options) == singleChoice {
			return target.Label() + ui.Hint(i18n.Text(fixedProtocolEN, fixedProtocolZH)+protocolName(options[firstIndex]))
		}
		return target.Label()
	})
	options := Connection{key: w.targets[w.target].Key()}.protocols()
	action := i18n.Text(actionNextEN, actionNextZH)
	if len(options) == singleChoice {
		action = i18n.Text(actionExportEN, actionExportZH)
	}
	content = append([]string{i18n.Text(harnessPromptEN, harnessPromptZH)}, list...)
	return content, emptyText, i18n.Text(selectKeysEN, selectKeysZH) + action
}

func (w *Wizard) path(path string) string {
	if rel, ok := strings.CutPrefix(path, w.home+string(filepath.Separator)); ok {
		return homePrefix + plain(rel)
	}
	return plain(path)
}

func (w *Wizard) connectionView() (content []string, hint, shortcuts string) {
	choices := w.groups[w.group]
	rows := w.list(len(choices), w.choice, func(i int) string {
		c := choices[i]
		return plain(c.ID) + detailSeparator + protocolName(c.Current)
	})
	prompt := i18n.Text(providerPromptEN, providerPromptZH) + w.path(choices[firstIndex].Path)
	content = append([]string{prompt}, rows...)
	hint = ui.Warning(i18n.Text(choiceHintEN, choiceHintZH))
	return content, hint, i18n.Text(providerKeysEN, providerKeysZH)
}

func (w *Wizard) protocolView() (content []string, hint, shortcuts string) {
	first := w.plan.Connections[firstIndex]
	chosen := w.options[w.protocol]
	multiple := w.options[firstIndex] == unsetProtocol
	rows := w.list(len(w.options), w.protocol, func(i int) string {
		p := w.options[i]
		text := protocolName(p)
		switch {
		case multiple && p == unsetProtocol || !multiple && p == first.Current:
			text += i18n.Text(currentMarkEN, currentMarkZH)
		case !multiple && first.Current == unsetProtocol && i == firstIndex:
			text += i18n.Text(defaultMarkEN, defaultMarkZH)
		}
		return text
	})
	lines := append([]string{i18n.Text(protocolPromptEN, protocolPromptZH)}, rows...)
	action := i18n.Text(actionExportEN, actionExportZH)
	for _, c := range w.plan.Connections {
		id := plain(c.ID)
		if c.key == clientModelTargetQoder && c.Current == unsetProtocol {
			id = i18n.Text(newProviderLabelEN, newProviderLabelZH)
		}
		label := id + detailSeparator + w.path(c.Path)
		if multiple {
			label = w.path(c.Path) + detailSeparator + protocolName(c.Changes(w.plan.Models, unsetProtocol).Protocol)
		}
		lines = append(lines, ui.Hint(label))
		if c.Changes(w.plan.Models, chosen).NeedsReview() {
			action = i18n.Text(actionReviewEN, actionReviewZH)
		}
	}
	var detail string
	if chosen != unsetProtocol {
		detail = ui.Prompt(postPrefix + endpoint(chosen))
	}
	return lines, detail, i18n.Text(selectKeysEN, selectKeysZH) + action
}

func (w *Wizard) reviewLines() []string {
	rows := []string{fmt.Sprintf(i18n.Text(selectedFormatEN, selectedFormatZH), len(w.plan.Models))}
	for _, c := range w.plan.Connections {
		change := c.Changes(w.plan.Models, w.plan.Protocol)
		if !change.NeedsReview() {
			continue
		}
		rows = append(rows, plain(c.ID)+detailSeparator+w.path(c.Path))
		if change.switched {
			rows = append(
				rows,
				previousPrefix+protocolName(c.Current),
				nextPrefix+protocolName(change.Protocol),
				fmt.Sprintf(i18n.Text(affectedFormatEN, affectedFormatZH), len(change.Affected)),
			)
		}
		for _, id := range change.Affected {
			rows = append(rows, affectedPrefix+plain(id))
		}
		if len(change.Removed) > emptyLength {
			rows = append(rows, ui.Warning(fmt.Sprintf(i18n.Text(removedFormatEN, removedFormatZH), len(change.Removed))))
		}
		for _, id := range change.Removed {
			rows = append(rows, removedPrefix+plain(id))
		}
	}
	return rows
}
