# Quickstart

This guide builds ordos-board from source, starts it on your machine and
creates a first intent. It takes a few minutes once the requirements are
installed.

## Requirements

- Go 1.27.5 or later
- git
- Node.js 26 and npm
- Python 3
- Docker, to run a local S3 server. You can use an existing S3 bucket instead.

## 1. Build

Clone the repository and build from its root:

```sh
git clone https://github.com/Kilantis/ordos-board.git
cd ordos-board
./run.sh build
BOARD_BIN="$PWD/build/$(go env GOOS)-$(go env GOARCH)/ordos-board/bin/ordos-board"
```

The server, with the interface embedded, is
`build/<platform>/ordos-board/bin/ordos-board`, where `<platform>` is your host,
such as `linux-amd64` or `darwin-arm64`.

## 2. Start an S3 server

Create a working directory for the board:

```sh
BOARD_DIR="$(mktemp -d "${TMPDIR:-/tmp}/ordos-board-demo.XXXXXXXX")"
printf 'Board working directory: %s\n' "$BOARD_DIR"
```

The board keeps attachments and proofs in an S3 bucket. For this example, start
[Versity S3 Gateway](https://github.com/versity/versitygw): it stores each object as
a file, and each directory under `objects/` is a bucket.

```sh
S3_SECRET="$(openssl rand -hex 24)"
mkdir -p "$BOARD_DIR/objects/ordos-board"
docker run -d --name ordos-board-demo-s3 --user "$(id -u):$(id -g)" \
  -p 127.0.0.1:7071:7070 -v "$BOARD_DIR/objects:/data" \
  -e ROOT_ACCESS_KEY=ordos-board -e ROOT_SECRET_KEY="$S3_SECRET" \
  versity/versitygw:v1.12.0 --port :7070 posix /data
echo "$S3_SECRET"
```

## 3. Configure

Copy the examples into the working directory:

```sh
cp examples/config.yaml examples/secrets.yaml "$BOARD_DIR/"
chmod 600 "$BOARD_DIR/secrets.yaml"
```

In `$BOARD_DIR/config.yaml`, set the public origin to match the listen
address, and the S3 server's address:

```yaml
listen: 127.0.0.1:8443
api-url: https://localhost:8443
store:
  s3:
    endpoint: http://127.0.0.1:7071
    bucket: ordos-board
```

In `$BOARD_DIR/secrets.yaml`, set the administrator's first password, 12 to
72 bytes, and the S3 credentials, with the secret key printed above:

```yaml
initial-password: choose-a-long-password
store:
  s3:
    access-key: ordos-board
    secret-key: the-printed-secret-key
```

## 4. Start

Run the server from its working directory:

```sh
cd "$BOARD_DIR"
"$BOARD_BIN" check
"$BOARD_BIN"
```

`check` validates the configuration without writing anything. The first start
creates `data/` with the SQLite database, an encryption key and a generated TLS
certificate, then logs `the board is serving`.

Leave the server running. In another terminal, change to the working directory
printed above and check that it answers:

```sh
curl --cacert data/tls/ca.pem https://localhost:8443/api/v1/health
```

## 5. Sign in

The certificate is signed by a root CA the board generated. Import
`data/tls/ca.pem` into your browser's or system's trusted certificates, then
open <https://localhost:8443>. Sign in as `admin` with the password from
`secrets.yaml`.

## 6. Create an intent

Open **Roadmap** and add an intent with a title. It receives an identifier such
as `I-1` and starts in the first state of the default process. Open it to write
its document, move it across the board or comment on it.

Stop the board with Ctrl+C when finished, then the S3 server with
`docker rm -f ordos-board-demo-s3`. This example keeps its data in a
temporary directory; use a permanent working directory for a board you want to
keep.

## Next steps

- [Process](process.md): replace the default states with your own.
- [Production](production.md): add users and run the board for a team.
- [Connect ordos](ordos.md): let ordos run work for intents.
- [Configuration](configuration.md): every startup setting.
