package main

import (
	"os"

	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/spf13/cobra"
)

func newAgentCommand() *cobra.Command {
	cmd := &cobra.Command{Use: agentCommand, Short: i18n.Text(agentShortEN, agentShortZH)}
	cmd.AddCommand(
		&cobra.Command{Use: startCommand, Short: i18n.Text(agentStartEN, agentStartZH), Args: cobra.NoArgs, RunE: startAgent},
		&cobra.Command{Use: restartCommand, Short: i18n.Text(agentRestartEN, agentRestartZH), Args: cobra.NoArgs, RunE: startAgent},
		&cobra.Command{Use: statusCommand, Short: i18n.Text(agentStatusEN, agentStatusZH), Args: cobra.NoArgs, RunE: showAgentStatus},
		&cobra.Command{Use: stopCommand, Short: i18n.Text(agentStopEN, agentStopZH), Args: cobra.NoArgs, RunE: stopAgent},
		newAgentLogsCommand(),
	)
	return cmd
}

func startAgent(cmd *cobra.Command, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(agentDirectoryEN, agentDirectoryZH))
	}
	out := cmd.OutOrStdout()
	view := agent.NewRenderer(out)
	start := agent.StartWithNotice
	if cmd.Name() == restartCommand {
		start = agent.RestartWithNotice
	}
	status, err := start(
		cmd.Context(),
		cwd,
		version,
		func(origin string) { ui.PrintLines(out, view.Notice(origin)) },
		func(message string) { ui.PrintLines(cmd.ErrOrStderr(), message) },
	)
	if err != nil {
		return err
	}
	ui.PrintLines(out, view.Start(status))
	return nil
}

func showAgentStatus(cmd *cobra.Command, _ []string) error {
	status, err := agent.ReadStatus(cmd.Context())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	ui.PrintLines(out, agent.NewRenderer(out).Status(status))
	return nil
}

func stopAgent(cmd *cobra.Command, _ []string) error {
	stopped, err := agent.StopWithResult(cmd.Context())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	ui.PrintLines(out, agent.NewRenderer(out).Stop(stopped))
	return nil
}
