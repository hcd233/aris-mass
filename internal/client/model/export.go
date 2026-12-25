package model

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/hcd233/aris-mass/internal/client/api"
	clientconfig "github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ExportOptions aris model export 运行参数
type ExportOptions struct {
	In         io.Reader
	Out        io.Writer
	HTTPClient *http.Client
}

// RunExport 执行交互式模型导出：读配置 → 拉取模型 → 多选 → 选目标 → 写入
func RunExport(ctx context.Context, opts ExportOptions) error {
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	paths, pathErr := clientconfig.DefaultPaths()
	if pathErr != nil {
		return pathErr
	}
	store := clientconfig.NewStore(paths)
	// 读不到或缺字段都按未初始化处理
	cfg, loadErr := store.Load(ctx)
	if loadErr != nil || cfg.Host == emptyText || cfg.APIKey == emptyText {
		return ierr.New(ierr.ErrValidation, i18n.Text(needInitEN, needInitZH))
	}
	host := cfg.Host

	nonInteractive := i18n.Text(constant.ClientModelExportNonInteractiveMessage, nonInteractiveZH)
	ttyIn, ttyOut, cleanup, ttyErr := ui.TerminalIO(in, nonInteractive)
	if ttyErr != nil {
		return ttyErr
	}
	defer cleanup()

	var models []api.ClientModel
	spinErr := ui.RunWithSpinner(
		ctx,
		ttyIn,
		ttyOut,
		i18n.Text(fetchingEN, fetchingZH),
		func(ctx context.Context) error {
			var fetchErr error
			models, fetchErr = api.New(host, cfg.APIKey, opts.HTTPClient).ListModels(ctx)
			return fetchErr
		},
	)
	if spinErr != nil {
		return spinErr
	}
	if len(models) == emptyLength {
		return ierr.New(ierr.ErrValidation, i18n.Text(emptyModelsEN, emptyModelsZH))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(resolveHomeEN, resolveHomeZH))
	}
	wizard := NewWizard(home, host, models)
	program := tea.NewProgram(
		wizard,
		tea.WithContext(ctx),
		tea.WithInput(ttyIn),
		tea.WithOutput(ttyOut),
	)
	if _, err := program.Run(); err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(runWizardEN, runWizardZH))
	}
	plan, approved := wizard.Result()
	if !approved {
		return ierr.New(ierr.ErrValidation, i18n.Text(exportCanceledEN, exportCanceledZH))
	}
	target := wizard.targets[wizard.target]
	ui.PrintLines(out, fmt.Sprintf(i18n.Text(writingFormatEN, writingFormatZH), target.Label()))
	var backups []string
	if err := ui.RunCommit(ctx, func() error {
		var writeErr error
		backups, writeErr = plan.Apply(cfg.APIKey)
		return writeErr
	}); err != nil {
		return err
	}
	lines := []string{fmt.Sprintf(i18n.Text(doneFormatEN, doneFormatZH), target.Label(), len(plan.Models))}
	for _, c := range plan.Connections {
		protocol := c.Changes(plan.Models, plan.Protocol).Protocol
		if c.ID != emptyText && c.key != clientModelTargetClaudeCode {
			lines = append(lines, i18n.Text(providerPrefixEN, providerPrefixZH)+plain(c.ID))
		}
		lines = append(lines, i18n.Text(protocolPrefixEN, protocolPrefixZH)+protocolName(protocol))
		if u, err := url.Parse(c.baseURL(protocol)); err == nil && u.Host != emptyText {
			base := u.Scheme + constant.URLSchemeSeparator + u.Host + u.EscapedPath()
			lines = append(lines, i18n.Text(baseURLPrefixEN, baseURLPrefixZH)+plain(base))
		}
		lines = append(lines, i18n.Text(configPrefixEN, configPrefixZH)+plain(c.Path))
	}
	for _, path := range backups {
		lines = append(lines, i18n.Text(backupPrefixEN, backupPrefixZH)+plain(path))
	}
	ui.PrintLines(out, ui.SummaryPanel(lines...))
	return nil
}
