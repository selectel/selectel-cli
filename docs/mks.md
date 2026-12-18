# Managed Kubernetes

Commands live under `selectel mks`. Run `selectel mks <resource> --help` for
all flags.

## Clusters

```bash
selectel mks cluster list                         # all regions unless a region is configured
selectel mks cluster list --all-regions
selectel mks kube-version list --region uz-1
selectel mks cluster create --region uz-1 --name dev --wait
selectel mks cluster get      --region uz-1 $CLUSTER
selectel mks cluster kubeconfig --region uz-1 $CLUSTER -f ~/.kube/dev.yaml
selectel mks cluster upgrade  --region uz-1 $CLUSTER [--minor] --wait
selectel mks cluster rotate-certs --region uz-1 $CLUSTER
selectel mks cluster wait     --region uz-1 $CLUSTER
selectel mks cluster delete   --region uz-1 $CLUSTER --yes --wait
```

`cluster kubeconfig` writes a separate file; it does not merge into `~/.kube/config`.

## Node groups

```bash
selectel mks nodegroup create -c $CLUSTER --region uz-1 --segment uz-1a --count 3 \
  --cpus 2 --ram-mb 4096 --volume-gb 30 --volume-type fast.uz-1a \
  --label role=worker --taint dedicated=gpu:NoSchedule --wait
selectel mks nodegroup list   -c $CLUSTER --region uz-1
selectel mks nodegroup resize -c $CLUSTER --region uz-1 $NG --count 5 --wait
selectel mks nodegroup delete -c $CLUSTER --region uz-1 $NG --yes
```

## Nodes and tasks

```bash
selectel mks node list      -c $CLUSTER -n $NG --region uz-1
selectel mks node reinstall -c $CLUSTER -n $NG --region uz-1 $NODE --yes --wait
selectel mks task list      -c $CLUSTER --region uz-1
```

## Behavior

* Destructive commands ask for confirmation. In a non-interactive session they
  fail unless `--yes` is set.
* `--wait` blocks until the operation completes:
  * `cluster create` and `cluster upgrade` wait for the cluster to become ACTIVE;
  * deletions wait until the resource is gone;
  * other commands wait for the tasks the operation created.
* `cluster wait` waits for an existing cluster to become ACTIVE, or to be
  deleted with `--deleted`.
