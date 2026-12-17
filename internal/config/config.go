// Package config loads and stores CLI profiles.
//
// Like the AWS CLI, settings are split into two files:
//
//   - ~/.selectel/config      non-secret settings (project, region, output, ...)
//   - ~/.selectel/credentials secrets of the service user (mode 0600)
//
// Every value is resolved with the following precedence (highest first):
// command-line flag, environment variable, profile, built-in default.
// Environment variables are the same ones the provider's other tooling and
// OpenStack clients use (OS_*, INFRA_*), so an existing rc file just works.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultProfile is the profile used when none is selected.
	DefaultProfile = "default"

	// DefaultOutput is the default output format.
	DefaultOutput = "table"
)

// Environment variables.
const (
	EnvProfile         = "SELECTEL_PROFILE"
	EnvConfigFile      = "SELECTEL_CONFIG_FILE"
	EnvCredentialsFile = "SELECTEL_CREDENTIALS_FILE" //nolint:gosec // G101: a variable name, not a credential.
	EnvOutput          = "SELECTEL_OUTPUT"

	EnvAuthURL        = "OS_AUTH_URL"
	EnvAuthRegion     = "OS_REGION_NAME"
	EnvDomainName     = "OS_DOMAIN_NAME"
	EnvUsername       = "OS_USERNAME"
	EnvPassword       = "OS_PASSWORD"
	EnvUserDomainName = "OS_USER_DOMAIN_NAME"
	EnvProjectID      = "INFRA_PROJECT_ID"
	EnvRegion         = "INFRA_REGION"
)

// Settings is the non-secret part of a profile.
type Settings struct {
	ProjectID  string `yaml:"project_id,omitempty"`
	Region     string `yaml:"region,omitempty"`
	AuthURL    string `yaml:"auth_url,omitempty"`
	AuthRegion string `yaml:"auth_region,omitempty"`
	Output     string `yaml:"output,omitempty"`
}

// Credentials is the secret part of a profile.
type Credentials struct {
	DomainName     string `yaml:"domain_name,omitempty"`
	Username       string `yaml:"username,omitempty"`
	Password       string `yaml:"password,omitempty"`
	UserDomainName string `yaml:"user_domain_name,omitempty"`
}

type settingsFile struct {
	Profiles map[string]Settings `yaml:"profiles"`
}

type credentialsFile struct {
	Profiles map[string]Credentials `yaml:"profiles"`
}

// Store gives access to the profile files.
type Store struct {
	ConfigPath      string
	CredentialsPath string
}

// DefaultStore returns the store at the default (or env-overridden) location.
func DefaultStore() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}
	dir := filepath.Join(home, ".selectel")

	s := &Store{
		ConfigPath:      filepath.Join(dir, "config"),
		CredentialsPath: filepath.Join(dir, "credentials"),
	}
	if v := os.Getenv(EnvConfigFile); v != "" {
		s.ConfigPath = v
	}
	if v := os.Getenv(EnvCredentialsFile); v != "" {
		s.CredentialsPath = v
	}

	return s, nil
}

// Profiles returns the sorted names of all known profiles.
func (s *Store) Profiles() ([]string, error) {
	sf, cf, err := s.load()
	if err != nil {
		return nil, err
	}
	set := map[string]struct{}{}
	for name := range sf.Profiles {
		set[name] = struct{}{}
	}
	for name := range cf.Profiles {
		set[name] = struct{}{}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)

	return names, nil
}

// Get returns the stored settings and credentials of a profile.
// A missing profile yields empty values and no error.
func (s *Store) Get(profile string) (Settings, Credentials, error) {
	sf, cf, err := s.load()
	if err != nil {
		return Settings{}, Credentials{}, err
	}

	return sf.Profiles[profile], cf.Profiles[profile], nil
}

// Save writes a profile, keeping all others intact.
func (s *Store) Save(profile string, settings Settings, creds Credentials) error {
	sf, cf, err := s.load()
	if err != nil {
		return err
	}
	sf.Profiles[profile] = settings
	cf.Profiles[profile] = creds

	if err := writeYAML(s.ConfigPath, sf, 0o644); err != nil {
		return err
	}

	return writeYAML(s.CredentialsPath, cf, 0o600)
}

func (s *Store) load() (*settingsFile, *credentialsFile, error) {
	sf := &settingsFile{}
	if err := readYAML(s.ConfigPath, sf); err != nil {
		return nil, nil, err
	}
	if sf.Profiles == nil {
		sf.Profiles = map[string]Settings{}
	}

	cf := &credentialsFile{}
	if err := readYAML(s.CredentialsPath, cf); err != nil {
		return nil, nil, err
	}
	if cf.Profiles == nil {
		cf.Profiles = map[string]Credentials{}
	}

	return sf, cf, nil
}

func readYAML(path string, into any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}

	return nil
}

func writeYAML(path string, v any, mode os.FileMode) error {
	// Directories need the x bit; 0700 is owner-only.
	// nosemgrep: go.lang.correctness.permissions.file_permission.incorrect-default-permission
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	data := buf.Bytes()
	if err := os.WriteFile(path, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	// WriteFile keeps the mode of an existing file; enforce it for secrets.
	return os.Chmod(path, mode)
}
