# Working on ordos-board

ordos-board tracks roadmap items, intents, proofs and conversations; ordos
executes workflows. They communicate through public APIs, never through each
other's internal packages or databases.

The Go module is at the root, with its code in `cmd/` and `internal/`; `ui/`
holds the interface and `docs/` the documentation. The
[development guide](docs/development.md) covers building and testing.

Follow the user's objective and accepted decisions. Resolve ordinary
implementation choices yourself; ask about missing decisions that materially
change the result. Preserve unrelated work, and make behavior changes explicit
during readability work. Commit, merge or push only when the user asks.
`CLAUDE.md` links to this file.

## Conventions

- Applied SQL migrations are immutable: the migration ledger checks their bytes.
  Add a migration for a schema change.
- Tests that open files, sockets or databases use `//go:build integration`.
- Preserve route permissions and parent-resource checks. States have no owner;
  account management stays separate from workflow configuration.
- UI HTTP fixtures test interactions; product guarantees are tested against the
  Go implementation.
- Documentation and comments describe current behavior. They do not narrate
  history or justify a former state; the changelog and Git history do that.
- Public content is in English and uses synthetic data.

## Checks

`./run.sh test` checks formatting, runs vet and executes the Go tests with the
race detector; `unit` or `integration` selects a level. `./run.sh ui` runs the
interface types and tests. Choose the checks for the affected behavior; prose
edits alone do not need the Go suite. Deliver when the requested behavior and
its checks are satisfied, and state what you could not verify.

## Design system

The interface's shared components come from Sienna, the design system shared
with ordos, which has its own repository. `design-system/` is a committed copy
of it: do not edit it here, the CI refuses it. Change Sienna (by default a
checkout in `../sienna`), then run `./run.sh design-system sync` and commit the
copy with the change that uses it.
