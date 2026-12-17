package mks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	mksv2 "github.com/selectel/mks-go/v2/pkg"
	"github.com/selectel/mks-go/v2/pkg/cluster"
	"github.com/selectel/mks-go/v2/pkg/kubeversion"
	"github.com/selectel/mks-go/v2/pkg/mksclient"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newClusterCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "cluster",
		Aliases: []string{"clusters"},
		Short:   "Manage Kubernetes clusters",
	}
	cmd.AddCommand(
		newClusterListCommand(f),
		newClusterGetCommand(f),
		newClusterCreateCommand(f),
		newClusterDeleteCommand(f),
		newClusterKubeconfigCommand(f),
		newClusterUpgradeCommand(f),
		newClusterRotateCertsCommand(f),
		newClusterWaitCommand(f),
	)

	return cmd
}

// ---- list ------------------------------------------------------------------

func newClusterListCommand(f *cmdutil.Factory) *cobra.Command {
	var allRegions bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List clusters",
		Long:    "List clusters of the project. Without --region (and no region in the profile) all regions are queried.",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			s, err := f.Session()
			if err != nil {
				return err
			}

			regions := []string{s.Region()}
			if allRegions || s.Region() == "" {
				regions, err = s.ServiceRegions(ctx, ServiceType)
				if err != nil {
					return err
				}
			}

			clusters, err := listClusters(ctx, f, regions)
			if err != nil {
				return err
			}

			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(clusters, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "NAME", "REGION", "STATUS", "VERSION", "TYPE", "API IP"}}
				for _, c := range clusters {
					t.AddRow(c.Id, c.Name, c.Pool, c.Status, c.KubeVersion, c.ClusterType, c.KubeApiIp)
				}

				return t
			})
		},
	}
	cmd.Flags().BoolVar(&allRegions, "all-regions", false, "Query all regions even if a region is configured")

	return cmd
}

func listClusters(ctx context.Context, f *cmdutil.Factory, regions []string) ([]mksclient.Cluster, error) {
	type result struct {
		region   string
		clusters []mksclient.Cluster
		err      error
	}
	results := make([]result, len(regions))

	var wg sync.WaitGroup
	for i, region := range regions {
		wg.Go(func() {
			results[i] = result{region: region}

			c, err := newClient(ctx, f, region)
			if err != nil {
				results[i].err = err

				return
			}
			resp, err := c.MKSClient.ListClustersV2WithResponse(ctx)
			if err != nil {
				results[i].err = err

				return
			}
			if resp.JSON200 == nil {
				results[i].err = mksclient.HandleAPIErrorsWithBody(resp.StatusCode(), resp.Status(), resp.Body, resp.JSON500)

				return
			}
			results[i].clusters = deref(resp.JSON200.Clusters)
		})
	}
	wg.Wait()

	var all []mksclient.Cluster
	var errs []string
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", r.region, r.err))

			continue
		}
		all = append(all, r.clusters...)
	}
	// One unavailable region must not hide the clusters of the others.
	if len(errs) > 0 {
		if len(errs) == len(regions) {
			return nil, fmt.Errorf("list clusters: %s", strings.Join(errs, "; "))
		}
		for _, e := range errs {
			f.Progressf("Warning: %s", e)
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Pool != all[j].Pool {
			return all[i].Pool < all[j].Pool
		}

		return all[i].Name < all[j].Name
	})
	if all == nil {
		all = []mksclient.Cluster{}
	}

	return all, nil
}

// ---- get -------------------------------------------------------------------

func newClusterGetCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "get <cluster-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a cluster",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			cl, err := cluster.Get(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}

			return printCluster(f, cl)
		},
	}
}

func printCluster(f *cmdutil.Factory, c *mksclient.ClusterDetailed) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}

	return p.Print(c, func() *output.Table {
		return output.KV(
			"id", c.Id,
			"name", c.Name,
			"status", c.Status,
			"region", c.Pool,
			"kube_version", c.KubeVersion,
			"cluster_type", c.ClusterType,
			"network_type", c.NetworkType,
			"cni_type", c.CniType,
			"kube_api_ip", c.KubeApiIp,
			"private_kube_api", c.PrivateKubeApi,
			"network_id", c.NetworkId,
			"subnet_id", c.SubnetId,
			"kube_pods_cidr", c.KubePodsCidr,
			"kube_service_cidr", c.KubeServiceCidr,
			"enable_autorepair", c.EnableAutorepair,
			"enable_patch_version_auto_upgrade", c.EnablePatchVersionAutoUpgrade,
			"maintenance_window", c.MaintenanceWindowStart+" - "+c.MaintenanceWindowEnd+" UTC",
			"feature_gates", c.KubernetesOptions.FeatureGates,
			"admission_controllers", c.KubernetesOptions.AdmissionControllers,
			"created_at", c.CreatedAt,
			"updated_at", c.UpdatedAt,
		)
	})
}

// ---- create ----------------------------------------------------------------

var workersTypes = map[string]string{
	"CLOUD":     string(mksclient.ClusterDetailedNetworkTypeSTANDARD),
	"DEDICATED": string(mksclient.ClusterDetailedNetworkTypeL3VPN),
}

type clusterCreateOptions struct {
	opts        mksclient.ClusterCreateStruct
	clusterType string
	workersType string
	autorepair  bool
	autoUpgrade bool
	podsCIDR    string
	svcCIDR     string
	subnetCIDR  string
	featureGate []string
	admission   []string
	w           waitFlags
}

func newClusterCreateCommand(f *cmdutil.Factory) *cobra.Command {
	o := &clusterCreateOptions{}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a cluster",
		Long: `Create a managed Kubernetes cluster in --region.

The cluster is created without node groups; add them with
'selectel mks nodegroup create'.`,
		Example: `  # Basic (single master) cluster with the default Kubernetes version
  selectel mks cluster create --region uz-1 --name dev

  # Highly available cluster, wait until it is ready
  selectel mks cluster create --region uz-2 --name prod --type HIGH_AVAILABILITY \
    --kube-version 1.31.4 --maintenance-window-start 01:00:00 --wait`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runClusterCreate(cmd, f, o)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&o.opts.Name, "name", "", "Cluster name (required)")
	fl.StringVar(&o.opts.KubeVersion, "kube-version", "", "Kubernetes version x.y.z (default: the region default)")
	fl.StringVar(&o.clusterType, "type", "BASIC", "Cluster type: BASIC, HIGH_AVAILABILITY, HIGH_AVAILABILITY_MULTI_AZ")
	fl.StringVar(&o.workersType, "workers-type", "CLOUD", "Worker nodes: CLOUD or DEDICATED (dedicated servers, L3VPN)")
	fl.StringVar(&o.opts.NetworkId, "network-id", "", "Existing private network ID")
	fl.StringVar(&o.opts.SubnetId, "subnet-id", "", "Existing private subnet ID")
	fl.StringVar(&o.subnetCIDR, "subnet-cidr", "", "CIDR of the node subnet the service creates")
	fl.StringVar(&o.opts.CloudSubnetCidr, "cloud-subnet-cidr", "", "Masters subnet CIDR (DEDICATED workers only)")
	fl.StringVar(&o.podsCIDR, "kube-pods-cidr", "", "Pods CIDR (default 10.10.0.0/16)")
	fl.StringVar(&o.svcCIDR, "kube-service-cidr", "", "Services CIDR (default 10.96.0.0/12)")
	fl.BoolVar(&o.opts.PrivateKubeApi, "private-kube-api", false, "Make the Kubernetes API reachable only from the private network")
	fl.StringVar(&o.opts.MaintenanceWindowStart, "maintenance-window-start", "", "UTC start of the maintenance window, hh:mm:ss")
	fl.BoolVar(&o.autorepair, "enable-autorepair", true, "Reinstall unhealthy worker nodes automatically")
	fl.BoolVar(&o.autoUpgrade, "enable-patch-version-auto-upgrade", true, "Upgrade patch versions automatically")
	fl.StringSliceVar(&o.featureGate, "feature-gate", nil, "Kubernetes feature gate to enable (repeatable)")
	fl.StringSliceVar(&o.admission, "admission-controller", nil, "Admission controller to enable (repeatable)")
	_ = cmd.MarkFlagRequired("name")
	o.w.register(cmd)

	return cmd
}

func runClusterCreate(cmd *cobra.Command, f *cmdutil.Factory, o *clusterCreateOptions) error {
	ctx := cmd.Context()
	s, err := f.Session()
	if err != nil {
		return err
	}
	c, err := newClient(ctx, f, "")
	if err != nil {
		return err
	}
	opts := o.opts
	opts.Pool = s.Region()
	if err := o.apply(cmd, &opts); err != nil {
		return err
	}
	if opts.KubeVersion == "" {
		opts.KubeVersion, err = defaultKubeVersion(ctx, c)
		if err != nil {
			return err
		}
	}

	f.Progressf("Creating cluster %q (Kubernetes %s) in %s...", opts.Name, opts.KubeVersion, opts.Pool)
	cl, err := cluster.Create(ctx, c, &opts)
	if err != nil {
		return err
	}
	if o.w.wait {
		f.Progressf("Waiting for cluster %s to become ACTIVE...", cl.Id)
		cl, err = waitClusterActive(ctx, f, o.w, c, cl.Id)
		if err != nil {
			return err
		}
	}

	return printCluster(f, cl)
}

// apply validates the flags and copies them into the request.
func (o *clusterCreateOptions) apply(cmd *cobra.Command, opts *mksclient.ClusterCreateStruct) error {
	ct := mksclient.ClusterCreateStructClusterType(strings.ToUpper(o.clusterType))
	switch ct {
	case mksclient.ClusterCreateStructClusterTypeBASIC,
		mksclient.ClusterCreateStructClusterTypeHIGHAVAILABILITY,
		mksclient.ClusterCreateStructClusterTypeHIGHAVAILABILITYMULTIAZ:
	default:
		return fmt.Errorf("--type must be BASIC, HIGH_AVAILABILITY or HIGH_AVAILABILITY_MULTI_AZ")
	}
	opts.ClusterType = &ct
	opts.Basic = ct == mksclient.ClusterCreateStructClusterTypeBASIC

	nt, ok := workersTypes[strings.ToUpper(o.workersType)]
	if !ok {
		return fmt.Errorf("--workers-type must be CLOUD or DEDICATED")
	}
	opts.NetworkType = nt

	fl := cmd.Flags()
	if fl.Changed("enable-autorepair") {
		opts.EnableAutorepair = &o.autorepair
	}
	if fl.Changed("enable-patch-version-auto-upgrade") {
		opts.EnablePatchVersionAutoUpgrade = &o.autoUpgrade
	}
	opts.KubePodsCidr = nonEmpty(o.podsCIDR)
	opts.KubeServiceCidr = nonEmpty(o.svcCIDR)
	opts.SubnetCidr = nonEmpty(o.subnetCIDR)
	if len(o.featureGate) > 0 || len(o.admission) > 0 {
		opts.KubernetesOptions = &mksclient.KubernetesOptions{
			FeatureGates:         o.featureGate,
			AdmissionControllers: o.admission,
		}
	}

	return nil
}

func defaultKubeVersion(ctx context.Context, c *mksv2.ServiceClient) (string, error) {
	versions, err := kubeversion.List(ctx, c)
	if err != nil {
		return "", fmt.Errorf("get Kubernetes versions: %w", err)
	}
	for _, v := range versions {
		if deref(v.IsDefault) && v.Version != nil {
			return *v.Version, nil
		}
	}

	return "", fmt.Errorf("no default Kubernetes version in this region, pass --kube-version")
}

// ---- delete ----------------------------------------------------------------

func newClusterDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		yes bool
		w   waitFlags
	)
	cmd := &cobra.Command{
		Use:     "delete <cluster-id>",
		Aliases: []string{"rm"},
		Short:   "Delete a cluster with all its node groups",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			cl, err := cluster.Get(ctx, c, args[0])
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete cluster %q (%s) and all its node groups?", cl.Name, cl.Id); err != nil {
				return err
			}
			if err := cluster.Delete(ctx, c, cl.Id); err != nil {
				return err
			}
			f.Progressf("Deletion of cluster %s requested", cl.Id)
			if w.wait {
				return waitClusterDeleted(ctx, f, w, c, cl.Id)
			}

			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}

// ---- kubeconfig ------------------------------------------------------------

func newClusterKubeconfigCommand(f *cmdutil.Factory) *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "kubeconfig <cluster-id>",
		Short: "Get the admin kubeconfig of a cluster",
		Example: `  selectel mks cluster kubeconfig $ID > kubeconfig.yaml
  selectel mks cluster kubeconfig $ID --file ~/.kube/dev.yaml
  export KUBECONFIG=~/.kube/dev.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			data, err := cluster.GetKubeconfig(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}
			if file == "" {
				_, err = f.IO.Out.Write(data)

				return err
			}
			// Directories need the x bit; 0700 is owner-only.
			// nosemgrep: go.lang.correctness.permissions.file_permission.incorrect-default-permission
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(file, data, 0o600); err != nil {
				return err
			}
			f.Progressf("Kubeconfig written to %s\nRun: export KUBECONFIG=%s", file, file)

			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "Write to this file (mode 0600) instead of stdout")

	return cmd
}

// ---- upgrade ---------------------------------------------------------------

func newClusterUpgradeCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		minor bool
		yes   bool
		w     waitFlags
	)
	cmd := &cobra.Command{
		Use:   "upgrade <cluster-id>",
		Short: "Upgrade Kubernetes to the latest patch (default) or next minor version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			kind := "patch"
			upgrade := cluster.UpgradePatchVersion
			if minor {
				kind = "minor"
				upgrade = cluster.UpgradeMinorVersion
			}
			if err := f.Confirm(yes, "Upgrade cluster %s to the next %s version?", args[0], kind); err != nil {
				return err
			}
			cl, err := upgrade(ctx, c, args[0])
			if err != nil {
				return err
			}
			f.Progressf("Upgrade of cluster %s started", cl.Id)
			if w.wait {
				cl, err = waitClusterActive(ctx, f, w, c, cl.Id)
				if err != nil {
					return err
				}
			}

			return printCluster(f, cl)
		},
	}
	cmd.Flags().BoolVar(&minor, "minor", false, "Upgrade the minor version instead of the patch version")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	w.register(cmd)

	return cmd
}

// ---- rotate-certs ----------------------------------------------------------

func newClusterRotateCertsCommand(f *cmdutil.Factory) *cobra.Command {
	var w waitFlags
	cmd := &cobra.Command{
		Use:   "rotate-certs <cluster-id>",
		Short: "Rotate the cluster certificates",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			tracker, err := newTaskTracker(ctx, c, args[0])
			if err != nil {
				return err
			}
			if err := cluster.RotateCerts(ctx, c, args[0]); err != nil {
				return err
			}
			f.Progressf("Certificate rotation of cluster %s started", args[0])
			if w.wait {
				return tracker.Wait(ctx, f, w)
			}

			return nil
		},
	}
	w.register(cmd)

	return cmd
}

// ---- wait ------------------------------------------------------------------

func newClusterWaitCommand(f *cmdutil.Factory) *cobra.Command {
	w := waitFlags{wait: true, timeout: time.Hour, interval: 10 * time.Second}
	var deleted bool
	cmd := &cobra.Command{
		Use:   "wait <cluster-id>",
		Short: "Wait until a cluster is ACTIVE (or deleted with --deleted)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			c, err := newClient(ctx, f, "")
			if err != nil {
				return err
			}
			if deleted {
				return waitClusterDeleted(ctx, f, w, c, args[0])
			}
			_, err = waitClusterActive(ctx, f, w, c, args[0])

			return err
		},
	}
	cmd.Flags().BoolVar(&deleted, "deleted", false, "Wait until the cluster is deleted")
	cmd.Flags().DurationVar(&w.timeout, "timeout", w.timeout, "Maximum time to wait")
	cmd.Flags().DurationVar(&w.interval, "interval", w.interval, "Polling interval")

	return cmd
}
