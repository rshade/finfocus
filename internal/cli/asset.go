package cli

import "github.com/spf13/cobra"

const cmdNameAsset = "asset"

// newAssetCmd creates the "asset" command group for ITAM/CMDB asset operations.
func newAssetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   cmdNameAsset,
		Short: "Asset register and CMDB export commands",
	}
	cmd.AddCommand(NewAssetExportCmd())
	return cmd
}
