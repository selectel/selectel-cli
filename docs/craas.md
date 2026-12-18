# Container Registry

Commands live under `selectel craas` (alias `selectel cr`). Run
`selectel craas <resource> --help` for all flags.

The registry is not regional: `--region` is not needed. The CLI uses the same
credentials and project as for other products; no extra configuration.

## Registries

```bash
selectel craas registry list
selectel craas registry create --name my-registry --wait
selectel craas registry get    $REGISTRY
selectel craas registry wait   $REGISTRY
selectel craas registry delete $REGISTRY --yes --wait
```

The `ENDPOINT` column is the image prefix for docker:
`<registry-host>/<registry-name>/<repository>:<tag>`.

## Repositories and images

```bash
selectel craas repository list   -r $REGISTRY
selectel craas repository delete -r $REGISTRY team/app --yes
selectel craas image list   -r $REGISTRY --repository team/app
selectel craas image tags   -r $REGISTRY --repository team/app
selectel craas image layers -r $REGISTRY --repository team/app sha256:...
selectel craas image delete -r $REGISTRY --repository team/app sha256:... --yes
```

Deleting a repository or an image does not release space by itself; run
garbage collection afterwards:

```bash
selectel craas gc size  -r $REGISTRY
selectel craas gc start -r $REGISTRY [--delete-untagged --yes] --wait
```

## Docker access

Docker authenticates with registry tokens, not with the cloud credentials.
The docker user name for any token is `token`; the value is shown only when
the token is created or regenerated:

```bash
selectel craas token create --name laptop --expires-in 24h -o json | jq -r .token \
  | docker login <registry-host> --username token --password-stdin
docker push <registry-host>/my-registry/app:1.0
```

Tokens for CI or Kubernetes image pull secrets:

```bash
selectel craas token create --name ci --expires-in 720h      # value shown once
selectel craas token create --name k8s-pull --registry $REGISTRY --read-only --expires-in 0
selectel craas token list
selectel craas token refresh    $TOKEN --expires-in 720h     # same value, new expiry
selectel craas token regenerate $TOKEN --yes                 # new value
selectel craas token revoke     $TOKEN --yes
selectel craas token delete     $TOKEN --yes
```

## Endpoint

The API endpoint comes from the service catalog of the project token
(`container-registry` and `container-registry-v2`). A build can bake in its own
with `CRAAS_API_URL` (see [Releasing](releasing.md#branded-builds)); then the
catalog is not consulted.
