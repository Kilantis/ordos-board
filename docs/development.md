# Development

Start with the [Quickstart](quickstart.md). The Go module is at the
repository root; frontend commands use `ui/`. Use Go 1.26.10 or later;
Go 1.27 users need 1.27.3 or later for the equivalent security fixes.
Set `GOTOOLCHAIN=go1.26.10` to reproduce the checked toolchain.

## Checks

From the repository root:

```sh
./run.sh test
./run.sh ui
./run.sh ui build
```

`./run.sh ui` installs the interface dependencies when they are missing, then runs the frontend types and tests.

The Go script checks formatting, runs vet and executes tests with the race
detector. `./run.sh test unit` excludes files tagged `integration`;
`./run.sh test integration` selects their tests. `./run.sh cover` also reports
coverage. For focused checks:

```sh
go test -race -tags integration ./internal/intent/store
```

Database tests use real SQLite. Tests of restart, locking and durability use
files. S3 tests use an HTTP fixture; they do not certify a live provider.
Frontend tests use mocked HTTP responses with the real adapters, router and
React Query cache. Use `respondOnce` for rejected operations: the test checks
how the screen handles the response, while Go tests check the rule itself.
The fake still simulates CRUD and reading markers; it does not certify the Go
contract or a deployed frontend/backend combination.

Test observable behavior and known failure cases. Avoid tests that merely repeat
an implementation or succeed because a different error happened first.

Authentication integration tests use bcrypt at the production cost. They account
for much of a full run's duration, especially with `-race`; timings also depend
on CPU contention. Use the focused package or test selection during development.

## Changes

Keep applied SQL migration filenames and bytes unchanged; append migrations.
Use ordinary names and short comments explaining constraints. Keep API types,
frontend adapters and documentation aligned when changing a contract.

ordos-board does not import ordos packages and does not need ordos at runtime.

## Building and running

| Command | Result |
| --- | --- |
| `./run.sh build` | Builds the interface using the committed design system copy, embeds it in the server and packages the result in `build/packages/`. |
| `./run.sh build dev` | Compiles the server without an embedded interface. |
| `./run.sh package` | Packages an existing production build again, without rebuilding it. |
| `./run.sh serve DIRECTORY` | Runs `build dev`, then starts the server with `DIRECTORY` as its working directory. |

`build` and `package` accept `--platform` (`linux-amd64`, `linux-arm64` or
`darwin-arm64`; default the host) and `--version`. Without a version, builds use
the commit hash, with `-dirty` for local changes; `ORDOS_BOARD_VERSION` also sets
it. The server has no cgo dependency, so any host builds every platform.
`package` refuses a binary without an embedded interface or with another
version.

`serve` expects `config.yaml` and `secrets.yaml` in `DIRECTORY` and keeps its
data there, as described in [Getting started](getting-started.md#configure-and-start). Its
server has no embedded interface: use it with Vite, as below, or set
`interface` to a built interface directory. A configured `interface` directory
also overrides the embedded interface of a production build.

## Interface development

Start an API-only server for Vite. In its working directory, set:

```yaml
listen: 127.0.0.1:8081
api-url: http://localhost:5173
https: false
```

`127.0.0.1:8081` is Vite's default API target. Start the server with
`./run.sh serve DIRECTORY`, then, from the repository root:

```sh
npm --prefix ui ci
npm --prefix ui run dev -- --host localhost
```

Open `http://localhost:5173`. Vite forwards `/api` to ordos-board without
replacing the browser's Origin. Localhost browsers may accept Secure cookies on
HTTP; use a local HTTPS proxy if yours does not. Remote previews require HTTPS
and an `api-url` matching the preview origin.

`ORDOS_BOARD_SERVER` changes Vite's API target. `ORDOS_BOARD_HOST` and
`ORDOS_BOARD_HOSTS` set its bind address and allowed hostnames. See
[Frontend](frontend.md) for the interface's structure.

### Permissions in the interface

`./run.sh ui operations` writes `ui/src/api/operations.ts` from the Go route
declarations, without starting a server or opening a database: each
operation's `x-ordos-board-permission` as `operationPermissions`. CI checks
that the committed file matches.

The interface decides what it shows from the operations it calls, never from
permission names of its own (`ui/src/shell/permissions.ts`):

- Each route declares the operations needed to open its page in
  `staticData.access`. It can require one operation, all of a set (`allOf`),
  or any of a set (`anyOf`). The choice can depend on search parameters.
  Navigation hides inaccessible pages. Direct links show an access denied
  message when the caller lacks the required permissions.
  `router-access.test.ts` fails when an application page declares none.
- A control is shown when the caller may call the operation it triggers.
- A section that needs another read is left out when that read is refused.
- A form that needs a read to be filled in, such as the roles to choose from,
  requires that read as well as its write.

`useAllowed()` answers for one or more operations, all required; combine
answers with `&&` and `||`.

## Design system

The interface imports shared components as `@kilantis/sienna/...`, resolved
to `design-system/`. That directory holds a committed copy of the `src/`,
`LICENSE` and `NOTICE` of [Sienna](https://github.com/Kilantis/sienna), and
`design-system/SOURCE` records the Sienna commit it comes from.

To change a shared component, change it in Sienna, then copy it here:

| Command | Copies |
|---|---|
| `./run.sh design-system sync` | The checkout in `../sienna`, with its uncommitted changes. |
| `./run.sh design-system sync PATH` | The checkout at `PATH`. |
| `./run.sh design-system sync --ref REF` | A branch, tag or commit of the Sienna repository, or of `DESIGN_SYSTEM_REPOSITORY`. |

Commit the copy with the change that uses it. `./run.sh design-system check`
fails when `design-system/` differs from the copy recorded in `SOURCE`; CI runs
it, so edits made directly in `design-system/` are refused.

## Continuous integration

[CI](ci.md) runs the Go checks, the frontend tests and the production builds.
See [releases](ci.md#releases) for tags and manual verification.
