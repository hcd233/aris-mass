package model

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/charmbracelet/huh"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/client/api"
	clientconfig "github.com/hcd233/aris-mass/internal/client/config"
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
	if loadErr != nil || cfg.Host == "" || cfg.APIKey == "" {
		return ierr.New(ierr.ErrValidation, clientModelExportNeedInitMessage)
	}
	host := cfg.Host

	ttyIn, ttyOut, cleanup, ttyErr := ui.TerminalIO(in, constant.ClientModelExportNonInteractiveMessage)
	if ttyErr != nil {
		return ttyErr
	}
	defer cleanup()

	var models []api.ClientModel
	spinErr := ui.RunWithSpinner(ctx, ttyIn, ttyOut, clientModelExportFetchingMessage, func(ctx context.Context) error {
		var fetchErr error
		models, fetchErr = api.New(host, cfg.APIKey, opts.HTTPClient).ListModels(ctx)
		return fetchErr
	})
	if spinErr != nil {
		return spinErr
	}
	if len(models) == 0 {
		return ierr.New(ierr.ErrValidation, clientModelExportEmptyModelsMessage)
	}
	// 回显拉取结果（spinner 结束会清屏，保留上下文到终端输出）
	ui.PrintLines(out, ui.CheckRowOK(fmt.Sprintf(clientModelExportFetchDoneFormat, len(models)), ""))

	options := lo.Map(models, func(m api.ClientModel, _ int) huh.Option[string] {
		label := fmt.Sprintf(clientModelExportOptionFormat, m.Alias, m.UpstreamModel, m.ContextLength, m.MaxOutputTokens)
		return huh.NewOption(label, m.Alias)
	})
	var selectedAliases []string
	field := huh.NewMultiSelect[string]().
		Title(clientModelExportSelectModelsTitle).
		Options(options...).
		Validate(func(v []string) error {
			if len(v) == 0 {
				return ierr.New(ierr.ErrValidation, clientModelExportModelsRequiredMessage)
			}
			return nil
		}).
		Value(&selectedAliases)
	if formErr := ui.NewForm(ttyIn, ttyOut, field).Run(); formErr != nil {
		return formErr
	}
	selectedIdx := lo.SliceToMap(selectedAliases, func(alias string) (string, bool) { return alias, true })

	selected := lo.Filter(models, func(m api.ClientModel, _ int) bool { return selectedIdx[m.Alias] })
	// 回显选中模型（huh 表单结束会清屏，保留交互上下文到终端输出）
	ui.PrintLines(out, ui.SectionTitle(clientModelExportSelectedTitle))
	for _, m := range selected {
		ui.PrintLines(out, fmt.Sprintf(clientModelExportSelectedFormat, m.Alias))
	}

	targets := Targets()
	targetOptions := lo.Map(targets, func(tgt Target, _ int) huh.Option[string] {
		return huh.NewOption(tgt.Label(), tgt.Key())
	})
	var targetKey string
	selectField := huh.NewSelect[string]().
		Title(clientModelExportSelectTargetTitle).
		Options(targetOptions...).
		Value(&targetKey)
	if formErr := ui.NewForm(ttyIn, ttyOut, selectField).Run(); formErr != nil {
		return formErr
	}

	target, _ := lo.Find(targets, func(tgt Target) bool { return tgt.Key() == targetKey })

	home, homeErr := os.UserHomeDir()
	if homeErr != nil {
		return ierr.Wrap(ierr.ErrInternal, homeErr, "resolve home directory")
	}
	configPaths := target.ConfigPaths(home)
	// 回显目标选择（huh 表单结束会清屏，保留交互上下文到终端输出）
	ui.PrintLines(out, ui.CheckRowOK(fmt.Sprintf(clientModelExportTargetResultFormat, target.Label()), ""))
	writeErr := ui.RunWithSpinner(ctx, ttyIn, ttyOut, fmt.Sprintf(clientModelExportWritingFormat, target.Label()), func(context.Context) error {
		for _, path := range configPaths {
			if err := target.Write(path, host, cfg.APIKey, selected); err != nil {
				return err
			}
		}
		return nil
	})
	if writeErr != nil {
		return writeErr
	}

	summaryLines := []string{fmt.Sprintf(clientModelExportDoneFormat, target.Label(), len(selected))}
	for _, path := range configPaths {
		summaryLines = append(summaryLines, clientModelExportConfigPathPrefix+path)
	}
	summaryLines = append(summaryLines, clientModelExportBackupHint)
	ui.PrintLines(out, ui.SummaryPanel(summaryLines...))
	return nil
}
