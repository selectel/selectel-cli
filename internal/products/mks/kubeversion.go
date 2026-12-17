package mks

import (
	"github.com/selectel/mks-go/v2/pkg/kubeversion"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newKubeVersionCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "kube-version",
		Aliases: []string{"kube-versions", "versions"},
		Short:   "Supported Kubernetes versions",
	}
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List Kubernetes versions available in the region",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			versions, err := kubeversion.List(cmd.Context(), c)
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(versions, func() *output.Table {
				t := &output.Table{Headers: []string{"VERSION", "DEFAULT"}}
				for _, v := range versions {
					t.AddRow(v.Version, deref(v.IsDefault))
				}

				return t
			})
		},
	})

	return cmd
}
