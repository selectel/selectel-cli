package craas

import (
	"github.com/selectel/craas-go/pkg/v1/gc"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newGCCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "gc",
		Aliases: []string{"garbage-collection"},
		Short:   "Release the space of deleted images",
	}
	cmd.AddCommand(newGCSizeCommand(f), newGCStartCommand(f))

	return cmd
}

func newGCSizeCommand(f *cmdutil.Factory) *cobra.Command {
	var registryID string
	cmd := &cobra.Command{
		Use:   "size",
		Short: "Show how much space garbage collection would release",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			size, rr, err := gc.GetGarbageSize(cmd.Context(), c, registryID)
			if err != nil {
				return apiErr(rr, err)
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(size, func() *output.Table {
				return output.KV(
					"non_referenced", humanBytes(size.NonReferenced),
					"untagged", humanBytes(size.Untagged),
					"summary", humanBytes(size.Summary),
				)
			})
		},
	}
	registryFlag(cmd, &registryID)

	return cmd
}

func newGCStartCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		registryID     string
		deleteUntagged bool
		yes            bool
		w              waitFlags
	)
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start garbage collection in a registry",
		Long: `Start garbage collection in a registry. The registry is in the
GARBAGE_COLLECTION status until it finishes; pushes are not accepted then.`,
		Example: `  selectel craas gc start -r $REGISTRY --delete-untagged --wait`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			if deleteUntagged {
				if err := f.Confirm(yes, "Delete all untagged images of registry %s?", registryID); err != nil {
					return err
				}
			}
			rr, err := gc.StartGarbageCollection(ctx, c, registryID, &gc.StartGCOpts{DeleteUntagged: deleteUntagged})
			if err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Garbage collection in registry %s started", registryID)
			if w.wait {
				_, err = waitRegistryActive(ctx, f, w, c, registryID)

				return err
			}

			return nil
		},
	}
	registryFlag(cmd, &registryID)
	cmd.Flags().BoolVar(&deleteUntagged, "delete-untagged", false, "Also delete images without tags")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation with --delete-untagged")
	w.register(cmd)

	return cmd
}
