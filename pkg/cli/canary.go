package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newCanaryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "canary",
		Short: "Manage canary rollouts",
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "status [name]",
		Short: "Show canary rollout status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("not implemented yet")
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "promote [name]",
		Short: "Promote canary to next step",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("not implemented yet")
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "abort [name]",
		Short: "Abort canary rollout",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("not implemented yet")
		},
	})

	return cmd
}
