package cli

import (
	"fmt"

	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newAuthCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Check credentials and issue tokens",
	}
	cmd.AddCommand(newAuthTokenCommand(f), newAuthCheckCommand(f))

	return cmd
}

func newAuthTokenCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "Print an identity token (project-scoped when a project is set)",
		Long: `Print an X-Auth-Token for direct API calls, for example:

  curl -H "X-Auth-Token: $(selectel auth token)" "$API_URL/v2/clusters"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := f.Session()
			if err != nil {
				return err
			}
			tok, err := s.Token(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintln(f.IO.Out, tok)

			return nil
		},
	}
}

func newAuthCheckCommand(f *cmdutil.Factory) *cobra.Command {
	var serviceType string
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Authenticate and show the regions where a service is available",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := f.Session()
			if err != nil {
				return err
			}
			if _, err := s.Token(cmd.Context()); err != nil {
				return err
			}
			result := map[string]any{"authenticated": true, "project_id": s.ProjectID()}
			if s.ProjectID() != "" {
				regions, err := s.ServiceRegions(cmd.Context(), serviceType)
				if err != nil {
					return err
				}
				result["service_type"] = serviceType
				result["regions"] = regions
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(result, func() *output.Table {
				t := output.KV("authenticated", true, "project_id", s.ProjectID())
				if r, ok := result["regions"].([]string); ok {
					t.AddRow(serviceType+" regions", r)
				}

				return t
			})
		},
	}
	cmd.Flags().StringVar(&serviceType, "service-type", "managed-kubernetes-v2", "Catalog service type to list regions for")

	return cmd
}
