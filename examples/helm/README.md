# ordos-board on Kubernetes

This chart installs one ordos-board server with its own persistent volume and Secret.
It is independent of the ordos chart. It requires Helm 3 or 4, a cluster with a
volume provisioner and an existing S3-compatible bucket, dedicated to this
installation.

From an extracted Linux distribution:

```sh
docker build -f examples/docker/Dockerfile -t registry.example.com/ordos-board:VERSION .
docker push registry.example.com/ordos-board:VERSION
kubectl create namespace ordos-board
```

Create a private `secrets.yaml` containing `initial-password` (12–72 bytes) and
the bucket's credentials under `store.s3`, as in `examples/secrets.yaml`. Keep it
out of source control.

```sh
kubectl -n ordos-board create secret generic ordos-board-secrets --from-file=secrets.yaml
helm upgrade --install ordos-board ./examples/helm --namespace ordos-board -f ordos-board-values.yaml
```

Example `ordos-board-values.yaml` with TLS terminated by the Ingress controller:

```yaml
image:
  repository: registry.example.com/ordos-board
  tag: VERSION
apiURL: https://ordos-board.example.com
store:
  endpoint: https://s3.example.com
  bucket: ordos-board
  region: eu-west-3
https: false
ingress:
  enabled: true
  className: traefik
  tls:
    - secretName: ordos-board-ingress-tls
      hosts: [ordos-board.example.com]
```

Create the TLS Secret separately, or use the cluster's certificate controller.
Traffic from the controller to ordos-board uses HTTP in this example. By default,
`https: true` generates a persistent application certificate and CA. `tlsSecret`
can select an existing `kubernetes.io/tls` Secret. When keeping HTTPS behind an
Ingress, configure the controller to verify that backend certificate.

The initial administrator is `admin`. Changing the initial-password Secret does
not reset an existing account. The database, encryption key and generated
certificates persist on the data volume; attachments and proofs are in the bucket.

## Customization and updates

Pass your own files with `-f`; later files override earlier ones. `values.yaml`
contains image, storage, resource, scheduling and Ingress settings. Use
`imagePullSecrets` for a private registry, `podAnnotations` for integrations, and
`extraEnv`, `extraVolumes` and `extraVolumeMounts` for container additions.
`extraObjects` accepts Kubernetes manifests and Helm expressions such as
`{{ .Release.Name }}`, for example a certificate or NetworkPolicy. Only load
trusted values files.

The server has one replica because its database is SQLite. Its service account
has no Kubernetes API token mounted. The data PVC survives `helm uninstall`;
back up the volume and the bucket together before application upgrades. `persistence.existingClaim` selects a
prepared volume. Choose the storage class and size before installation; changing
StatefulSet volume templates does not resize an existing volume. Configuration
changes restart the pod. After replacing a Secret, run
`kubectl -n ordos-board rollout restart statefulset/ordos-board`.

The container runs as UID/GID 10001. An existing volume must allow that user to
write, or support Kubernetes volume ownership changes through `fsGroup`.
