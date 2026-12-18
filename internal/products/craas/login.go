package craas

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/spf13/cobra"
)

func newDockerLoginCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		name      string
		ttl       time.Duration
		scope     tokenScopeFlags
		dockerBin string
	)
	cmd := &cobra.Command{
		Use:   "docker-login",
		Short: "Create a registry token and log docker in with it",
		Long: `Create a registry token and run 'docker login <registry-host> -u token
--password-stdin' with it. The token value goes to docker only; it is not
printed. Use --docker podman (or another compatible client) if needed.`,
		Example: `  selectel craas docker-login
  selectel craas docker-login --read-only --expires-in 12h
  docker push cr.example.com/my-registry/app:1.0`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			bin, err := exec.LookPath(dockerBin)
			if err != nil {
				return fmt.Errorf("%s not found in PATH: %w", dockerBin, err)
			}
			c, err := newClientV2(ctx, f)
			if err != nil {
				return err
			}
			host, err := registryHost(c.Endpoint())
			if err != nil {
				return err
			}
			if name == "" {
				name = defaultTokenName()
			}
			tk, err := createToken(ctx, c, name, scope.scope(), expiration(ttl))
			if err != nil {
				return err
			}
			f.Progressf("Created token %s (%s, %s, expires %s)", tk.ID, tk.Name, modeOf(tk.Scope), expiresOf(tk.Expiration))

			login := exec.CommandContext(ctx, bin, "login", host, "--username", tokenUsername, "--password-stdin") //nolint:gosec // G204: the binary is chosen by the user.
			login.Stdin = strings.NewReader(tk.Token)
			login.Stdout = f.IO.ErrOut
			login.Stderr = f.IO.ErrOut
			if err := login.Run(); err != nil {
				return fmt.Errorf("%s login %s: %w (token %s was created; delete it with 'selectel craas token delete %s')",
					dockerBin, host, err, tk.ID, tk.ID)
			}

			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Token name (default: selectel-cli-<host>-<date>)")
	expiresFlag(cmd, &ttl, 24*time.Hour)
	scope.register(cmd)
	cmd.Flags().StringVar(&dockerBin, "docker", "docker", "Docker-compatible client to log in with")

	return cmd
}

func defaultTokenName() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}

	return fmt.Sprintf("selectel-cli-%s-%s", host, time.Now().UTC().Format("20060102-150405"))
}
