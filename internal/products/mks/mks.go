// Package mks implements the `mks` product: managed Kubernetes.
package mks

import (
	"context"
	"errors"
	"net/http"
	"time"

	mksv2 "github.com/selectel/mks-go/v2/pkg"
	"github.com/selectel/mks-go/v2/pkg/mksclient"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/product"
	"github.com/spf13/cobra"
)

// ServiceType is the identity catalog type of the MKS v2 API.
const ServiceType = "managed-kubernetes-v2"

func init() {
	product.Register(product.Product{
		Name:    "mks",
		Aliases: []string{"kubernetes", "k8s"},
		Short:   "Managed Kubernetes: clusters, node groups, nodes",
		New:     newCommand,
	})
}

func newCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Long: `Manage managed Kubernetes (MKS) clusters, node groups and nodes.

Resources are regional: pass --region (or set it in the profile).
'cluster list' without a region lists clusters in every region.`,
	}
	cmd.AddCommand(
		newClusterCommand(f),
		newNodegroupCommand(f),
		newNodeCommand(f),
		newKubeVersionCommand(f),
		newTaskCommand(f),
	)

	return cmd
}

// newClient returns an MKS client for region, or for the session region
// when region is empty.
func newClient(ctx context.Context, f *cmdutil.Factory, region string) (*mksv2.ServiceClient, error) {
	s, err := f.Session()
	if err != nil {
		return nil, err
	}
	if region == "" {
		region = s.Region()
	}
	ep, err := s.ServiceEndpoint(ctx, ServiceType, region)
	if err != nil {
		return nil, err
	}
	c, err := mksv2.NewMKSClientV2(ep.Token, ep.URL)
	if err != nil {
		return nil, err
	}
	c.UserAgent = f.UserAgent + " " + c.UserAgent

	return c, nil
}

func isNotFound(err error) bool {
	var e *mksclient.MKSError

	return errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

// waitFlags are the common flags of asynchronous commands.
type waitFlags struct {
	wait     bool
	timeout  time.Duration
	interval time.Duration
}

func (w *waitFlags) register(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&w.wait, "wait", false, "Wait until the operation completes")
	cmd.Flags().DurationVar(&w.timeout, "wait-timeout", time.Hour, "Maximum time to wait with --wait")
	cmd.Flags().DurationVar(&w.interval, "wait-interval", 10*time.Second, "Polling interval with --wait")
}

// nonEmpty returns a pointer to s, or nil when s is empty.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}

	return *p
}
