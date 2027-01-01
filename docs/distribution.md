# ordos-board server distribution

This guide applies to a server archive, `ordos-board-<version>-<platform>.tar.gz`.
Build one from source with `./run.sh build`, which writes it to `build/packages/`.
Once releases are published, archives can also be downloaded from
<https://github.com/Kilantis/ordos-board/releases>.

`bin/ordos-board` targets the platform in the archive name and includes its interface.
Configuration, secrets and data belong to the installation, not the binary.

ordos-board is licensed under the Apache License 2.0. Keep `LICENSE`, `NOTICE`
and `THIRD_PARTY_NOTICES.txt` with the binaries when redistributing them. The
notices include the Go toolchain, compiled Go dependencies, production interface
dependencies and the embedded design system's license. The Docker image retains
these files under `/opt/ordos-board/`.

## Run directly

Copy `examples/config.yaml` and `examples/secrets.yaml` into your working
directory. Set `api-url`, point `store.s3` to an existing bucket and fill in the secrets.
Run `/absolute/path/to/ordos-board/bin/ordos-board --config config.yaml` from that directory.
Relative paths use the working directory. TLS certificates are generated
at first startup unless you configure your own.

## Test with Docker

Use a **Linux** distribution matching the Docker host architecture, including
when Docker runs on a Mac. The Dockerfile builds an image locally from the
supplied binary; it does not compile the application or pull an ordos-board image.

The Compose project includes an S3 server,
[Versity S3 Gateway](https://github.com/versity/versitygw), that keeps each object
as a file under `./objects`. From `examples/docker/`, fill in `secrets.yaml`.
Choose an S3 access key and a secret key, for example with `openssl rand -hex 24`,
and write the same pair in `secrets.yaml` and `objects.env`. Then run:

```bash
docker network inspect ordos >/dev/null 2>&1 || docker network create ordos
docker compose up -d --build
```

Trust the generated CA certificate in `./data/tls/ca.pem` in your browser and
open <https://localhost:8443>. The initial account
is `admin`, with the password set in `secrets.yaml`. Configuration, secrets,
`./data` and `./objects` are mounted from this directory. Only the board reaches
the S3 server, on a separate network. To connect remotely, change the port's
host address and the public `api-url` in config.yaml.

This quick test keeps data in the extracted directory. Before replacing that
directory for an update, move to a persistent installation layout.

## Keep installation files outside the distribution

Suggested layout, with the extracted distribution renamed to `server`:

```text
ordos-board/
├── server/
└── installation/
    ├── compose.yaml
    ├── config.yaml
    ├── secrets.yaml
    ├── objects.env
    ├── data/
    └── objects/
```

Copy the three YAML files and `objects.env` from `server/examples/docker/` into
`installation/` once.
In the copied Compose, set:

```yaml
build:
  context: ../server
  dockerfile: examples/docker/Dockerfile
```

Other relative paths resolve alongside the copied Compose file. Customize that
file and the application configuration directly; no `.env` or override is needed.
The external `ordos` network can be shared with ordos; the services have separate
Compose projects, state and configuration.

From `ordos-board/`, create the network once and install:

```bash
docker network inspect ordos >/dev/null 2>&1 || docker network create ordos
docker compose -f installation/compose.yaml up -d --build
```

For an ordinary launch:

```bash
docker compose -f installation/compose.yaml up -d --no-build
```

## Update

Read the changelog and back up the installation state. Replace `server/` with
the new distribution for the same platform, preserving `installation/`. Then, from
`ordos-board/`:

```bash
docker compose -f installation/compose.yaml up -d --build
```

This rebuilds the image from the supplied binary and recreates the service when
needed. `restart` alone keeps the old image. Apply any required Compose changes
from the changelog to your retained file. To inspect startup, use
`docker compose -f installation/compose.yaml logs -f`.

For Kubernetes installation and Ingress configuration, see the
Helm chart in `examples/helm/README.md`.
