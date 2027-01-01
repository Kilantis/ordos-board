# Getting started

No release has been published yet: build ordos-board from source. For the
shortest local path, see the [Quickstart](quickstart.md).

## Build

From the repository root, build ordos-board with its interface:

```sh
./run.sh build
```

Build requirements are Go 1.27.5 or later, git, npm, Node.js 26 and
Python 3. The build produces:

- `build/<platform>/ordos-board/bin/ordos-board`, the server with the embedded
  interface;
- `build/packages/ordos-board-<version>-<platform>.tar.gz`, a server archive with
  the binary, licenses, configuration examples and the Docker and Helm examples.

Deployment needs only the binary and configuration. Use
`./run.sh build --platform linux-amd64` (or `linux-arm64`, `darwin-arm64`) to
build for another platform.

## Run with Docker Compose

Build an archive for the Linux platform of your Docker host, extract it, and
follow the [distribution guide](distribution.md) from its `examples/docker/`
directory. It builds a local image from the supplied binary and serves
ordos-board at https://localhost:8443.

Once releases are published, the same archives are attached to each
[GitHub release](https://github.com/Kilantis/ordos-board/releases), with a
`SHA256SUMS` file; download one instead of building it.

## Configure and start

Create a working directory and copy `examples/config.yaml` and
`examples/secrets.yaml` into it. Protect the secrets file with mode 0600.
Set `listen`, the browser's public `api-url`, and a private `initial-password`
of 12–72 bytes. The administrator identifier defaults to `admin`. Point `store.s3`
to an existing bucket and put its credentials in the secrets file. The
[Quickstart](quickstart.md#2-start-an-s3-server) starts a local S3 server.

```sh
cd /srv/ordos-board
/path/to/bin/ordos-board check
/path/to/bin/ordos-board
```

The default configuration is `./config.yaml`; use `--config FILE` for another
location. Missing configuration is an error. Every relative path, including
the secrets filename, resolves from the terminal's current directory.

Startup creates `data/`, SQLite and an encryption key. It applies
migrations and initializes the administrator once. Subsequent starts preserve
account changes, including deletion. You may remove `initial-password` after
initialization. The secrets file remains required for the bucket's credentials.
There is no interactive installation step.

`ordos-board` serves HTTPS by default. Import `data/tls/ca.pem` into your client's
trusted certificates before connecting. Browser authentication requires HTTPS.
See [configuration](configuration.md) for certificate renewal, custom certificates
and deployment behind a proxy.
`GET /api/v1/health` returns component availability without authentication.
Production binaries serve the embedded UI; an explicit `interface` directory
overrides it. See [configuration](configuration.md).

## Updates and recovery

Stop the server and [back up the installation](storage.md#backup) before
replacing the binary. Restart the server. Pending migrations run
automatically. A local lock beside SQLite protects startup and recovery
preparation. A competing preparation fails; retry after the first finishes.
The lock does not let several running servers share a database.

Back up SQLite, the bucket and `data/.encryption-key`. Losing the key makes
encrypted credentials unreadable. A custom `data-directory` relocates this key.

Change passwords through the API or account menu. For emergency recovery,
stop the server, set `initial-password` in its configured secrets file and run:

```sh
/path/to/bin/ordos-board recover-admin admin --config config.yaml
```

Recovery requires an existing database: check the working directory and database
path first. The command creates a missing user or enables an existing one,
replaces their roles with `admin`, sets the password and revokes their sessions.
It keeps their display name.
Remove `initial-password` from the secrets file after recovery.

## Kubernetes

For Kubernetes installation and Ingress configuration, see the
[Helm chart](../examples/helm/README.md).
