package craas

import (
	"sort"
	"strings"
	"time"

	"github.com/selectel/craas-go/pkg/v1/repository"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newRepositoryCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "repository",
		Aliases: []string{"repositories", "repo"},
		Short:   "Manage repositories of a registry",
	}
	cmd.AddCommand(
		newRepositoryListCommand(f),
		newRepositoryGetCommand(f),
		newRepositoryDeleteCommand(f),
	)

	return cmd
}

func newRepositoryListCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List repositories of a registry",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			repos, rr, err := repository.ListRepositories(cmd.Context(), c, registryID)
			if err != nil {
				return apiErr(rr, err)
			}
			if repos == nil {
				repos = []*repository.Repository{}
			}
			sort.SliceStable(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(repos, func() *output.Table {
				t := &output.Table{Headers: []string{"NAME", "SIZE", "UPDATED"}}
				for _, r := range repos {
					t.AddRow(r.Name, humanBytes(r.Size), r.UpdatedAt.Format(time.RFC3339))
				}

				return t
			})
		},
	}
	registryFlag(cmd, &registryID)

	return cmd
}

func newRepositoryGetCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID string
	cmd := &cobra.Command{
		Use:     "get <repository>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a repository",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			r, rr, err := repository.GetRepository(cmd.Context(), c, registryID, args[0])
			if err != nil {
				return apiErr(rr, err)
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(r, func() *output.Table {
				return output.KV("name", r.Name, "size", humanBytes(r.Size), "updated_at", r.UpdatedAt.Format(time.RFC3339))
			})
		},
	}
	registryFlag(cmd, &registryID)

	return cmd
}

func newRepositoryDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		registryID string
		yes        bool
	)
	cmd := &cobra.Command{
		Use:     "delete <repository>",
		Aliases: []string{"rm"},
		Short:   "Delete a repository with all its images",
		Long: `Delete a repository with all its images. The space is released by
garbage collection: 'selectel craas gc start'.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			name := strings.Trim(args[0], "/")
			if err := f.Confirm(yes, "Delete repository %q with all its images?", name); err != nil {
				return err
			}
			if rr, err := repository.DeleteRepository(ctx, c, registryID, name); err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Repository %s deleted", name)

			return nil
		},
	}
	registryFlag(cmd, &registryID)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}
