package mks

import (
	"github.com/selectel/mks-go/v2/pkg/task"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newTaskCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "task",
		Aliases: []string{"tasks"},
		Short:   "Inspect asynchronous operations of a cluster",
	}
	cmd.AddCommand(newTaskListCommand(f), newTaskGetCommand(f))

	return cmd
}

func newTaskListCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		clusterID     string
		limit, offset uint64
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List tasks of a cluster, newest first",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			tasks, err := task.List(cmd.Context(), c, clusterID, limit, offset)
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(tasks, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "TYPE", "STATUS", "NODEGROUP", "STARTED", "UPDATED", "ERROR"}}
				for _, tk := range tasks {
					errName := ""
					if tk.ErrorDetails != nil {
						errName = tk.ErrorDetails.Name
					}
					t.AddRow(tk.Id, tk.Type, tk.Status, tk.NodegroupId, tk.StartedAt, tk.UpdatedAt, errName)
				}

				return t
			})
		},
	}
	clusterFlag(cmd, &clusterID)
	cmd.Flags().Uint64Var(&limit, "limit", 20, "Maximum number of tasks (0 for all)")
	cmd.Flags().Uint64Var(&offset, "offset", 0, "Number of tasks to skip")

	return cmd
}

func newTaskGetCommand(f *cmdutil.Factory) *cobra.Command {
	var clusterID string
	cmd := &cobra.Command{
		Use:     "get <task-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a task with error details",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClient(cmd.Context(), f, "")
			if err != nil {
				return err
			}
			tk, err := task.Get(cmd.Context(), c, clusterID, args[0])
			if err != nil {
				return err
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(tk, func() *output.Table {
				t := output.KV("id", tk.Id, "type", tk.Type, "status", tk.Status, "cluster_id", tk.ClusterId,
					"nodegroup_id", tk.NodegroupId, "started_at", tk.StartedAt, "updated_at", tk.UpdatedAt)
				if d := tk.ErrorDetails; d != nil {
					t.AddRow("error", d.Name)
					t.AddRow("error_code", d.Code)
					t.AddRow("error_details", d.Details)
				}

				return t
			})
		},
	}
	clusterFlag(cmd, &clusterID)

	return cmd
}
