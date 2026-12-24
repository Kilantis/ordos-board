# Quickstart

This guide builds ordos-board from source, starts it on your machine and
creates a first intent. It takes a few minutes once the requirements are
installed.

## Requirements

- Go 1.27.5 or later
- git
- Node.js 26 and npm
- Python 3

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

## 2. Configure

Create a working directory for the board and copy the examples into it:

```sh
BOARD_DIR="$(mktemp -d "${TMPDIR:-/tmp}/ordos-board-demo.XXXXXXXX")"
cp examples/config.yaml examples/secrets.yaml "$BOARD_DIR/"
chmod 600 "$BOARD_DIR/secrets.yaml"
printf 'Board working directory: %s\n' "$BOARD_DIR"
```

In `$BOARD_DIR/config.yaml`, set the public origin to match the listen
address:

```yaml
listen: 127.0.0.1:8443
api-url: https://localhost:8443
```

In `$BOARD_DIR/secrets.yaml`, set the administrator's first password, 12 to
72 bytes:

```yaml
initial-password: choose-a-long-password
```

## 3. Start

Run the server from its working directory:

```sh
cd "$BOARD_DIR"
"$BOARD_BIN" check
"$BOARD_BIN"
```

`check` validates the configuration without writing anything. The first start
creates `data/` with the SQLite database, the object store, an encryption key
and a generated TLS certificate, then logs `the board is serving`.

Leave the server running. In another terminal, change to the working directory
printed above and check that it answers:

```sh
curl --cacert data/tls/ca.pem https://localhost:8443/api/v1/health
```

## 4. Sign in

The certificate is signed by a root CA the board generated. Import
`data/tls/ca.pem` into your browser's or system's trusted certificates, then
[configure OpenID Connect](configuration.md#openid-connect) and map a trusted
subject to `admin`. Open <https://localhost:8443>, choose **Login** and sign
in at the provider.

## 5. Create an intent

Open **Roadmap** and add an intent with a title. It receives an identifier such
as `I-1` and starts in the first state of the default process. Open it to write
its document, move it across the board or comment on it.

Stop the server with Ctrl+C when finished. This example keeps its data in a
temporary directory; use a permanent working directory for a board you want to
keep.

## Next steps

- [Process](process.md): replace the default states with your own.
- [Production](production.md): add users and run the board for a team.
- [Connect ordos](ordos.md): let ordos run work for intents.
- [Configuration](configuration.md): every startup setting.
