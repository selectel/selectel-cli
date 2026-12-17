package cli

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/selectel/selectel-cli/internal/build"
	"github.com/selectel/selectel-cli/internal/config"
	"github.com/selectel/selectel-cli/pkg/cmdutil"
	"github.com/selectel/selectel-cli/pkg/output"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newConfigureCommand(a *app, f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "configure",
		Short: "Configure credentials and defaults of a profile",
		Long: `Interactively set up a profile, like 'aws configure'.

Non-secret settings go to ~/.selectel/config, the service user credentials
go to ~/.selectel/credentials (mode 0600). Press Enter to keep the current
value shown in brackets.

The service user must have access to the project. Create one in the control
panel: Account → Service users.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runConfigureInteractive(a, f)
		},
	}
	cmd.AddCommand(
		newConfigureListCommand(a, f),
		newConfigureListProfilesCommand(a, f),
		newConfigureSetCommand(a),
	)

	return cmd
}

func profileName(a *app) string {
	if a.opts.overrides.Profile != "" {
		return a.opts.overrides.Profile
	}
	if v := os.Getenv(config.EnvProfile); v != "" {
		return v
	}

	return config.DefaultProfile
}

func runConfigureInteractive(a *app, f *cmdutil.Factory) error {
	store, err := a.store()
	if err != nil {
		return err
	}
	profile := profileName(a)
	settings, creds, err := store.Get(profile)
	if err != nil {
		return err
	}

	pr := &prompter{f: f, in: bufio.NewReader(f.IO.In)}

	fmt.Fprintf(f.IO.ErrOut, "Configuring profile %q\n", profile)

	steps := []struct {
		label  string
		target *string
		secret bool
		def    string
	}{
		{"Account ID (domain name)", &creds.DomainName, false, ""},
		{"Service user name", &creds.Username, false, ""},
		{"Service user password", &creds.Password, true, ""},
		{"Identity endpoint URL", &settings.AuthURL, false, build.DefaultAuthURL},
		{"Identity endpoint region", &settings.AuthRegion, false, build.DefaultAuthRegion},
		{"Project ID", &settings.ProjectID, false, ""},
		{"Default region (pool)", &settings.Region, false, ""},
		{"Default output format", &settings.Output, false, config.DefaultOutput},
	}
	for _, s := range steps {
		current := *s.target
		if current == "" {
			current = s.def
		}
		v, err := pr.ask(s.label, current, s.secret)
		if err != nil {
			return err
		}
		// Do not pin a build default into the profile: keep following the binary.
		if *s.target == "" && v == s.def {
			v = ""
		}
		*s.target = v
	}
	if settings.Output != "" {
		if _, err := output.ParseFormat(settings.Output); err != nil {
			return err
		}
	}

	if err := store.Save(profile, settings, creds); err != nil {
		return err
	}
	fmt.Fprintf(f.IO.ErrOut, "Saved profile %q to %s and %s\n", profile, store.ConfigPath, store.CredentialsPath)

	return nil
}

// prompter asks for values on stderr and reads answers from stdin.
type prompter struct {
	f  *cmdutil.Factory
	in *bufio.Reader
}

// ask shows the current value in brackets and returns the answer, or the
// current value on an empty answer. Secrets are read without echo on a TTY.
func (p *prompter) ask(label, current string, secret bool) (string, error) {
	shown := current
	if secret && current != "" {
		shown = mask(current)
	}
	if shown == "" {
		shown = "None"
	}
	fmt.Fprintf(p.f.IO.ErrOut, "%s [%s]: ", label, shown)

	line, err := p.readLine(secret)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", label, err)
	}
	if v := strings.TrimSpace(line); v != "" {
		return v, nil
	}

	return current, nil
}

func (p *prompter) readLine(secret bool) (string, error) {
	if file, ok := p.f.IO.In.(*os.File); secret && ok && term.IsTerminal(int(file.Fd())) {
		b, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(p.f.IO.ErrOut)

		return string(b), err
	}
	line, err := p.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}

	return line, nil
}

// configKeys maps `configure set` keys to profile fields.
var configKeys = map[string]func(*config.Settings, *config.Credentials) *string{
	"project_id":       func(s *config.Settings, _ *config.Credentials) *string { return &s.ProjectID },
	"region":           func(s *config.Settings, _ *config.Credentials) *string { return &s.Region },
	"output":           func(s *config.Settings, _ *config.Credentials) *string { return &s.Output },
	"auth_url":         func(s *config.Settings, _ *config.Credentials) *string { return &s.AuthURL },
	"auth_region":      func(s *config.Settings, _ *config.Credentials) *string { return &s.AuthRegion },
	"domain_name":      func(_ *config.Settings, c *config.Credentials) *string { return &c.DomainName },
	"username":         func(_ *config.Settings, c *config.Credentials) *string { return &c.Username },
	"password":         func(_ *config.Settings, c *config.Credentials) *string { return &c.Password },
	"user_domain_name": func(_ *config.Settings, c *config.Credentials) *string { return &c.UserDomainName },
}

func configKeyNames() []string {
	keys := make([]string, 0, len(configKeys))
	for k := range configKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	return keys
}

func newConfigureSetCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:       "set <key> <value>",
		Short:     "Set a single value of a profile",
		Long:      "Set a single value of a profile non-interactively.\n\nKeys: " + strings.Join(configKeyNames(), ", "),
		Example:   "  selectel configure set region uz-1\n  selectel --profile prod configure set project_id 1a2b3c...",
		Args:      cobra.ExactArgs(2),
		ValidArgs: configKeyNames(),
		RunE: func(_ *cobra.Command, args []string) error {
			field, ok := configKeys[args[0]]
			if !ok {
				return fmt.Errorf("unknown key %q, supported: %s", args[0], strings.Join(configKeyNames(), ", "))
			}
			if args[0] == "output" {
				if _, err := output.ParseFormat(args[1]); err != nil {
					return err
				}
			}
			store, err := a.store()
			if err != nil {
				return err
			}
			profile := profileName(a)
			settings, creds, err := store.Get(profile)
			if err != nil {
				return err
			}
			*field(&settings, &creds) = args[1]

			return store.Save(profile, settings, creds)
		},
	}
}

func newConfigureListCommand(a *app, f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show the effective configuration and where each value comes from",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg, err := a.config()
			if err != nil {
				return err
			}
			rows := []struct {
				name   string
				v      config.Value
				secret bool
			}{
				{"profile", cfg.Profile, false},
				{"domain_name", cfg.DomainName, false},
				{"username", cfg.Username, false},
				{"password", cfg.Password, true},
				{"user_domain_name", cfg.UserDomainName, false},
				{"project_id", cfg.ProjectID, false},
				{"region", cfg.Region, false},
				{"auth_url", cfg.AuthURL, false},
				{"auth_region", cfg.AuthRegion, false},
				{"output", cfg.Output, false},
			}
			t := &output.Table{Headers: []string{"NAME", "VALUE", "SOURCE", "ORIGIN"}}
			for _, r := range rows {
				val := r.v.Value
				if r.secret && val != "" {
					val = mask(val)
				}
				src := string(r.v.Source)
				if src == "" {
					src = "<not set>"
				}
				t.AddRow(r.name, val, src, r.v.Origin)
			}

			p := &output.Printer{Out: f.IO.Out, Format: output.FormatTable}

			return p.Print(nil, func() *output.Table { return t })
		},
	}
}

func newConfigureListProfilesCommand(a *app, f *cmdutil.Factory) *cobra.Command {
	return &cobra.Command{
		Use:   "list-profiles",
		Short: "List configured profiles",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			store, err := a.store()
			if err != nil {
				return err
			}
			names, err := store.Profiles()
			if err != nil {
				return err
			}
			for _, n := range names {
				fmt.Fprintln(f.IO.Out, n)
			}

			return nil
		},
	}
}

// mask hides a secret completely; even a suffix of a password leaks entropy.
func mask(string) string { return "********" }
