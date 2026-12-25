package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/update"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/spf13/cobra"
)

func newRootCommand() *cobra.Command {
	short := i18n.Text(rootShortEN, rootShortZH)
	root := &cobra.Command{
		Use:           constant.ArisClientBinaryFileName,
		Short:         short,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate(versionTemplate)
	root.SetUsageTemplate(i18n.Text(usageEN, usageZH))
	root.SetFlagErrorFunc(func(cmd *cobra.Command, _ error) error {
		return ierr.Newf(ierr.ErrValidation, i18n.Text(invalidFlagEN, invalidFlagZH), cmd.CommandPath())
	})
	root.AddCommand(newInitCommand())
	root.AddCommand(newStatusCommand())
	root.AddCommand(newAgentCommand())
	root.AddCommand(newModelCommand())
	root.AddCommand(newVersionCommand())
	root.AddCommand(newUpdateCommand())

	// 提前建立 Cobra 自动命令和选项，让 help、-h 和裸命令走同一套展示与校验。
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	root.InitDefaultVersionFlag()
	root.Flags().Lookup(constant.ArisClientCommandVersion).Usage = i18n.Text(versionUsageEN, versionUsageZH)
	configureCommand(root)
	return root
}

func configureCommand(cmd *cobra.Command) {
	cmd.InitDefaultHelpFlag()
	cmd.Flags().Lookup(helpCommand).Usage = fmt.Sprintf(i18n.Text(helpUsageEN, helpUsageZH), cmd.Name())
	switch cmd.Name() {
	case helpCommand:
		cmd.Short = i18n.Text(helpShortEN, helpShortZH)
		cmd.Long = cmd.Short
		cmd.Run = nil
		cmd.RunE = showHelp
	case completionCommand:
		cmd.Short = i18n.Text(completionShortEN, completionShortZH)
		cmd.Long = i18n.Text(cmd.Long, completionGuideZH)
		for _, shell := range cmd.Commands() {
			shell.Short = fmt.Sprintf(i18n.Text(shellCompletionEN, shellCompletionZH), shell.Name())
			switch shell.Name() {
			case bashShell:
				shell.Long = i18n.Text(shell.Long, bashGuideZH)
			case zshShell:
				shell.Long = i18n.Text(shell.Long, zshGuideZH)
			case fishShell:
				shell.Long = i18n.Text(shell.Long, fishGuideZH)
			case powerShell:
				shell.Long = i18n.Text(shell.Long, powerShellGuideZH)
			}
			if flag := shell.Flags().Lookup(noDescriptionsFlag); flag != nil {
				flag.Usage = i18n.Text(noDescriptionsEN, noDescriptionsZH)
			}
		}
	}
	// Cobra 的默认校验会回显参数；分组命令还会把未知子命令当作成功的帮助请求。
	if !cmd.Runnable() {
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if len(args) != noArguments {
				return unknownCommand(cmd)
			}
			return nil
		}
		cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	} else if validate := cmd.Args; validate != nil {
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if err := validate(cmd, args); err != nil {
				return ierr.Newf(ierr.ErrValidation, i18n.Text(invalidArgsEN, invalidArgsZH), cmd.CommandPath())
			}
			return nil
		}
	}
	for _, child := range cmd.Commands() {
		configureCommand(child)
	}
}

func showHelp(cmd *cobra.Command, args []string) error {
	target, rest, err := cmd.Root().Find(args)
	if err != nil || len(rest) != noArguments {
		return unknownCommand(cmd.Root())
	}
	return target.Help()
}

func unknownCommand(cmd *cobra.Command) error {
	return ierr.Newf(ierr.ErrValidation, i18n.Text(unknownCommandEN, unknownCommandZH), cmd.CommandPath())
}

// Cobra 在校验 Args 前处理帮助和版本。先校验分组命令的剩余参数，
// 但动态补全由 Execute 注册，后续参数是待补全的输入而不是实际命令。
func validateCommandPath(root *cobra.Command, args []string) error {
	if len(args) == noArguments {
		return nil
	}
	switch args[commandIndex] {
	case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return nil
	}
	cmd, rest, err := root.Find(args)
	if err != nil {
		return unknownCommand(root)
	}
	if !cmd.HasSubCommands() {
		return nil
	}
	if err := cmd.ParseFlags(rest); err != nil {
		return cmd.FlagErrorFunc()(cmd, err)
	}
	return cmd.ValidateArgs(cmd.Flags().Args())
}

// execute 解析完选项后才启动检查，避免在帮助、参数错误和机器输出中发起更新探测。
func execute(ctx context.Context, args []string) (*cobra.Command, error) {
	root := newRootCommand()
	if err := validateCommandPath(root, args); err != nil {
		return root, err
	}
	root.SetArgs(args)
	var finishCheck func()
	root.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		if cmd.Name() == cobra.ShellCompRequestCmd {
			// Cobra 在 Execute 时才注册隐藏命令；两个补全入口共用同一个 Run。
			cmd.RunE = runCompletion
			return
		}
		if isUpdateCheckCommand(cmd) && update.ShouldCheck(version, term.IsTerminal(int(os.Stderr.Fd()))) {
			finishCheck = update.StartCheck(ctx, update.CheckOptions{Current: version, Out: os.Stderr})
		}
	}
	cmd, err := root.ExecuteContextC(ctx)
	if finishCheck != nil {
		finishCheck()
	}
	return cmd, err
}

// Cobra 的 CompErrorln 绕过 SetErr，把完整命令行写到 os.Stderr 和调试文件。
// 仅在单次、同步的补全调用中隔离这两个出口，保留原 Run 的 stdout 协议。
func runCompletion(cmd *cobra.Command, args []string) error {
	sink, err := os.OpenFile(os.DevNull, os.O_WRONLY, existingFileMode)
	if err != nil {
		return ierr.ErrInternal
	}
	stderr := os.Stderr
	os.Stderr = sink
	defer func() {
		os.Stderr = stderr
		_ = sink.Close() //nolint:errcheck // best-effort close
	}()
	if debug, ok := os.LookupEnv(completionDebugEnv); ok {
		if err := os.Unsetenv(completionDebugEnv); err != nil {
			return ierr.ErrInternal
		}
		defer func() { _ = os.Setenv(completionDebugEnv, debug) }() //nolint:errcheck // process exits after completion
	}
	cmd.Run(cmd, args)
	return nil
}

func isUpdateCheckCommand(cmd *cobra.Command) bool {
	if cmd.Hidden || cmd.HasSubCommands() {
		return false
	}
	if cmd.Name() == helpCommand || cmd.Flags().Changed(jsonFlag) {
		return false
	}
	if parent := cmd.Parent(); parent != nil && parent.Name() == completionCommand {
		return false
	}
	_, path, _ := strings.Cut(cmd.CommandPath(), commandSeparator)
	return update.ShouldCheckCommand(strings.Fields(path))
}
