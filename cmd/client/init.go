package main

import (
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/setup"
	"github.com/spf13/cobra"
)

func newInitCommand() *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   initCommand,
		Short: i18n.Text(initShortEN, initShortZH),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setup.RunInit(cmd.Context(), setup.InitOptions{
				Host: host,
				In:   cmd.InOrStdin(),
				Out:  cmd.OutOrStdout(),
			})
		},
	}
	cmd.Flags().StringVar(
		&host,
		hostFlag,
		defaultHost,
		i18n.Text(hostUsageEN, hostUsageZH),
	)
	return cmd
}
