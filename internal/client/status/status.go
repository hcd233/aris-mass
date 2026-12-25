package status

import (
	"context"
	"io"
	"net/http"
	"os"

	clientconfig "github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// StatusOptions aris status 运行参数
type StatusOptions struct {
	Paths      clientconfig.Paths
	In         io.Reader
	Out        io.Writer
	JSON       bool
	HTTPClient *http.Client
}

// RunStatus 执行状态检查并渲染面板（--json 时跳过 spinner 直接输出）
func RunStatus(ctx context.Context, opts StatusOptions) error {
	paths := opts.Paths
	if paths.Root == noConfig {
		resolved, err := clientconfig.DefaultPaths()
		if err != nil {
			if opts.JSON {
				return ierr.New(ierr.ErrInternal, resolveConfigDiagnostic)
			}
			return err
		}
		paths = resolved
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	in := opts.In
	if in == nil {
		in = os.Stdin
	}

	if opts.JSON {
		return RenderJSON(out, Collect(ctx, paths, opts.HTTPClient))
	}
	var report *Report
	if err := ui.RunWithSpinner(ctx, in, out, i18n.Text(checkingEN, checkingZH), func(ctx context.Context) error {
		report = Collect(ctx, paths, opts.HTTPClient)
		return nil
	}); err != nil {
		return err
	}
	return Render(out, report)
}
