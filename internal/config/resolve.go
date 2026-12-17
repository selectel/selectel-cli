package config

import (
	"os"

	"github.com/selectel/selectel-cli/internal/build"
)

// Source tells where a resolved value came from.
type Source string

const (
	SourceFlag    Source = "flag"
	SourceEnv     Source = "env"
	SourceProfile Source = "profile"
	SourceDefault Source = "default"
	SourceNone    Source = ""
)

// Value is a resolved setting together with its origin.
type Value struct {
	Value  string
	Source Source
	// Origin is the flag, variable or file the value was taken from.
	Origin string
}

// Overrides are the values passed via global command-line flags.
type Overrides struct {
	Profile   string
	ProjectID string
	Region    string
	Output    string
}

// Resolved is the effective configuration of one CLI invocation.
type Resolved struct {
	Profile Value

	ProjectID  Value
	Region     Value
	AuthURL    Value
	AuthRegion Value
	Output     Value

	DomainName     Value
	Username       Value
	Password       Value
	UserDomainName Value
}

// Resolve merges flags, environment, profile files and defaults.
func Resolve(store *Store, o Overrides) (*Resolved, error) {
	r := &Resolved{}

	r.Profile = pick(o.Profile, "--profile", EnvProfile, "", "", DefaultProfile)

	settings, creds, err := store.Get(r.Profile.Value)
	if err != nil {
		return nil, err
	}
	cfg := store.ConfigPath
	cred := store.CredentialsPath

	r.ProjectID = pick(o.ProjectID, "--project-id", EnvProjectID, settings.ProjectID, cfg, "")
	r.Region = pick(o.Region, "--region", EnvRegion, settings.Region, cfg, "")
	r.Output = pick(o.Output, "--output", EnvOutput, settings.Output, cfg, DefaultOutput)
	r.AuthURL = pick("", "", EnvAuthURL, settings.AuthURL, cfg, build.DefaultAuthURL)
	r.AuthRegion = pick("", "", EnvAuthRegion, settings.AuthRegion, cfg, build.DefaultAuthRegion)

	r.DomainName = pick("", "", EnvDomainName, creds.DomainName, cred, "")
	r.Username = pick("", "", EnvUsername, creds.Username, cred, "")
	r.Password = pick("", "", EnvPassword, creds.Password, cred, "")
	r.UserDomainName = pick("", "", EnvUserDomainName, creds.UserDomainName, cred, "")

	return r, nil
}

func pick(flagVal, flagName, env, profileVal, profileFile, def string) Value {
	if flagVal != "" {
		return Value{Value: flagVal, Source: SourceFlag, Origin: flagName}
	}
	if env != "" {
		if v := os.Getenv(env); v != "" {
			return Value{Value: v, Source: SourceEnv, Origin: env}
		}
	}
	if profileVal != "" {
		return Value{Value: profileVal, Source: SourceProfile, Origin: profileFile}
	}
	if def != "" {
		return Value{Value: def, Source: SourceDefault}
	}

	return Value{}
}
