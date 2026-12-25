package main

import (
	"fmt"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/spf13/cobra"
)

// version 由 release 构建通过 -ldflags "-X main.version=<tag>" 注入，本地构建默认 dev。
var version = constant.ArisClientDevVersion

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   constant.ArisClientCommandVersion,
		Short: i18n.Text(versionShortEN, versionShortZH),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version)
			return err
		},
	}
}
