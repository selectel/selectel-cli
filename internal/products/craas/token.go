package craas

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/selectel/craas-go/pkg/svc"
	clientv2 "github.com/selectel/craas-go/pkg/v2/client"
	tokenv2 "github.com/selectel/craas-go/pkg/v2/token"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
)

func newTokenCommand(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "token",
		Aliases: []string{"tokens"},
		Short:   "Manage registry tokens for docker",
		Long: `Manage registry tokens. A token is a docker password for the user
"token": docker login <registry-host> -u token. Its value is shown only when
it is created or regenerated.`,
	}
	cmd.AddCommand(
		newTokenListCommand(f),
		newTokenGetCommand(f),
		newTokenCreateCommand(f),
		newTokenRefreshCommand(f),
		newTokenRegenerateCommand(f),
		newTokenRevokeCommand(f),
		newTokenDeleteCommand(f),
	)

	return cmd
}

// tokenScopeFlags select what a token can access.
type tokenScopeFlags struct {
	registries []string
	readOnly   bool
}

func (s *tokenScopeFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringSliceVar(&s.registries, "registry", nil, "Registry ID the token is limited to (repeatable; default: all registries)")
	cmd.Flags().BoolVar(&s.readOnly, "read-only", false, "Allow pull only (default: pull and push)")
}

func (s *tokenScopeFlags) scope() tokenv2.Scope {
	return tokenv2.Scope{
		ModeRW:        !s.readOnly,
		AllRegistries: len(s.registries) == 0,
		RegistryIDs:   s.registries,
	}
}

// expiration turns a TTL into the API form; 0 means "never expires".
func expiration(ttl time.Duration) tokenv2.Expiration {
	if ttl <= 0 {
		return tokenv2.Expiration{}
	}

	return tokenv2.Expiration{IsSet: true, ExpiresAt: time.Now().Add(ttl).UTC().Truncate(time.Second)}
}

func expiresFlag(cmd *cobra.Command, target *time.Duration, def time.Duration) {
	cmd.Flags().DurationVar(target, "expires-in", def, "Token lifetime, e.g. 12h or 720h; 0 means it never expires")
}

// ---- list / get ------------------------------------------------------------

func newTokenListCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		search string
		limit  int
	)
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List registry tokens",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			opts := tokenv2.Opts{Search: search}
			if limit > 0 {
				opts.Limit = &limit
			}
			res, rr, err := tokenv2.List(cmd.Context(), c, opts)
			if err != nil {
				return apiErr(rr, err)
			}
			tokens := res.Tokens
			if tokens == nil {
				tokens = []tokenv2.TokenV2{}
			}
			p, err := f.Printer()
			if err != nil {
				return err
			}

			return p.Print(tokens, func() *output.Table {
				t := &output.Table{Headers: []string{"ID", "NAME", "STATUS", "MODE", "REGISTRIES", "EXPIRES", "LAST USED"}}
				for _, tk := range tokens {
					t.AddRow(tk.ID, tk.Name, tk.Status, modeOf(tk.Scope), registriesOf(tk.Scope),
						expiresOf(tk.Expiration), timeOf(tk.LastUsedAt))
				}

				return t
			})
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "Show tokens whose name contains this text")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of tokens (0: the API default)")

	return cmd
}

func newTokenGetCommand(f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:     "get <token-id>",
		Aliases: []string{"describe", "show"},
		Short:   "Show a registry token (without its value)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			tk, rr, err := tokenv2.GetByID(cmd.Context(), c, args[0])
			if err != nil {
				return apiErr(rr, err)
			}

			return printToken(f, tk)
		},
	}
}

func printToken(f *cmdutil.Factory, tk *tokenv2.TokenV2) error {
	p, err := f.Printer()
	if err != nil {
		return err
	}

	return p.Print(tk, func() *output.Table {
		t := output.KV(
			"id", tk.ID,
			"name", tk.Name,
			"status", tk.Status,
			"mode", modeOf(tk.Scope),
			"registries", registriesOf(tk.Scope),
			"expires_at", expiresOf(tk.Expiration),
			"created_at", timeOf(tk.CreatedAt),
			"last_used_at", timeOf(tk.LastUsedAt),
		)
		if tk.Token != "" {
			t.AddRow("username", tokenUsername)
			t.AddRow("token", tk.Token)
		}

		return t
	})
}

// ---- create ----------------------------------------------------------------

func newTokenCreateCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		name  string
		ttl   time.Duration
		scope tokenScopeFlags
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a registry token",
		Example: `  # Push and pull to all registries for 30 days
  selectel craas token create --name ci --expires-in 720h

  # Pull only from one registry, never expires
  selectel craas token create --name k8s-pull --registry $REGISTRY --read-only --expires-in 0`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			tk, err := createToken(cmd.Context(), c, name, scope.scope(), expiration(ttl))
			if err != nil {
				return err
			}
			f.Progressf("Token %s created. Save its value now: it is not shown again.", tk.ID)

			return printToken(f, tk)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Token name (required)")
	_ = cmd.MarkFlagRequired("name")
	expiresFlag(cmd, &ttl, 30*24*time.Hour)
	scope.register(cmd)

	return cmd
}

// createToken calls the SDK defensively: on an HTTP error it returns a nil
// token with a nil error, and on a transport error it panics.
func createToken(ctx context.Context, c *clientv2.ServiceClient, name string, scope tokenv2.Scope, exp tokenv2.Expiration) (tk *tokenv2.TokenV2, err error) {
	defer guard(&err)

	var rr *svc.ResponseResult
	tk, rr, err = tokenv2.Create(ctx, c, &tokenv2.TokenV2{Name: name, Scope: scope, Expiration: exp}, nil)
	if err == nil && rr != nil && rr.Err != nil {
		err = rr.Err
	}
	if err != nil {
		return nil, apiErr(rr, err)
	}
	if tk == nil || tk.Token == "" {
		return nil, errors.New("the registry API returned no token value")
	}

	return tk, nil
}

// ---- refresh / regenerate ----------------------------------------------------

func newTokenRefreshCommand(f *cmdutil.Factory) *cobra.Command {
	var ttl time.Duration
	cmd := &cobra.Command{
		Use:   "refresh <token-id>",
		Short: "Extend the lifetime of a token; its value stays the same",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			tk, rr, err := tokenv2.Refresh(cmd.Context(), c, args[0], expiration(ttl))
			if err != nil {
				return apiErr(rr, err)
			}

			return printToken(f, tk)
		},
	}
	expiresFlag(cmd, &ttl, 30*24*time.Hour)

	return cmd
}

func newTokenRegenerateCommand(f *cmdutil.Factory) *cobra.Command {
	var (
		ttl time.Duration
		yes bool
	)
	cmd := &cobra.Command{
		Use:   "regenerate <token-id>",
		Short: "Issue a new value for a token; the old value stops working",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Regenerate token %s? Clients using the old value lose access.", args[0]); err != nil {
				return err
			}
			tk, rr, err := tokenv2.Regenerate(cmd.Context(), c, args[0], expiration(ttl))
			if err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Token %s regenerated. Save its value now: it is not shown again.", tk.ID)

			return printToken(f, tk)
		},
	}
	expiresFlag(cmd, &ttl, 30*24*time.Hour)
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}

// ---- revoke / delete -------------------------------------------------------

func newTokenRevokeCommand(f *cmdutil.Factory) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "revoke <token-id>",
		Short: "Revoke a token; it stays in the list as revoked",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Revoke token %s?", args[0]); err != nil {
				return err
			}
			if rr, err := tokenv2.Revoke(cmd.Context(), c, args[0]); err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Token %s revoked", args[0])

			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}

func newTokenDeleteCommand(f *cmdutil.Factory) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete <token-id>",
		Aliases: []string{"rm"},
		Short:   "Delete a token",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := newClientV2(cmd.Context(), f)
			if err != nil {
				return err
			}
			if err := f.Confirm(yes, "Delete token %s?", args[0]); err != nil {
				return err
			}
			if rr, err := tokenv2.Delete(cmd.Context(), c, args[0]); err != nil {
				return apiErr(rr, err)
			}
			f.Progressf("Token %s deleted", args[0])

			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")

	return cmd
}

// ---- helpers ---------------------------------------------------------------

func modeOf(s tokenv2.Scope) string {
	if s.ModeRW {
		return "rw"
	}

	return "ro"
}

func registriesOf(s tokenv2.Scope) string {
	if s.AllRegistries {
		return "all"
	}

	return strings.Join(s.RegistryIDs, ",")
}

func expiresOf(e tokenv2.Expiration) string {
	if !e.IsSet {
		return "never"
	}

	return e.ExpiresAt.Format(time.RFC3339)
}

func timeOf(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}

	return t.Format(time.RFC3339)
}
