package mks

import (
	"context"
	"fmt"

	mksv2 "github.com/selectel/mks-go/v2/pkg"
	"github.com/selectel/mks-go/v2/pkg/cluster"
	"github.com/selectel/mks-go/v2/pkg/mksclient"
	"github.com/selectel/mks-go/v2/pkg/nodegroup"
	"github.com/selectel/mks-go/v2/pkg/task"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/waiter"
)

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

// waitClusterActive polls until the cluster is ACTIVE (or MAINTENANCE).
func waitClusterActive(ctx context.Context, f *cmdutil.Factory, w waitFlags, c *mksv2.ServiceClient, id string) (*mksclient.ClusterDetailed, error) {
	var got *mksclient.ClusterDetailed
	err := waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		var err error
		got, err = cluster.Get(ctx, c, id)
		if err != nil {
			return "", false, err
		}
		status := "cluster is " + string(got.Status)
		if got.Status == mksclient.ClusterDetailedStatusERROR {
			return "", true, fmt.Errorf("cluster %s is in ERROR", id)
		}
		// Any other status, including ones newer than the SDK, is transitional.
		ready := got.Status == mksclient.ClusterDetailedStatusACTIVE ||
			got.Status == mksclient.ClusterDetailedStatusMAINTENANCE

		return status, ready, nil
	})

	return got, err
}

// waitClusterDeleted polls until the cluster returns 404.
func waitClusterDeleted(ctx context.Context, f *cmdutil.Factory, w waitFlags, c *mksv2.ServiceClient, id string) error {
	return waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		got, err := cluster.Get(ctx, c, id)
		if isNotFound(err) {
			return "cluster is deleted", true, nil
		}
		if err != nil {
			return "", false, err
		}
		if got.Status == mksclient.ClusterDetailedStatusERROR {
			return "", true, fmt.Errorf("cluster %s is in ERROR", id)
		}

		return "cluster is " + string(got.Status), false, nil
	})
}

// waitNodegroupGone polls until the node group returns 404.
func waitNodegroupGone(ctx context.Context, f *cmdutil.Factory, w waitFlags, c *mksv2.ServiceClient, clusterID, id string) error {
	return waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		got, err := nodegroup.Get(ctx, c, clusterID, id)
		if isNotFound(err) {
			return "node group is deleted", true, nil
		}
		if err != nil {
			return "", false, err
		}
		if got.Status == mksclient.NodegroupDetailedStatusERROR {
			return "", true, fmt.Errorf("node group %s is in ERROR", id)
		}

		return "node group is " + string(got.Status), false, nil
	})
}

// taskTracker detects the tasks a mutating call created and waits for them.
//
// MKS returns 204 for most mutations and runs them as tasks. The tracker
// snapshots the task ids of the cluster before the call; afterwards the
// new ids are the tasks of this operation.
type taskTracker struct {
	client    *mksv2.ServiceClient
	clusterID string
	before    map[string]struct{}
}

func newTaskTracker(ctx context.Context, c *mksv2.ServiceClient, clusterID string) (*taskTracker, error) {
	t := &taskTracker{client: c, clusterID: clusterID, before: map[string]struct{}{}}
	tasks, err := task.List(ctx, c, clusterID, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list tasks of cluster %s: %w", clusterID, err)
	}
	for _, tk := range tasks {
		t.before[tk.Id] = struct{}{}
	}

	return t, nil
}

// Wait polls the new tasks until all are DONE; ERROR or CANCELED fails.
// No new tasks means the operation was synchronous.
func (t *taskTracker) Wait(ctx context.Context, f *cmdutil.Factory, w waitFlags) error {
	var pending []string
	discovered := false

	return waiter.Wait(ctx, w.options(f), func(ctx context.Context) (string, bool, error) {
		if !discovered {
			tasks, err := task.List(ctx, t.client, t.clusterID, 0, 0)
			if err != nil {
				return "", false, err
			}
			for _, tk := range tasks {
				if _, old := t.before[tk.Id]; !old {
					pending = append(pending, tk.Id)
				}
			}
			discovered = true
		}

		var running []string
		status := ""
		for _, id := range pending {
			tk, err := task.Get(ctx, t.client, t.clusterID, id)
			if err != nil {
				return "", false, err
			}
			switch tk.Status {
			case mksclient.DONE:
			case mksclient.ERROR, mksclient.CANCELED:
				return "", true, taskError(tk)
			case mksclient.INQUEUE, mksclient.INPROGRESS:
				fallthrough
			default: // A status newer than the SDK keeps polling.
				running = append(running, id)
				if status == "" {
					status = fmt.Sprintf("task %s (%s) is %s", tk.Type, tk.Id, tk.Status)
				}
			}
		}
		pending = running

		if len(pending) == 0 {
			return "all tasks are done", true, nil
		}

		return status, false, nil
	})
}

func taskError(t *mksclient.Task) error {
	msg := fmt.Sprintf("task %s (%s) finished with %s", t.Type, t.Id, t.Status)
	if d := t.ErrorDetails; d != nil {
		msg += fmt.Sprintf(": %s (code %d)", d.Name, d.Code)
		if d.Details != nil && *d.Details != "" {
			msg += ": " + *d.Details
		}
	}

	return fmt.Errorf("%s", msg)
}
