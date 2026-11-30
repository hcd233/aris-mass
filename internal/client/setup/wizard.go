// Package setup 实现 aris init 交互式配置向导（huh 表单 + spinner 异步反馈）。
package setup

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/huh"

	"github.com/hcd233/aris-mass/internal/client/api"
	clientconfig "github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// InitOptions aris init 运行参数
type InitOptions struct {
	Host       string
	Paths      clientconfig.Paths
	In         io.Reader
	Out        io.Writer
	HTTPClient *http.Client
}

// RunInit 执行三步配置向导：连接检查 → API Key → 保存配置
func RunInit(ctx context.Context, opts InitOptions) error {
	paths := opts.Paths
	if paths.Root == "" {
		resolved, err := clientconfig.DefaultPaths()
		if err != nil {
			return err
		}
		paths = resolved
	}
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	ttyIn, ttyOut, cleanup, err := ui.TerminalIO(in, constant.ArisClientInitNonInteractiveMessage)
	if err != nil {
		return err
	}
	defer cleanup()

	store := clientconfig.NewStore(paths)
	existing, _ := store.Load(ctx) //nolint:errcheck // best-effort：读不到按未初始化处理

	host := opts.Host
	if host == "" {
		host = existing.Host
	}
	if host == "" {
		if host, err = promptHost(ttyIn, ttyOut); err != nil {
			return err
		}
	}
	if host, err = NormalizeHost(host); err != nil {
		return err
	}

	printStep(out, 1, arisClientInitTitleConnect)
	if err := checkHealthWithRetry(ctx, api.New(host, "", opts.HTTPClient), ttyIn, ttyOut, out, host); err != nil {
		return err
	}

	printStep(out, 2, arisClientInitTitleAPIKey)
	apiKey := os.Getenv(arisClientAPIKeyEnv)
	if apiKey == "" {
		if apiKey, err = promptAPIKey(ttyIn, ttyOut, existing.APIKey); err != nil {
			return err
		}
		apiKey = ResolveAPIKey(apiKey, existing.APIKey)
	}
	if err := checkAPIKeyWithRetry(ctx, api.New(host, apiKey, opts.HTTPClient), ttyIn, ttyOut, out); err != nil {
		return err
	}

	printStep(out, 3, arisClientInitTitleSave)
	if err := ui.RunWithSpinner(ctx, ttyIn, ttyOut, arisClientInitSavingConfig, func(ctx context.Context) error {
		return store.Save(ctx, clientconfig.Config{Host: host, APIKey: apiKey})
	}); err != nil {
		return err
	}

	ui.PrintLines(out, "", ui.SummaryPanel(
		arisClientInitDone,
		fmt.Sprintf(arisClientInitConfigFormat, paths.ConfigFile()),
		arisClientNextHintModelExport,
	))
	return nil
}

func promptHost(in io.Reader, out io.Writer) (string, error) {
	var host string
	field := huh.NewInput().
		Title(arisClientInitHostPrompt).
		Placeholder(arisClientInitHostPlaceholder).
		Value(&host)
	if err := ui.NewForm(in, out, field).Run(); err != nil {
		return "", err
	}
	return host, nil
}

func promptAPIKey(in io.Reader, out io.Writer, existing string) (string, error) {
	key := ""
	input := huh.NewInput().
		Title(arisClientInitAPIKeyTitle).
		EchoMode(huh.EchoModePassword).
		Value(&key).
		Validate(func(s string) error {
			if s == "" && existing == "" {
				return ierr.New(ierr.ErrValidation, arisClientInitMissingAPIKeyMessage)
			}
			return nil
		})
	if existing != "" {
		input.Description(arisClientInitKeepAPIKeyHint)
	}
	if err := ui.NewForm(in, out, input).Run(); err != nil {
		return "", err
	}
	return key, nil
}

func checkHealthWithRetry(ctx context.Context, client *api.Client, ttyIn io.Reader, ttyOut, out io.Writer, host string) error {
	// 有上限：client/host 在循环外定型，无上限时输错地址会永远重试同一个值
	for attempt := range arisClientInitMaxRetries {
		var latency time.Duration
		err := ui.RunWithSpinner(ctx, ttyIn, ttyOut, fmt.Sprintf(arisClientInitConnectingFormat, host), func(ctx context.Context) error {
			var checkErr error
			latency, checkErr = client.CheckHealth(ctx)
			return checkErr
		})
		if err == nil {
			ui.PrintLines(out, ui.CheckRowOK(host, fmt.Sprintf(constant.ArisClientReachableFormat, latency.Round(time.Millisecond))))
			return nil
		}
		ui.PrintLines(out, ui.CheckRowFail(host, err.Error()))
		if attempt == arisClientInitMaxRetries-1 {
			ui.PrintLines(out, arisClientInitHostRetryHint)
			return err
		}
		retry, confirmErr := confirm(ttyIn, ttyOut, arisClientInitRetryPrompt)
		if confirmErr != nil {
			return confirmErr
		}
		if !retry {
			return err
		}
	}
	return nil
}

func checkAPIKeyWithRetry(ctx context.Context, client *api.Client, ttyIn io.Reader, ttyOut, out io.Writer) error {
	// 与健康检查同理：key 在循环外定型，必须有重试上限并提示改用 env/重新 init
	for attempt := range arisClientInitMaxRetries {
		err := ui.RunWithSpinner(ctx, ttyIn, ttyOut, arisClientInitValidatingKey, func(ctx context.Context) error {
			return client.CheckAPIKey(ctx)
		})
		if err == nil {
			ui.PrintLines(out, ui.CheckRowOK(arisClientInitAPIKeyTitle, ""))
			return nil
		}
		ui.PrintLines(out, ui.CheckRowFail(arisClientInitAPIKeyFailed, err.Error()))
		if attempt == arisClientInitMaxRetries-1 {
			ui.PrintLines(out, arisClientInitAPIKeyRetryHint)
			return err
		}
		retry, confirmErr := confirm(ttyIn, ttyOut, arisClientInitAPIKeyRetryPrompt)
		if confirmErr != nil {
			return confirmErr
		}
		if !retry {
			return err
		}
	}
	return nil
}

// NormalizeHost 归一化服务器地址：去空白与尾部斜杠，要求 http(s):// 前缀
func NormalizeHost(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return "", ierr.New(ierr.ErrValidation, arisClientInitHostRequiredMessage)
	}
	httpPrefix := arisClientSchemeHTTP + "://"
	httpsPrefix := constant.ArisClientSchemeHTTPS + "://"
	if !strings.HasPrefix(host, httpPrefix) && !strings.HasPrefix(host, httpsPrefix) {
		return "", ierr.New(ierr.ErrValidation, arisClientInitHostSchemeMessage)
	}
	return strings.TrimRight(host, "/"), nil
}

// ResolveAPIKey 解析最终 API Key：新输入优先，空输入保留存量
func ResolveAPIKey(input, existing string) string {
	if input != "" {
		return input
	}
	return existing
}

func printStep(out io.Writer, step int, title string) {
	ui.PrintLines(out, "", ui.StepHeader(step, arisClientInitSteps, title))
}

func confirm(in io.Reader, out io.Writer, title string) (bool, error) {
	value := true
	field := huh.NewConfirm().
		Title(title).
		Affirmative(arisClientInitContinueLabel).
		Negative(arisClientInitCancelLabel).
		Value(&value)
	if err := ui.NewForm(in, out, field).Run(); err != nil {
		return false, err
	}
	return value, nil
}
