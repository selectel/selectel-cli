package craas

import (
	"context"
	"fmt"
	"sort"
	"time"

	clientv1 "github.com/selectel/craas-go/pkg/v1/client"
	"github.com/selectel/craas-go/pkg/v1/registry"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/selectel/selectel-cli/pkg/waiter"
	"github.com/spf13/cobra"
)

func newRegistryCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "registry",
		Aliases: []string{"registries"},
		Short:   "Manage registries",
	}
	cmd.AddCommand(
		newRegistryListCommand(f),
		newRegistryGetCommand(f),
		newRegistryCreateCommand(f),
		newRegistryDeleteCommand(f),
		newRegistryWaitCommand(f),
	)

	return cmd
}

// registryView is a registry with the address docker uses for it.
type registryView struct {
	*registry.Registry
	Endpoint string `json:"endpoint"`
}

func viewOf(c *clientv1.ServiceClient, r *registry.Registry) registryView {
	v := registryView{Registry: r}
	if host, err := registryHost(c.Endpoint()); err == nil {
		v.Endpoint = host + "/" + r.Name
	}

	return v
}

// ---- list ------------------------------------------------------------------

func newRegistryListCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List registries of the project",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			regs, rr, err := registry.List(cmd.Context(), c)
			if err != nil {
				return apiErr(rr, err)
			}
			sort.SliceStable(regs, func(i, j int) bool { return regs[i].Name < regs[j].Name })
			views := make([]registryView, 0, len(regs))
			for _, r := range regs {
				views = append(views, viewOf(c, r))
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(views, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "NAME", "STATUS", "SIZE", "USED", "ENDPOINT", "CREATED"}}
				for _, v := range views {
					t.AddRow(v.ID, v.Name, v.Status, humanBytes(v.Size), fmt.Sprintf("%.1f%%", v.Used), v.Endpoint,
						v.CreatedAt.Format(time.RFC3339))
				}

				return t
			})
		},
	}
}

// ---- get -------------------------------------------------------------------

func newRegistryGetCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "get <registry-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a registry",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f)
			if err != nil {
				return err
			}
			r, rr, err := registry.Get(cmd.Context(), c, args[0])
			if err != nil {
				return apiErr(rr, err)
			}

			return printRegistry(f, c, r)
		},
	}
}

func printRegistry(f *cmdutil.Factory, c *clientv1.ServiceClient, r *registry.Registry) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}
	v := viewOf(c, r)

	return p.Print(v, func() *output.Table {
		return output.KV(
			"id", r.ID,
			"name", r.Name,
			"status", r.Status,
			"endpoint", v.Endpoint,
			"size", humanBytes(r.Size),
			"size_limit", humanBytes(r.SizeLimit),
			"used", fmt.Sprintf("%.1f%%", r.Used),
			"created_at", r.CreatedAt.Format(time.RFC3339),
		)
	})
}

// ---- create ----------------------------------------------------------------

func newRegistryCreateCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		name string
		w    waitFlags
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a registry",
		Long: `Create a registry. The name becomes part of image references:
<registry-host>/<name>/<repository>:<tag>.`,
		Example: `  selectel craas registry create --name my-registry --wait`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			f.Progressf("Creating registry %q...", name)
			r, rr, err := registry.Create(ctx, c, name)
			if err != nil {
				return apiErr(rr, err)
			}
			if w.wait {
				f.Progressf("Waiting for registry %s to become ACTIVE...", r.ID)
				r, err = waitRegistryActive(ctx, f, w, c, r.ID)
				if err != nil {
					return err
				}
			}

			return printRegistry(f, c, r)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Registry name (required)")
	_ = cmd.MarkFlagRequired("name")
	w.register(cmd)

	return cmd
}

// ---- delete ----------------------------------------------------------------

func newRegistryDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		yes bool
		w   waitFlags
	)
	cmd := &cobra.Command{
		Use:     "delete <registry-id>",
		Aliases: []string{"rm"},
		Short:   "Delete a registry with all its repositories and images",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			r, rr, err := registry.Get(ctx, c, args[0])
			if err != nil {
				return apiErr(rr, err)
			}
			if err := f.Confirm(yes, "Delete registry %q (%s) with all its images?", r.Name, r.ID); err != nil {
				return err
			}
			if rr, err := registry.Delete(ctx, c, r.ID); err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Deletion of registry %s requested", r.ID)
			if w.wait {
				return waitRegistryDeleted(ctx, f, w, c, r.ID)
			}

			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}

// ---- wait ------------------------------------------------------------------

func newRegistryWaitCommand(f *cmdutil.Factory) *cobra.Command {
	w := waitFlags{wait: true, timeout: 30 * time.Minute, interval: 5 * time.Second}
	var deleted bool
	cmd := &cobra.Command{
		Use:   "wait <registry-id>",
		Short: "Wait until a registry is ACTIVE (or deleted with --deleted)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f)
			if err != nil {
				return err
			}
			if deleted {
				return waitRegistryDeleted(ctx, f, w, c, args[0])
			}
			_, err = waitRegistryActive(ctx, f, w, c, args[0])

			return err
		},
	}
	cmd.Flags().BoolVar(&deleted, "deleted", false, "Wait until the registry is deleted")
	cmd.Flags().DurationVar(&w.timeout, "timeout", w.timeout, "Maximum time to wait")
	cmd.Flags().DurationVar(&w.interval, "interval", w.interval, "Polling interval")

	return cmd
}

func (w *waitFlags) options(f *cmdutil.Factory) waiter.Options {
	return waiter.Options{
		Interval: w.interval,
		Timeout:  w.timeout,
		OnStatus: func(s string) {
			if s != "" {
				f.Progressf("  %s", s)
			}
		},
	}
}

// waitRegistryActive polls until the registry is ACTIVE. CREATING, DELETING,
// GARBAGE_COLLECTION and statuses newer than the SDK are transitional.
func waitRegistryActive(ctx context.Context, f *cmdutil.Factory, w waitFlags, c *clientv1.ServiceClient, id string) (*registry.Registry, error) {
	var got *registry.Registry
	err := waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		r, rr, err := registry.Get(ctx, c, id)
		if err != nil {
			return "", false, apiErr(rr, err)
		}
		got = r
		if r.Status == registry.StatusError {
			return "", true, fmt.Errorf("registry %s is in ERROR", id)
		}

		return "registry is " + string(r.Status), r.Status == registry.StatusActive, nil
	})

	return got, err
}

// waitRegistryDeleted polls until the registry returns 404.
func waitRegistryDeleted(ctx context.Context, f *cmdutil.Factory, w waitFlags, c *clientv1.ServiceClient, id string) error {
	return waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		r, rr, err := registry.Get(ctx, c, id)
		if err = apiErr(rr, err); isNotFound(err) {
			return "registry is deleted", true, nil
		}
		if err != nil {
			return "", false, err
		}
		if r.Status == registry.StatusError {
			return "", true, fmt.Errorf("registry %s is in ERROR", id)
		}

		return "registry is " + string(r.Status), false, nil
	})
}

// humanBytes renders a size in binary units.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}

	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
