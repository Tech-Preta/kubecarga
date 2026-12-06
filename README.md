# Kubernetes cluster load testing

`kubecarga` creates deployments at a regular interval to put load on a Kubernetes cluster. Everything a run creates carries the run id as a label, so it can be cleaned up without touching what belongs to someone else.

## Requirements

- Go 1.26 or newer
- Access to a Kubernetes cluster and a `kubeconfig`, or running inside the cluster with a ServiceAccount

## How it works

Each iteration creates a `kubecarga-<run>-<sequence>` deployment in the chosen namespace, with the image, replicas and interval you pass as flags. The objects carry these labels:

| Label | Value |
|---|---|
| `app` | `kubecarga` |
| `app.kubernetes.io/managed-by` | `kubecarga` |
| `kubecarga.io/run` | Run id (`time-pid`) |

The `kubecarga.io/run` label is what allows deleting only the deployments of that run. With `-cleanup` (the default) they are removed at the end, including on `Ctrl-C`.

## Flags

| Flag | Default | |
|---|---|---|
| `-kubeconfig` | `$KUBECONFIG`, else in-cluster | Kubeconfig path |
| `-namespace` | `default` | Namespace for the deployments |
| `-image` | `nginx` | Container image |
| `-replicas` | `1` | Replicas per deployment |
| `-interval` | `5s` | Time between two deployments |
| `-count` | `0` | Number of deployments (0: until stopped) |
| `-duration` | `0` | How long to run (0: until stopped) |
| `-prefix` | `kubecarga` | Deployment name prefix |
| `-qps` | `20` | client-go requests per second |
| `-burst` | `40` | client-go burst |
| `-cleanup` | `true` | Delete this run's deployments on exit |
| `-dry-run` | `false` | The API server validates without creating |

`client-go` uses 5 requests per second and a burst of 10 by default. That would cap the test well before the cluster feels the load, so `-qps` and `-burst` exist and are printed at the start of the run.

## Running it

```bash
git clone https://github.com/Tech-Preta/kubecarga.git
cd kubecarga
make build
./kubecarga -kubeconfig ~/.kube/config -count 50 -interval 1s
```

To put load on the control plane for 10 minutes and leave nothing behind:

```bash
./kubecarga -kubeconfig ~/.kube/config -duration 10m -interval 500ms -namespace load
```

To see what would be created, without creating it:

```bash
./kubecarga -kubeconfig ~/.kube/config -count 5 -dry-run
```

### Inside the cluster

The in-cluster mode is used when `-kubeconfig` and `KUBECONFIG` are empty. It needs a ServiceAccount with permission on `apps/deployments`:

```bash
kubectl apply -f deploy/rbac.yaml
```

The image can be built with `docker build -t kubecarga .` and run as a Job that uses that ServiceAccount.

## Cleanup

- On exit, with `-cleanup`, the tool deletes the deployments of the run by the `kubecarga.io/run` label.
- `Ctrl-C` also cleans up.
- If the run is killed with `SIGKILL` or the cluster becomes unreachable, delete them by hand:

```bash
kubectl delete deployments -n <namespace> -l kubecarga.io/run=<run>
```

## Known limits

- It measures deployment creation on the API server, not the time until pods are ready. A `Create` returns once the object is written, in milliseconds.
- The pods declare no `requests`/`limits`, so they are trivial to schedule: the load goes to the control plane, not to the nodes. To stress the nodes, use an image with real consumption and declare its resources.
- A run interrupted by a network failure may leave deployments behind; the label-based cleanup solves it.

## Tests

```bash
make test
```

The tests use the `client-go` fake clientset and need no cluster: unique names, run labels, `-count` and a cleanup that leaves another run untouched.

## Contact

- contato@nataliagranato.xyz
