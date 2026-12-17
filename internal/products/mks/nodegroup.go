package mks

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/selectel/mks-go/v2/pkg/mksclient"
	"github.com/selectel/mks-go/v2/pkg/nodegroup"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newNodegroupCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "nodegroup",
		Aliases: []string{"nodegroups", "ng"},
		Short:   "Manage node groups of a cluster",
	}
	cmd.AddCommand(
		newNodegroupListCommand(f),
		newNodegroupGetCommand(f),
		newNodegroupCreateCommand(f),
		newNodegroupResizeCommand(f),
		newNodegroupDeleteCommand(f),
	)

	return cmd
}

func clusterFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVarP(target, "cluster", "c", "", "Cluster ID (required)")
	_ = cmd.MarkFlagRequired("cluster")
}

// ---- list ------------------------------------------------------------------

func newNodegroupListCommand(f *cmdutil.Factory) *cobra.Command {
	var clusterID string
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List node groups of a cluster",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			list, err := nodegroup.List(cmd.Context(), c, clusterID)
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(list, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "STATUS", "TYPE", "SEGMENT", "NODES", "FLAVOR", "AUTOSCALE", "CREATED"}}
				for _, ng := range list {
					t.AddRow(ng.Id, ng.Status, ng.NodegroupType, ng.Segment, len(ng.Nodes),
						flavorOf(ng.CloudNodegroupConfig), autoscaleOf(ng.EnableAutoscale, ng.AutoscaleMinNodes, ng.AutoscaleMaxNodes),
						ng.CreatedAt)
				}

				return t
			})
		},
	}
	clusterFlag(cmd, &clusterID)

	return cmd
}

func flavorOf(c *mksclient.CloudNodegroupConfigInfo) string {
	if c == nil {
		return "-"
	}
	s := c.FlavorId
	if c.LocalVolume {
		s += " (local disk)"
	} else if c.VolumeType != "" {
		s += fmt.Sprintf(" (%dGB %s)", c.VolumeGb, c.VolumeType)
	}

	return output.Stringify(strings.TrimSpace(s))
}

func autoscaleOf(enabled bool, minN, maxN *int64) string {
	if !enabled {
		return "off"
	}

	return fmt.Sprintf("%d-%d", deref(minN), deref(maxN))
}

// ---- get -------------------------------------------------------------------

func newNodegroupGetCommand(f *cmdutil.Factory) *cobra.Command {
	var clusterID string
	cmd := &cobra.Command{
		Use:     "get <nodegroup-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a node group and its nodes",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			ng, err := nodegroup.Get(cmd.Context(), c, clusterID, args[0])
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(ng, func() *output.Table {
				taints := make([]string, 0, len(ng.Taints))
				for _, t := range ng.Taints {
					taints = append(taints, fmt.Sprintf("%s=%s:%s", t.Key, t.Value, t.Effect))
				}
				labels := make([]string, 0, len(ng.Labels))
				for k, v := range ng.Labels {
					labels = append(labels, k+"="+v)
				}
				t := output.KV(
					"id", ng.Id,
					"cluster_id", ng.ClusterId,
					"status", ng.Status,
					"type", ng.NodegroupType,
					"segment", ng.Segment,
					"flavor", flavorOf(ng.CloudNodegroupConfig),
					"preemptible", ng.Preemptible,
					"autoscale", autoscaleOf(ng.EnableAutoscale, ng.AutoscaleMinNodes, ng.AutoscaleMaxNodes),
					"labels", labels,
					"taints", taints,
					"created_at", ng.CreatedAt,
				)
				for _, n := range ng.Nodes {
					t.AddRow("node", fmt.Sprintf("%s  %s  %s", n.Id, n.Hostname, n.Ip))
				}

				return t
			})
		},
	}
	clusterFlag(cmd, &clusterID)

	return cmd
}

// ---- create ----------------------------------------------------------------

type nodegroupCreateOptions struct {
	clusterID    string
	ng           mksclient.NodegroupCreateStruct
	cloud        mksclient.CloudNodegroupConfig
	labels       map[string]string
	taints       []string
	autoscaleMin int64
	autoscaleMax int64
	userDataFile string
	nvidia       bool
	w            waitFlags
}

func newNodegroupCreateCommand(f *cmdutil.Factory) *cobra.Command {
	o := &nodegroupCreateOptions{}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a cloud node group",
		Example: `  # 3 nodes with 2 vCPU / 4 GB RAM / 30 GB fast network disk
  selectel mks nodegroup create -c $CLUSTER --segment uz-1a --count 3 \
    --cpus 2 --ram-mb 4096 --volume-gb 30 --volume-type fast.uz-1a --wait

  # Autoscaled node group with labels and a taint
  selectel mks nodegroup create -c $CLUSTER --segment uz-1a --count 2 \
    --cpus 4 --ram-mb 8192 --volume-gb 50 --volume-type universal.uz-1a \
    --autoscale-min 2 --autoscale-max 6 --label role=worker --taint dedicated=gpu:NoSchedule`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runNodegroupCreate(cmd, f, o)
		},
	}
	clusterFlag(cmd, &o.clusterID)
	fl := cmd.Flags()
	fl.StringVar(&o.ng.Segment, "segment", "", "Availability zone, e.g. uz-1a (required)")
	fl.Int64Var(&o.ng.Count, "count", 1, "Number of nodes")
	fl.Int64Var(&o.cloud.Cpus, "cpus", 0, "vCPUs per node")
	fl.Int64Var(&o.cloud.RamMb, "ram-mb", 0, "RAM per node, MB")
	fl.Int64Var(&o.cloud.VolumeGb, "volume-gb", 0, "Boot disk size, GB")
	fl.StringVar(&o.cloud.VolumeType, "volume-type", "", "Network disk type, e.g. fast.uz-1a, universal.uz-1a, basic.uz-1a")
	fl.BoolVar(&o.cloud.LocalVolume, "local-volume", false, "Use a local disk instead of a network volume")
	fl.StringVar(&o.cloud.FlavorId, "flavor-id", "", "Pre-created flavor ID (instead of --cpus/--ram-mb)")
	fl.StringVar(&o.cloud.KeypairName, "keypair", "", "SSH key pair name for the nodes")
	fl.StringVar(&o.cloud.AffinityPolicy, "affinity-policy", "", "Nodes affinity policy")
	fl.BoolVar(&o.ng.Preemptible, "preemptible", false, "Use preemptible nodes")
	fl.StringToStringVar(&o.labels, "label", nil, "Kubernetes label key=value (repeatable)")
	fl.StringArrayVar(&o.taints, "taint", nil, "Kubernetes taint key=value:Effect (repeatable)")
	fl.Int64Var(&o.autoscaleMin, "autoscale-min", 0, "Enable autoscaling with this minimum of nodes")
	fl.Int64Var(&o.autoscaleMax, "autoscale-max", 0, "Enable autoscaling with this maximum of nodes")
	fl.StringVar(&o.ng.Cidr, "cidr", "", "CIDR of the node group")
	fl.StringVar(&o.userDataFile, "user-data-file", "", "File with a cloud-init script run on node boot")
	fl.BoolVar(&o.nvidia, "install-nvidia-device-plugin", false, "Install the NVIDIA device plugin (GPU nodes)")
	_ = cmd.MarkFlagRequired("segment")
	o.w.register(cmd)

	return cmd
}

// request validates the flags and builds the API request.
func (o *nodegroupCreateOptions) request(cmd *cobra.Command) (mksclient.NodegroupCreateStruct, error) {
	ng := o.ng
	cloud := o.cloud
	ng.CloudNodegroupConfig = &cloud
	if len(o.labels) > 0 {
		ng.Labels = &o.labels
	}
	if len(o.taints) > 0 {
		parsed, err := parseTaints(o.taints)
		if err != nil {
			return ng, err
		}
		ng.Taints = &parsed
	}
	fl := cmd.Flags()
	if fl.Changed("autoscale-min") || fl.Changed("autoscale-max") {
		ng.EnableAutoscale = new(true)
		ng.AutoscaleMinNodes = &o.autoscaleMin
		ng.AutoscaleMaxNodes = &o.autoscaleMax
	}
	if fl.Changed("install-nvidia-device-plugin") {
		ng.InstallNvidiaDevicePlugin = &o.nvidia
	}
	if o.userDataFile != "" {
		data, err := os.ReadFile(o.userDataFile)
		if err != nil {
			return ng, err
		}
		ng.UserData = base64.StdEncoding.EncodeToString(data)
	}

	return ng, nil
}

func runNodegroupCreate(cmd *cobra.Command, f *cmdutil.Factory, o *nodegroupCreateOptions) error {
	ctx := cmd.Context()
	ng, err := o.request(cmd)
	if err != nil {
		return err
	}
	c, err := newClient(ctx, f, "")
	if err != nil {
		return err
	}
	tracker, err := newTaskTracker(ctx, c, o.clusterID)
	if err != nil {
		return err
	}
	before, err := nodegroup.List(ctx, c, o.clusterID)
	if err != nil {
		return err
	}

	if err := nodegroup.Create(ctx, c, o.clusterID, []mksclient.NodegroupCreateStruct{ng}); err != nil {
		return err
	}

	// The API answers 204 without the id: find the new node group.
	after, err := nodegroup.List(ctx, c, o.clusterID)
	if err != nil {
		return err
	}
	newID := newNodegroupID(before, after)
	if newID == "" {
		f.Progressf("Node group creation requested in cluster %s", o.clusterID)
	} else {
		f.Progressf("Node group %s is being created in cluster %s", newID, o.clusterID)
	}

	if o.w.wait {
		if err := tracker.Wait(ctx, f, o.w); err != nil {
			return err
		}
	}
	if newID == "" {
		return nil
	}
	got, err := nodegroup.Get(ctx, c, o.clusterID, newID)
	if err != nil {
		return err
	}
	p, err := f.Printer()
	if err != nil {
		return err
	}

	return p.Print(got, func() *output.Table {
		return output.KV("id", got.Id, "status", got.Status, "segment", got.Segment, "nodes", len(got.Nodes))
	})
}

// newNodegroupID returns the id present in after but not in before.
func newNodegroupID(before, after []mksclient.NodegroupListItem) string {
	known := make(map[string]bool, len(before))
	for _, x := range before {
		known[x.Id] = true
	}
	for _, x := range after {
		if !known[x.Id] {
			return x.Id
		}
	}

	return ""
}

func parseTaints(in []string) ([]mksclient.NodegroupTaint, error) {
	out := make([]mksclient.NodegroupTaint, 0, len(in))
	for _, s := range in {
		kv, effect, ok := strings.Cut(s, ":")
		if !ok {
			return nil, fmt.Errorf("taint %q: want key=value:Effect", s)
		}
		key, value, _ := strings.Cut(kv, "=")
		switch effect {
		case "NoSchedule", "PreferNoSchedule", "NoExecute":
		default:
			return nil, fmt.Errorf("taint %q: effect must be NoSchedule, PreferNoSchedule or NoExecute", s)
		}
		if key == "" {
			return nil, fmt.Errorf("taint %q: empty key", s)
		}
		out = append(out, mksclient.NodegroupTaint{Key: key, Value: value, Effect: mksclient.NodegroupTaintEffect(effect)})
	}

	return out, nil
}

// ---- resize ----------------------------------------------------------------

func newNodegroupResizeCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		clusterID string
		desired   int64
		w         waitFlags
	)
	cmd := &cobra.Command{
		Use:     "resize <nodegroup-id>",
		Aliases: []string{"scale"},
		Short:   "Change the number of nodes in a node group",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			tracker, err := newTaskTracker(ctx, c, clusterID)
			if err != nil {
				return err
			}
			if err := nodegroup.Resize(ctx, c, clusterID, args[0], desired); err != nil {
				return err
			}
			f.Progressf("Resize of node group %s to %d nodes requested", args[0], desired)
			if w.wait {
				return tracker.Wait(ctx, f, w)
			}

			return nil
		},
	}
	clusterFlag(cmd, &clusterID)
	cmd.Flags().Int64Var(&desired, "count", 0, "Desired number of nodes (required)")
	_ = cmd.MarkFlagRequired("count")
	w.register(cmd)

	return cmd
}

// ---- delete ----------------------------------------------------------------

func newNodegroupDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		clusterID string
		yes       bool
		w         waitFlags
	)
	cmd := &cobra.Command{
		Use:     "delete <nodegroup-id>",
		Aliases: []string{"rm"},
		Short:   "Delete a node group",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete node group %s of cluster %s with all its nodes?", args[0], clusterID); err != nil {
				return err
			}
			if err := nodegroup.Delete(ctx, c, clusterID, args[0]); err != nil {
				return err
			}
			f.Progressf("Deletion of node group %s requested", args[0])
			if w.wait {
				return waitNodegroupGone(ctx, f, w, c, clusterID, args[0])
			}

			return nil
		},
	}
	clusterFlag(cmd, &clusterID)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}
