package secrets

import (
	"fmt"
	"sort"
	"strconv"

	sdk "github.com/selectel/secretsmanager-go/service/secrets"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newVersionCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "version",
		Aliases: []string{"versions"},
		Short:   "Manage versions of a secret",
		Long: `Manage versions of a secret. A version is an immutable value; the current one
is what 'selectel secrets secret access' returns by default.`,
	}
	cmd.AddCommand(
		newVersionListCommand(f),
		newVersionCreateCommand(f),
		newVersionActivateCommand(f),
	)

	return cmd
}

// ---- list ------------------------------------------------------------------

func newVersionListCommand(f *cmdutil.Factory) *cobra.Command {
	var secret string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List versions of a secret (without their values)",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			res, err := c.ListVersions(ctx, secret)
			if err != nil {
				return apiErr(ctx, err)
			}
			versions := res.Versions
			if versions == nil {
				versions = []sdk.VersionMetadata{}
			}
			sort.SliceStable(versions, func(i, j int) bool { return versions[i].VersionID > versions[j].VersionID })
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(versions, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "CURRENT", "CREATED"}}
				for _, v := range versions {
					t.AddRow(v.VersionID, v.IsCurrent, v.CreatedAt)
				}

				return t
			})
		},
	}
	secretFlag(cmd, &secret)

	return cmd
}

func printVersion(f *cmdutil.Factory, v sdk.VersionMetadata) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}

	return p.Print(v, func() *output.Table {
		return output.KV("id", v.VersionID, "current", v.IsCurrent, "created_at", v.CreatedAt)
	})
}

// ---- create ----------------------------------------------------------------

func newVersionCreateCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		secret     string
		valueFile  string
		noActivate bool
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Add a version with a new value and make it current",
		Example: `  printf %s "$NEW_PASSWORD" | selectel secrets version create -s db-password --value-file -

  # Add now, switch later
  selectel secrets version create   -s db-password --value-file ./password --no-activate
  selectel secrets version activate -s db-password 3`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			value, err := readValue(f, valueFile)
			if err != nil {
				return err
			}
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			v, err := c.CreateVersion(ctx, secret, value, !noActivate)
			if err != nil {
				return apiErr(ctx, err)
			}
			f.Progressf("Version %d of secret %s created", v.VersionID, secret)

			// Drops the value, which may be a part of the response.
			return printVersion(f, sdk.VersionMetadata{
				VersionID: uint64(v.VersionID),
				CreatedAt: v.CreatedAt,
				IsCurrent: v.IsCurrent,
			})
		},
	}
	secretFlag(cmd, &secret)
	valueFlag(cmd, &valueFile)
	cmd.Flags().BoolVar(&noActivate, "no-activate", false, "Keep the current version")

	return cmd
}

// ---- activate --------------------------------------------------------------

func newVersionActivateCommand(f *cmdutil.Factory) *cobra.Command {
	var secret string
	cmd := &cobra.Command{
		Use:   "activate <version-id>",
		Short: "Make a version current",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			id, err := strconv.ParseUint(args[0], 10, 64)
			if err != nil {
				return fmt.Errorf("invalid version ID %q: want a number", args[0])
			}
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			v, err := c.ActivateVersion(ctx, secret, id)
			if err != nil {
				return apiErr(ctx, err)
			}
			f.Progressf("Version %d of secret %s is current", id, secret)

			return printVersion(f, v)
		},
	}
	secretFlag(cmd, &secret)

	return cmd
}
