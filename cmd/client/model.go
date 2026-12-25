package main

import (
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/model"
	"github.com/spf13/cobra"
)

func newModelCommand() *cobra.Command {
	cmd := &cobra.Command{Use: modelCommand, Short: i18n.Text(modelShortEN, modelShortZH)}
	cmd.AddCommand(newModelExportCommand())
	return cmd
}

func newModelExportCommand() *cobra.Command {
	return &cobra.Command{
		Use:   exportCommand,
		Short: i18n.Text(exportShortEN, exportShortZH),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return model.RunExport(cmd.Context(), model.ExportOptions{
				In:  cmd.InOrStdin(),
				Out: cmd.OutOrStdout(),
			})
		},
	}
}
