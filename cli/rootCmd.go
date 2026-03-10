package cli

import (
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "ssh-man",
	Short: "SSH configuration and known_hosts management",
	Long:  "ssh-man manages SSH configuration, including known_hosts entries.",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
	SilenceUsage: true,
}
