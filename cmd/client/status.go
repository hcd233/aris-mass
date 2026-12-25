package main

import (
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/status"
	"github.com/spf13/cobra"
)

func newStatusCommand() *cobra.Command {
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   statusCommand,
		Short: i18n.Text(statusShortEN, statusShortZH),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return status.RunStatus(cmd.Context(), status.StatusOptions{
				In:   cmd.InOrStdin(),
				Out:  cmd.OutOrStdout(),
				JSON: jsonOutput,
			})
		},
	}
	cmd.Flags().BoolVar(
		&jsonOutput,
		jsonFlag,
		false,
		i18n.Text(jsonUsageEN, jsonUsageZH),
	)
	return cmd
}
