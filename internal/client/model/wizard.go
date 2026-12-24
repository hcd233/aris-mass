package model

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/client/api"
)

// Wizard 只产生获准提交的计划；取消、退回、移动光标都不会触碰配置。
type Wizard struct {
	home, host       string
	models           []api.ClientModel
	targets          []Target
	page             int
	width, height    int
	filter           string
	searching        bool
	visible          []int
	checked          map[string]bool
	focus, target    int
	groups           [][]Connection
	group, choice    int
	options          []string
	protocol, scroll int
	plan             ExportPlan
	notice           string
	approved         bool
}

func NewWizard(home, host string, models []api.ClientModel) *Wizard {
	w := &Wizard{home: home, host: host, models: models, targets: Targets(), checked: map[string]bool{}, width: defaultWidth, height: defaultHeight, page: modelsStage}
	w.filterModels()
	return w
}

func (w *Wizard) Init() tea.Cmd { return nil }

func (w *Wizard) Result() (ExportPlan, bool) {
	if !w.approved {
		return ExportPlan{}, false
	}
	return w.plan, true
}

func (w *Wizard) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if w.page == finishedStage {
		return w, nil
	}
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 && msg.Height > 0 {
			w.width, w.height = msg.Width, msg.Height
		}
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			w.page = finishedStage
			return w, tea.Quit
		}
		if msg.Alt || msg.Paste && !w.searching {
			return w, nil
		}
		w.notice = ""
		if w.searching {
			w.search(msg)
			return w, nil
		}
		switch msg.Type {
		case tea.KeyUp:
			w.move(-1)
		case tea.KeyDown:
			w.move(1)
		case tea.KeyEsc:
			w.back()
		case tea.KeyEnter:
			w.next()
		case tea.KeySpace:
			if w.page == modelsStage {
				w.toggle()
			}
		case tea.KeyRunes:
			w.shortcut(string(msg.Runes))
		}
	}
	if w.page == finishedStage {
		return w, tea.Quit
	}
	return w, nil
}

func (w *Wizard) shortcut(key string) {
	switch w.page {
	case modelsStage:
		// Bubble Tea 可能把斜线和后续快速输入合成同一个 KeyRunes 消息。
		if suffix, ok := strings.CutPrefix(key, "/"); ok {
			w.searching = true
			if suffix != "" {
				w.filter += plain(suffix)
				w.filterModels()
			}
		} else if key == " " {
			w.toggle()
		}
	case reviewStage:
		switch key {
		case "y", "Y":
			w.approve()
		case "n", "N":
			w.back()
		}
	}
}

func (w *Wizard) toggle() {
	if len(w.visible) == 0 {
		return
	}
	name := w.models[w.visible[w.focus]].Alias
	if w.checked[name] {
		delete(w.checked, name)
	} else {
		w.checked[name] = true
	}
}

func (w *Wizard) search(key tea.KeyMsg) {
	switch key.Type {
	case tea.KeyEnter, tea.KeyEsc:
		w.searching = false
		return
	case tea.KeyRunes:
		w.filter += plain(string(key.Runes))
	case tea.KeySpace:
		w.filter += " "
	case tea.KeyBackspace:
		if s := []rune(w.filter); len(s) > 0 {
			w.filter = string(s[:len(s)-1])
		}
	case tea.KeyDown, tea.KeyUp:
		w.searching = false
		return
	default:
		return
	}
	w.filterModels()
}

func (w *Wizard) filterModels() {
	term := strings.ToLower(w.filter)
	w.focus = 0
	w.visible = w.visible[:0]
	for i, m := range w.models {
		if strings.Contains(strings.ToLower(m.Alias), term) || strings.Contains(strings.ToLower(m.UpstreamModel), term) {
			w.visible = append(w.visible, i)
		}
	}
}

func shift(i, delta, count int) int {
	if count == 0 {
		return 0
	}
	return (i + delta + count) % count
}

func (w *Wizard) move(delta int) {
	switch w.page {
	case modelsStage:
		w.focus = shift(w.focus, delta, len(w.visible))
	case harnessStage:
		w.target = shift(w.target, delta, len(w.targets))
	case connectionStage:
		w.choice = shift(w.choice, delta, len(w.groups[w.group]))
	case protocolStage:
		w.protocol = shift(w.protocol, delta, len(w.options))
	case reviewStage:
		w.scroll = max(0, min(w.scroll+delta, len(w.reviewLines())-w.window()))
	}
}

func (w *Wizard) back() {
	switch w.page {
	case modelsStage:
		if w.filter != "" {
			w.filter = ""
			w.filterModels()
			return
		}
		w.page = finishedStage
	case harnessStage:
		w.page = modelsStage
	case reviewStage:
		w.page = protocolStage
	case connectionStage, protocolStage:
		for j := w.group - 1; j >= 0; j-- {
			if w.needsChoice(j) {
				w.group = j
				w.restoreChoice()
				w.page = connectionStage
				return
			}
		}
		w.page = harnessStage
	}
}

func (w *Wizard) next() {
	switch w.page {
	case modelsStage:
		if len(w.checked) == 0 {
			w.notice = modelsRequired
			return
		}
		w.plan = ExportPlan{Models: lo.Filter(w.models, func(m api.ClientModel, _ int) bool { return w.checked[m.Alias] })}
		w.page = harnessStage
	case harnessStage:
		w.inspect()
	case connectionStage:
		w.plan.Connections[w.group] = w.groups[w.group][w.choice]
		w.group++
		w.advanceConnection()
	case protocolStage:
		w.plan.Protocol = w.options[w.protocol]
		for _, c := range w.plan.Connections {
			if c.Changes(w.plan.Models, w.plan.Protocol).NeedsReview() {
				w.page = reviewStage
				w.scroll = 0
				return
			}
		}
		w.approve()
	case reviewStage:
		w.back()
	}
}

func (w *Wizard) approve() { w.approved = true; w.page = finishedStage }

func (w *Wizard) inspect() {
	choices, err := InspectTarget(w.targets[w.target], w.home, w.host)
	if err != nil {
		w.notice = plain(err.Error())
		return
	}
	w.groups = nil
	for _, c := range choices {
		last := len(w.groups) - 1
		if last < 0 || w.groups[last][0].Path != c.Path {
			w.groups = append(w.groups, []Connection{c})
		} else {
			w.groups[last] = append(w.groups[last], c)
		}
	}
	if len(w.groups) == 0 {
		w.notice = missingConnection
		return
	}
	w.plan.Connections = make([]Connection, len(w.groups))
	w.plan.Protocol = ""
	w.group = 0
	w.advanceConnection()
}

func (w *Wizard) needsChoice(i int) bool {
	return len(w.groups[i]) > 1 || w.groups[i][0].requiresChoice
}

func (w *Wizard) restoreChoice() {
	previous := w.plan.Connections[w.group].ID
	index := slices.IndexFunc(w.groups[w.group], func(c Connection) bool { return c.ID == previous })
	w.choice = max(0, index)
}

func (w *Wizard) advanceConnection() {
	for w.group < len(w.groups) {
		if w.needsChoice(w.group) {
			w.restoreChoice()
			w.page = connectionStage
			return
		}
		w.plan.Connections[w.group] = w.groups[w.group][0]
		w.group++
	}
	first := w.plan.Connections[0]
	w.options = first.protocols()
	if len(w.options) == 1 {
		w.plan.Protocol = w.options[0]
		w.approve()
		return
	}
	w.protocol = max(0, slices.Index(w.options, first.Current))
	for _, c := range w.plan.Connections[1:] {
		if c.Current != first.Current {
			w.options = append([]string{""}, w.options...)
			w.protocol = 0
			break
		}
	}
	w.page = protocolStage
}
