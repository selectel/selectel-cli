package secrets

import (
	"context"
	"fmt"
	"sort"

	sdk "github.com/selectel/secretsmanager-go/service/secrets"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newSecretCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secret",
		Short: "Manage secrets",
	}
	cmd.AddCommand(
		newSecretListCommand(f),
		newSecretGetCommand(f),
		newSecretAccessCommand(f),
		newSecretCreateCommand(f),
		newSecretUpdateCommand(f),
		newSecretDeleteCommand(f),
	)

	return cmd
}

// ---- list ------------------------------------------------------------------

func newSecretListCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List secrets of the project",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			res, err := c.List(ctx)
			if err != nil {
				return apiErr(ctx, err)
			}
			keys := res.Keys
			if keys == nil {
				keys = []sdk.Key{}
			}
			sort.SliceStable(keys, func(i, j int) bool { return keys[i].Name < keys[j].Name })
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(keys, func() *output.Table {
				t := &output.Table{Headers: []string{"NAME", "DESCRIPTION", "CREATED"}}
				for _, k := range keys {
					t.AddRow(k.Name, k.Metadata.Description, k.Metadata.CreatedAt)
				}

				return t
			})
		},
	}
}

// ---- get -------------------------------------------------------------------

func newSecretGetCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "get <secret>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a secret (without its value)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}

			return printSecret(cmd.Context(), f, c, args[0])
		},
	}
}

// printSecret reads the secret through the list of its versions: unlike
// Service.Get, that response does not contain the value.
func printSecret(ctx context.Context, f *cmdutil.Factory, c *sdk.Service, name string) error {
	s, err := c.ListVersions(ctx, name)
	if err != nil {
		return apiErr(ctx, err)
	}
	p, err := f.Printer()
	if err != nil {
		return err
	}

	return p.Print(s, func() *output.Table {
		current := ""
		for _, v := range s.Versions {
			if v.IsCurrent {
				current = fmt.Sprint(v.VersionID)
			}
		}

		return output.KV(
			"name", s.Name,
			"description", s.Description,
			"current_version", current,
			"versions", len(s.Versions),
			"created_at", s.CreatedAt,
		)
	})
}

// ---- access ----------------------------------------------------------------

func newSecretAccessCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		version uint64
		file    string
	)
	cmd := &cobra.Command{
		Use:   "access <secret>",
		Short: "Print the value of a secret",
		Long: `Print the value of a secret: the current version or the one set with --version.
The value is written as is, without a trailing newline; --output does not apply.`,
		Example: `  DB_PASSWORD="$(selectel secrets secret access db-password)"
  selectel secrets secret access db-password --version 2
  selectel secrets secret access tls-key --file ./tls.key`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			var v sdk.SecretVersion
			if cmd.Flags().Changed("version") {
				v, err = c.GetVersion(ctx, args[0], version)
			} else {
				var s sdk.Secret
				s, err = c.Get(ctx, args[0])
				v = s.Version
			}
			if err != nil {
				return apiErr(ctx, err)
			}
			value, err := v.DecodedValue()
			if err != nil {
				return apiErr(ctx, err)
			}
			if err := f.WriteRaw(file, value); err != nil {
				return err
			}
			if file != "" {
				f.Progressf("Value of secret %s written to %s", args[0], file)
			}

			return nil
		},
	}
	cmd.Flags().Uint64Var(&version, "version", 0, "Version ID (default: the current version)")
	cmd.Flags().StringVarP(&file, "file", "f", "", "Write to this file (mode 0600) instead of stdout")

	return cmd
}

// ---- create ----------------------------------------------------------------

func newSecretCreateCommand(f *cmdutil.Factory) *cobra.Command {
	var name, description, valueFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a secret with its first version",
		Example: `  # From a file
  selectel secrets secret create --name tls-key --value-file ./tls.key

  # From stdin; printf, unlike echo, does not add a newline to the value
  printf %s "$DB_PASSWORD" | selectel secrets secret create --name db-password --value-file -`,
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
			// The API rejects a taken name but still overwrites the description
			// of the existing secret, so check the name first. If the check
			// itself fails, e.g. without the right to read, let the API decide.
			if _, err := c.ListVersions(ctx, name); err == nil {
				return fmt.Errorf("secret %q already exists; to change its value, run 'selectel secrets version create -s %s'", name, name)
			}
			if err := c.Create(ctx, sdk.UserSecret{Key: name, Description: description, Value: value}); err != nil {
				return apiErr(ctx, err)
			}
			f.Progressf("Secret %s created", name)

			return printSecret(ctx, f, c, name)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Secret name (required)")
	_ = cmd.MarkFlagRequired("name")
	cmd.Flags().StringVar(&description, "description", "", "Description")
	valueFlag(cmd, &valueFile)

	return cmd
}

// ---- update ----------------------------------------------------------------

func newSecretUpdateCommand(f *cmdutil.Factory) *cobra.Command {
	var description string
	cmd := &cobra.Command{
		Use:   "update <secret>",
		Short: "Change the description of a secret",
		Long: `Change the description of a secret; an empty one clears it. To change the
value, add a version: 'selectel secrets version create'.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			if err := c.Update(ctx, sdk.UserSecret{Key: args[0], Description: description}); err != nil {
				return apiErr(ctx, err)
			}
			f.Progressf("Secret %s updated", args[0])

			return printSecret(ctx, f, c, args[0])
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "New description (required)")
	_ = cmd.MarkFlagRequired("description")

	return cmd
}

// ---- delete ----------------------------------------------------------------

func newSecretDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete <secret>",
		Aliases: []string{"rm"},
		Short:   "Delete a secret with all its versions",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete secret %q with all its versions?", args[0]); err != nil {
				return err
			}
			if err := c.Delete(ctx, args[0]); err != nil {
				return apiErr(ctx, err)
			}
			f.Progressf("Secret %s deleted", args[0])

			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}
