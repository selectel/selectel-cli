# Configuration

## Authentication

The CLI authenticates as a service user of the cloud provider. It obtains a
project-scoped token from the identity service (Keystone v3) and discovers each
product's API endpoint from the token's catalog by service type and region.

The token is not cached: every command authenticates again.

```bash
selectel auth check        # verify access and list available regions
selectel auth token        # print a token for direct API calls
```

## Profiles

```bash
selectel configure                       # interactive, profile "default"
selectel --profile prod configure
selectel configure set region uz-1
selectel configure list                  # effective values and their sources
selectel configure list-profiles
```

| File                      | Contents                                                 |
|---------------------------|----------------------------------------------------------|
| `~/.selectel/config`      | project_id, region, auth_url, auth_region, output        |
| `~/.selectel/credentials` | domain_name, username, password, user_domain_name (0600) |

`SELECTEL_CONFIG_FILE` and `SELECTEL_CREDENTIALS_FILE` override the file locations.

## Precedence

flag → environment variable → profile → build default.

The environment variables match OpenStack rc files, so an existing rc file
works unchanged.

| Setting       | Flag           | Environment variable  | Default       |
|---------------|----------------|-----------------------|---------------|
| profile       | `--profile`    | `SELECTEL_PROFILE`    | `default`     |
| project       | `--project-id` | `INFRA_PROJECT_ID`    | —             |
| region        | `--region`     | `INFRA_REGION`        | —             |
| output format | `-o/--output`  | `SELECTEL_OUTPUT`     | `table`       |
| account ID    |                | `OS_DOMAIN_NAME`      | —             |
| user name     |                | `OS_USERNAME`         | —             |
| password      |                | `OS_PASSWORD`         | —             |
| user domain   |                | `OS_USER_DOMAIN_NAME` | account ID    |
| identity URL  |                | `OS_AUTH_URL`         | build default |
| identity pool |                | `OS_REGION_NAME`      | build default |

If a build has no default identity URL or pool, set them with
`selectel configure` or the environment variables above.

## Output

* `-o table|json|yaml`. JSON and YAML print the full API object with its
  original field names; use `-o json | jq` for filtering.
* Results go to stdout, progress messages go to stderr.
