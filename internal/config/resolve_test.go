package config

import (
	"path/filepath"
	"testing"

	"github.com/selectel/selectel-cli/internal/build"
)

func TestResolvePrecedence(t *testing.T) {
	dir := t.TempDir()
	s := &Store{ConfigPath: filepath.Join(dir, "config"), CredentialsPath: filepath.Join(dir, "credentials")}
	if err := s.Save("prod", Settings{Region: "uz-2", ProjectID: "p-profile"}, Credentials{Username: "u-profile", Password: "x"}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{EnvProfile, EnvRegion, EnvProjectID, EnvUsername, EnvOutput, EnvAuthURL} {
		t.Setenv(k, "")
	}
	t.Setenv(EnvProfile, "prod")
	t.Setenv(EnvProjectID, "p-env")

	r, err := Resolve(s, Overrides{Region: "uz-1"})
	if err != nil {
		t.Fatal(err)
	}
	if r.AuthRegion.Source != SourceNone {
		t.Errorf("auth_region must be unset without a build default, got %+v", r.AuthRegion)
	}

	build.DefaultAuthURL = "https://identity.example.com/v3/"
	t.Cleanup(func() { build.DefaultAuthURL = "" })
	r, err = Resolve(s, Overrides{Region: "uz-1"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, got Value, want string, src Source) {
		t.Helper()
		if got.Value != want || got.Source != src {
			t.Errorf("%s = %q (%s), want %q (%s)", name, got.Value, got.Source, want, src)
		}
	}
	check("profile", r.Profile, "prod", SourceEnv)
	check("region", r.Region, "uz-1", SourceFlag)
	check("project", r.ProjectID, "p-env", SourceEnv)
	check("username", r.Username, "u-profile", SourceProfile)
	check("auth_url", r.AuthURL, "https://identity.example.com/v3/", SourceDefault)
	check("output", r.Output, DefaultOutput, SourceDefault)
}
