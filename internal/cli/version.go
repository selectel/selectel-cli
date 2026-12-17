package cli

import (
	"fmt"
	"runtime"

	"github.com/selectel/selectel-cli/internal/build"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/spf13/cobra"
)

func newVersionCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the CLI version and the SDK versions it is built with",
		Args:  cobra.NoArgs,
		Run: func(_ *cobra.Command, _ []string) {
			out := f.IO.Out
			fmt.Fprintf(out, "%s %s (commit %s, built %s, %s %s/%s)\n",
				build.Name(), f.Version, build.Commit, build.Date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
			for _, m := range build.SDKs() {
				fmt.Fprintf(out, "  %s %s\n", m.Path, m.Version)
			}
			fmt.Fprintf(out, "User-Agent: %s\n", f.UserAgent)
		},
	}
}
