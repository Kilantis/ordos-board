# Production

This checklist covers running one ordos-board server for a team. Each item links
to the reference page with the details.

## Install

Run a production build, `./run.sh build`, which embeds the interface. Install
the binary directly, with Docker Compose or with the Helm chart; see
[Getting started](getting-started.md), [Distribution](distribution.md) and the
[Helm chart](../examples/helm/README.md). Run one server per data directory:
SQLite and the disk store are not shared between servers.

Keep the working directory, `secrets.yaml` and `data/` readable only by the
server's user. Set `api-url` to the public origin browsers use.

## TLS and reverse proxy

Browsers require HTTPS to sign in. Choose one of:

- Native HTTPS with the generated certificate. Clients must trust
  `data/tls/ca.pem`. The server certificate is renewed at startup when fewer than
  30 days remain, and not while the server runs: restart it within that window.
  The root CA lasts ten years.
- Native HTTPS with your own certificate, set with `https.certificate-file` and
  `https.key-file`. Renew the files and restart the server to load them.
- A reverse proxy or Ingress that terminates TLS, with `https: false` so the
  board serves plain HTTP on `listen`. Keep that address private to the proxy.

`api-url` must match the origin the browser sees, because browser writes check
the `Origin` header and service tokens use it as their audience. See
[HTTPS](configuration.md#https).

## Rate limiting

The board limits password checks globally: two at a time, a burst of five, then
one per second. It has no per-client limit. Configure per-client limits and
request size limits at the reverse proxy. See [Security](security.md#people).

## Health and logs

`GET /api/v1/health` needs no authentication. It returns 200 with
`"serving": true` when the database and store answer, and 503 otherwise, with
the state of each component. Use it for liveness and readiness checks.

The server logs to standard error in `key=value` text form. Component failures
behind a 503, internal errors and key rotations are logged there. It stops
cleanly on `SIGINT` or `SIGTERM`.

## Backups

Stop the server for a consistent backup. Save together: the SQLite files, the
object store (disk directory with its index, or the S3 bucket), `config.yaml`,
`secrets.yaml`, `data/.encryption-key` and the generated `data/tls/` directory,
including the private CA key. Without the encryption key, the
outgoing signing keys stored in the database cannot be decrypted. Restore all of
them together and check that the server starts and documents download. See
[Storage](storage.md#backup).

## Upgrades

1. Read the changelog and back up as above.
2. Stop the server and replace the binary, or rebuild the image.
3. Start it. Pending database migrations run automatically.

A startup lock beside the database stops two servers from preparing the same
data at once. For Compose and Helm steps, see [Distribution](distribution.md#update)
and the [Helm chart](../examples/helm/README.md).

## Users and roles

Sign in as the initial administrator, change its password, and remove
`initial-password` from `secrets.yaml`. Then add accounts in **IAM → Users** and
assign roles in **IAM → Role assignments**, or with the CLI:

```sh
ordos-board login https://board.example.net --account admin
ordos-board user create alice --name "Alice Martin" --password "a-first-password"
ordos-board iam-binding create alice --role editor
```

`ordos-board user update alice --password ...` resets a password and revokes the
user's sessions. Builtin roles are `reader`, `editor`, `admin`
and `integration`; create custom roles with `ordos-board role create`. Give
automated clients service accounts, not user accounts. See
[Security](security.md#permissions).

If every administrator is locked out, stop the server, set `initial-password`
again and run `ordos-board recover-admin admin`. See
[Getting started](getting-started.md#updates-and-recovery).
