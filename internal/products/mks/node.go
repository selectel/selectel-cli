package mks

import (
	"github.com/selectel/mks-go/v2/pkg/node"
	"github.com/selectel/mks-go/v2/pkg/nodegroup"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newNodeCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "node",
		Aliases: []string{"nodes"},
		Short:   "Manage nodes of a node group",
	}
	cmd.AddCommand(
		newNodeListCommand(f),
		newNodeGetCommand(f),
		newNodeReinstallCommand(f),
		newNodeDeleteCommand(f),
	)

	return cmd
}

func nodeScopeFlags(cmd *cobra.Command, clusterID, nodegroupID *string) {
	clusterFlag(cmd, clusterID)
	cmd.Flags().StringVarP(nodegroupID, "nodegroup", "n", "", "Node group ID (required)")
	_ = cmd.MarkFlagRequired("nodegroup")
}

func newNodeListCommand(f *cmdutil.Factory) *cobra.Command {
	var clusterID, nodegroupID string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List nodes of a node group",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			ng, err := nodegroup.Get(cmd.Context(), c, clusterID, nodegroupID)
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(ng.Nodes, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "HOSTNAME", "IP", "VERSION", "SERVER ID", "CREATED"}}
				for _, n := range ng.Nodes {
					t.AddRow(n.Id, n.Hostname, n.Ip, n.KubeVersion, n.ProviderServerId, n.CreatedAt)
				}

				return t
			})
		},
	}
	nodeScopeFlags(cmd, &clusterID, &nodegroupID)

	return cmd
}

func newNodeGetCommand(f *cmdutil.Factory) *cobra.Command {
	var clusterID, nodegroupID string
	cmd := &cobra.Command{
		Use:     "get <node-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a node",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			n, err := node.Get(cmd.Context(), c, clusterID, nodegroupID, args[0])
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(n, func() *output.Table {
				return output.KV("id", n.Id, "hostname", n.Hostname, "ip", n.Ip, "kube_version", n.KubeVersion,
					"nodegroup_id", n.NodegroupId, "provider_server_id", n.ProviderServerId,
					"created_at", n.CreatedAt, "updated_at", n.UpdatedAt)
			})
		},
	}
	nodeScopeFlags(cmd, &clusterID, &nodegroupID)

	return cmd
}

func newNodeReinstallCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		clusterID, nodegroupID string
		yes                    bool
		w                      waitFlags
	)
	cmd := &cobra.Command{
		Use:   "reinstall <node-id>",
		Short: "Reinstall a node",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Reinstall node %s? Its local data will be lost.", args[0]); err != nil {
				return err
			}
			tracker, err := newTaskTracker(ctx, c, clusterID)
			if err != nil {
				return err
			}
			if err := node.Reinstall(ctx, c, clusterID, nodegroupID, args[0]); err != nil {
				return err
			}
			f.Progressf("Reinstall of node %s requested", args[0])
			if w.wait {
				return tracker.Wait(ctx, f, w)
			}

			return nil
		},
	}
	nodeScopeFlags(cmd, &clusterID, &nodegroupID)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}

func newNodeDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		clusterID, nodegroupID string
		yes                    bool
		w                      waitFlags
	)
	cmd := &cobra.Command{
		Use:     "delete <node-id>",
		Aliases: []string{"rm"},
		Short:   "Delete a node (the node group shrinks by one)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete node %s?", args[0]); err != nil {
				return err
			}
			tracker, err := newTaskTracker(ctx, c, clusterID)
			if err != nil {
				return err
			}
			if err := node.Delete(ctx, c, clusterID, nodegroupID, args[0]); err != nil {
				return err
			}
			f.Progressf("Deletion of node %s requested", args[0])
			if w.wait {
				return tracker.Wait(ctx, f, w)
			}

			return nil
		},
	}
	nodeScopeFlags(cmd, &clusterID, &nodegroupID)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}
