package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/spf13/cobra"
)

func newAgentLogsCommand() *cobra.Command {
	var opts agent.LogOptions
	var tail string
	var json bool
	cmd := &cobra.Command{
		Use:   logsCommand,
		Short: i18n.Text(agentLogsEN, agentLogsZH),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts.Tail = defaultLogTail
			if cmd.Flags().Changed(tailFlag) {
				// pflag 的 IntVarP 使用基数 0，会把前导零当成八进制。
				count, err := strconv.Atoi(tail)
				if err != nil {
					return invalidLogOptions(json)
				}
				opts.Tail = count
			}
			if cmd.Flags().Changed(levelFlag) && opts.Level == unsetLogOption {
				return invalidLogOptions(json)
			}
			return showAgentLogs(cmd, opts, json)
		},
	}
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		if json {
			return invalidLogOptions(json)
		}
		return cmd.Parent().FlagErrorFunc()(cmd, err)
	})
	flags := cmd.Flags()
	flags.StringVarP(&tail, tailFlag, tailShort, unsetLogOption, i18n.Text(tailUsageEN, tailUsageZH))
	flags.StringVar(&opts.Level, levelFlag, unsetLogOption, i18n.Text(levelUsageEN, levelUsageZH))
	flags.BoolVarP(&opts.Follow, followFlag, followShort, false, i18n.Text(followUsageEN, followUsageZH))
	flags.BoolVar(&json, jsonFlag, false, i18n.Text(logJSONUsageEN, logJSONUsageZH))
	return cmd
}

// JSONL 的诊断固定为英文，仅写 stderr，不混入事件流。
func logDiagnostic(json bool, en, zh string) string {
	if json {
		return en
	}
	return i18n.Text(en, zh)
}

func invalidLogOptions(json bool) error {
	return ierr.New(ierr.ErrValidation, logDiagnostic(json, logOptionsEN, logOptionsZH))
}

func showAgentLogs(cmd *cobra.Command, opts agent.LogOptions, json bool) error {
	if !opts.Follow {
		return printAgentLogs(cmd.Context(), cmd, opts, json)
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()
	// 继承的管道可能永远阻塞在 Write。整个跟随过程共用一个串行读写协程，
	// Ctrl+C 直接结束查看进程，不修改共享文件描述符，也不排队缓存日志。
	done := make(chan error, logResultSize)
	go func() { done <- printAgentLogs(ctx, cmd, opts, json) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		return err
	}
}

func printAgentLogs(ctx context.Context, cmd *cobra.Command, opts agent.LogOptions, json bool) error {
	paths, err := config.DefaultPaths()
	if err != nil {
		return ierr.New(ierr.ErrInternal, logDiagnostic(json, logAccessEN, logAccessZH))
	}
	out := cmd.OutOrStdout()
	view := agent.NewRenderer(out)
	var printed, warned bool
	emit := func(entry agent.LogEntry) error {
		var line string
		if json {
			encoded, err := sonic.MarshalString(entry)
			if err != nil {
				return err
			}
			line = encoded
		} else {
			line = view.Log(entry)
		}
		printed = true
		_, err := fmt.Fprintln(out, line)
		return err
	}
	invalid := func() {
		if !warned {
			ui.PrintLines(cmd.ErrOrStderr(), logDiagnostic(json, logInvalidEN, logInvalidZH))
			warned = true
		}
	}
	err = agent.ReadLogs(ctx, paths.Root, opts, emit, invalid)
	switch {
	case opts.Follow && errors.Is(err, context.Canceled):
		return nil
	case errors.Is(err, agent.ErrLogOptions):
		return invalidLogOptions(json)
	case errors.Is(err, agent.ErrLogAccess):
		return ierr.New(ierr.ErrInternal, logDiagnostic(json, logAccessEN, logAccessZH))
	case err == nil && !printed && !json && !opts.Follow:
		_, err = fmt.Fprintln(out, i18n.Text(logEmptyEN, logEmptyZH))
	}
	if err != nil {
		return ierr.New(ierr.ErrInternal, logDiagnostic(json, logOutputEN, logOutputZH))
	}
	return nil
}
