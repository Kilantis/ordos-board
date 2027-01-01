# Architecture

ordos-board is one Go process serving an HTTP API and a built React interface for one
project. Pages read stored data; they do not need ordos to answer synchronously.
ordos executes workflows and reports results using ordinary service accounts.

## Concepts

Intents, states, topics, proofs, runs and the other terms are defined in the
[Overview](overview.md#concepts). State keys are references; names are
presentation. A proof and its intent share a discussion; a comment tagged with a
proof also records the proof ID. Closing an intent sets its own `closed` flag
without changing its workflow state.

## Code map

The Go module is at the repository root.

| Package | Responsibility |
| --- | --- |
| `cmd/ordos-board` | Configuration, startup, shutdown, administrator command |
| `api` | HTTP routes, authorization and response types |
| `access` | Identities, permissions, passwords and service authentication |
| `process` | State definitions and transition checks |
| `intent` | Documents, priority order, dependencies and reported runs |
| `proof` | Proof validation, summaries and the one recorded document per intent |
| `discussion` | Comments, topics and attachments |
| `notification` | The persisted event log and its per-account read markers |
| `calls` | Webhook configuration, rendering and HTTP delivery |
| `configuration` | Editable workflow and webhook configuration |
| `settings` | Startup YAML files |
| `validate` | Shared field-validation errors |
| `db`, `storage` | SQLite and disk/S3 infrastructure |

Each domain's `store` package owns its SQL queries and migrations. Handlers use
concrete stores; HTTP types and SQL stay out of domain calculations.
Intent lists (`intents.list`) and individual reads (`intents.get`) include
comment, proof, run and pending activity summaries. The server reads these
from the corresponding stores in bounded queries. Concurrent changes can
affect the results between queries. See
[API limits](api.md#pagination-and-limits).

Proof and attachment bytes are uploaded before their SQL reference is committed.
These operations cannot share a transaction. Failure cleanup and backup
requirements are described in [storage](storage.md).
