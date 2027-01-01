# API

All routes use `/api/v1`. The browser and integrations use the same API, with
[session or service authentication](security.md).

## Routes

| Resource | Routes relative to `/api/v1` |
| --- | --- |
| Authentication | `POST /auth/login`, `GET /auth/me`, `POST /auth/logout`, `POST /auth/renew`, `PUT /auth/password`, `GET /auth/sessions`, `DELETE /auth/sessions/{session}`, `POST /auth/token` |
| Intents | `GET`/`POST /intents`, `GET`/`PUT`/`PATCH /intents/{intent}` |
| Intent lifecycle | `POST /intents/{intent}:close`, `:open`, `:transition`, `:reorder` |
| Dependencies | `GET /intents/{intent}/dependencies` (written through `PATCH /intents/{intent}`) |
| Runs | `GET`/`POST /runs`, `GET`/`PUT /runs/{run}`; see [Runs](#runs) |
| Proof | `GET`/`PUT /intents/{intent}/proof` (one per intent) |
| Intent comments | `GET`/`POST /intents/{intent}/comments`, `PUT`/`DELETE /intents/{intent}/comments/{comment}` |
| Topics | `GET`/`POST /topics`, `GET`/`PUT`/`DELETE /topics/{topic}` |
| Topic comments | `GET`/`POST /topics/{topic}/comments`, `PUT`/`DELETE /topics/{topic}/comments/{comment}` |
| Topic reading | `POST /topics/{topic}/comments:markRead` |
| Notifications | `GET /notifications`, `GET /intents/{intent}/notifications`, `POST /notifications:markRead`, `POST /notifications/{notification}:markRead`, `POST /intents/{intent}/notifications:markRead` |
| Attachments | `GET`/`POST /objects`, `GET`/`DELETE /objects/{object}`, `GET /objects/{object}/metadata` |
| Configuration | `GET`/`PUT /settings`, `GET`/`PUT /process` |
| Webhooks | `GET`/`POST /webhooks`, `GET`/`PUT`/`DELETE /webhooks/{webhook}`, `POST /webhooks/{webhook}:test` |
| Webhook deliveries | `GET /webhooks/deliveries`, `POST /webhooks/deliveries/{delivery}:retry` |
| Outgoing signing key | `GET /signingKey`, `POST /signingKey:rotate` |
| Users | `GET /iam/users`, `GET`/`POST`/`PATCH`/`DELETE /iam/users/{account}`, `POST /iam/users/{account}:resetPassword`, `GET /iam/users/{account}/sessions`, `DELETE /iam/users/{account}/sessions/{session}` |
| Service accounts | `GET /iam/serviceAccounts`, `GET`/`POST`/`PATCH`/`DELETE /iam/serviceAccounts/{account}`, `GET`/`POST /iam/serviceAccounts/{account}/keys`, `GET`/`DELETE /iam/serviceAccounts/{account}/keys/{key}`, `GET /iam/serviceAccounts/{account}/jwks.json` (public) |
| Roles and permissions | `GET /iam/roles`, `GET`/`PUT`/`DELETE /iam/roles/{name}`, `GET /iam/permissions` |
| Bindings | `GET`/`PUT /iam/bindings`, `GET`/`PUT`/`PATCH`/`DELETE /iam/bindings/roles/{role}`, `GET`/`PUT`/`PATCH`/`DELETE /iam/bindings/principals/{principal}` |
| Federations | `GET`/`POST /federations`, `GET`/`PUT`/`DELETE /federations/{id}` |
| Health | `GET /health` (public) |
| Generated root certificate | `GET /ca` (public; 404 when HTTPS is disabled or a certificate was supplied) |

Intent reads include comment and unread counts, the current proof summary,
the latest run and a `pending` flag. `GET /runs?group=intent` returns the
latest run, including its steps, for each intent with a reported run.

`/.well-known/openid-configuration` and `/.well-known/jwks.json` sit at the
origin's root, outside `/api/v1`. Both are public: they are what a receiver of a
[federation-authenticated call](security.md#outgoing-federation) reads to verify
the token this board signed.

## Permissions

Permissions are named `<resource>.<verb>`, following route nesting:
`intents.comments.create` and `iam.serviceAccounts.keys.delete`. An operation
has its own permission, named after it:

- A standard operation uses its verb: `list` and `get` for GET on a collection
  or a resource, `create`, `update` and `delete`.
- An action uses its own verb: `:close` requires `intents.close`.

Operations share a permission when they read or change the same data, so that
holding one without the other would serve no purpose. HEAD uses the permission
of GET on the same path, and PUT and PATCH are both the resource's `update`.
Reading a resource covers its metadata and the views nested under it, such as
an object's metadata or a service account's keys; changing it covers every
operation that changes it, such as `iam.bindings.update` for one principal's
roles, one role's principals or every assignment at once. Marking a collection
as read uses the permission that lists it. Operations keep separate permissions
when someone may need one without the other. For example, `iam.roles.list`
returns each role's `name` and `builtin` flag. Reading its permissions requires
`iam.roles.get`. Closing and reopening intents, listing and revoking sessions,
and creating and deleting keys also have separate permissions. Password resets
require their own permission.

Permissions are granted through roles only. The contract names each
operation's permission (`x-ordos-board-permission`), and `GET /iam/permissions`
lists the catalog.

## Writes

Account IDs, service key IDs and role names must fit in one URL path segment.
They cannot contain `/`, backslashes, control characters or surrounding
whitespace, equal `.` or `..`, or start with `sa:` or `fed:`. The limits are
200 UTF-8 bytes for account IDs and role names and 120 bytes for key IDs.
URL-encode identifiers when building paths.

GET does not mark notifications as read. Use a `:markRead` action.
`:close` and `:open` set an intent's `closed` flag without changing its workflow
state; neither takes a body. Repeating either action is harmless. `:transition`
changes the state of an open intent and accepts an optional `from` state to
detect a stale move; a transition to the intent's current state changes
nothing, not even when it last moved. `:reorder` takes a position in the
complete priority order, counted from zero; an intent's `position` is its rank
in that order.

`PUT /process` replaces the configured states and requires the observed
`version`. For each removed state, supply a `reassign` entry mapping its key
to a state in the new definition. A missing or invalid mapping returns 400.
Reassignment and removal happen in the same transaction. States have a key,
name, optional note and `outside` flag; there are no roadmap statuses or groups.

`POST /intents` assigns an identifier from `idPrefix` in `/settings` and an
incrementing counter, such as `ORD-42`. An empty prefix uses `I`. The request
has no `id` field. Existing identifiers are skipped during allocation.

`PATCH /intents/{intent}` changes only supplied fields. Its optional
`dependencies` field replaces the intents this intent depends on. Dependency
cycles are rejected, and changes emit `intent.dependencies.changed`.
`GET /intents/{intent}/dependencies` returns both outgoing dependencies and
intents that depend on this one.

To protect against concurrent edits, copy the intent's `etag` into the optional
`If-Match` header on PUT or PATCH. If the document has changed since you read it,
the server returns 412 and leaves the intent unchanged. The `etag` covers only
the document fields. Changes to state, priority or dependencies leave it intact.

`PUT /intents/{intent}/proof` replaces the intent's current proof. The document's
`id` must match the intent in the path. Send JSON up to 4 MiB; convert ordos YAML
reports to JSON first. The server preserves the original bytes, including unknown
fields. See [document formats](formats/README.md) for sections and media references.

Read a conversation with `GET .../comments`. Individual comments support `PUT`
and `DELETE`. `POST /intents/{intent}/comments` accepts an optional `proof` ID
identifying the current proof filing. These comments share the intent's
conversation and comment permissions. Topic comments do not accept a
`proof` field.

Send each attachment as the raw request body with its filename in
`X-File-Name` (up to 255 UTF-8 bytes). The runtime setting `uploadLimit`
defaults to 8 MiB. Include the returned file IDs in the comment.
Downloads require authentication and use
`Content-Disposition: attachment` by default. `?preview=true` permits inline
PNG, JPEG, GIF, WebP, MP4 and WebM for proof playback; other types stay attachments.

Proof filing and comment creation accept `Idempotency-Key`. A retry after a
successful write returns the existing record without creating another webhook
event. Reusing the key with different content, a different thread or another
comment author returns 409. Proof retries must contain the same JSON bytes and apply to the current filing.
Webhook delivery itself can be retried; receivers should honor its stable
idempotency key.

## Errors

Failures use an HTTP status and a structured body:

```json
{
  "code": "INVALID_ARGUMENT",
  "message": "invalid state",
  "details": [{"type": "field_violations", "field": "state", "description": "unknown state"}]
}
```

| Code | HTTP status |
| --- | --- |
| `INVALID_ARGUMENT` | 400 (framework input errors may use another 4xx status) |
| `FORBIDDEN`, `INSUFFICIENT_PERMISSION` | 403 |
| `NOT_FOUND` | 404 |
| `METHOD_NOT_ALLOWED` | 405 |
| `CONFLICT` | 409 |
| `PRECONDITION_FAILED` | 412 when a version check fails or a create-only request targets an existing resource |
| `PRECONDITION_REQUIRED` | 428; the replacement of bindings or of a federation lacks `If-Match` |
| `RATE_LIMITED` | 429; retry delay in `details` |
| `INTERNAL` | 500; diagnostics in server logs |

`args` optionally supplies context such as the missing permission. Clients should
branch on codes rather than matching message text.

## Pagination and limits

Paginated collections return `items` and an optional `next`. Pass `next` as
`after` for accounts, keys, sessions, IAM bindings and federations. Use `cursor`
for other paginated collections. The default `limit` is 50 (25 for webhook
deliveries) and the maximum is 200. Unknown query parameters are rejected.

Pass `next` unchanged with the same filters. A full page may return a cursor even
when the following page is empty. Cursors are continuation positions, not a
snapshot: concurrent edits or reordering can change later pages.

Filtering and sorting happen in SQL before `LIMIT`; the cursor contains the
last sort value and identifier, not an offset. The interface shows a
visited-page number with Previous / Next. Changing filters or sort restarts
at the first page.

| Route | Filters |
| --- | --- |
| `/intents` | `state`, `closed` (`true`/`false`), `search`, `order` (`priority` or `updated`), `pending` (`true`/`false`) |
| `/topics` | `search` across titles, `archived`. Message search and `preview` require `topics.comments.list`. The reserved `roadmap` discussion is excluded. |
| `/intents/{intent}/comments`, `/topics/{topic}/comments` | `search`, `direction` (`asc`, the default, or `desc`) |
| `/notifications` | `kind` (repeatable; also the priority order for `perIntent=top`), `unread`, `perIntent=top` |
| `/intents/{intent}/notifications` | none; always that intent's own feed |
| `/runs` | `search` (run ID, intent ID or title), `intent`, `group` (`intent`: one row per intent, its latest run) |

`pending` selects intents with unread proof, comment or merge-request-ready
notifications for the caller. Filtering precedes pagination and applies to the
reported `total`. Acknowledging those notifications clears the flag.
`perIntent=top` selects the highest-priority unread notification for each
intent, using `kind` order or, by default, proof, comment, then merge request.
Ranking covers the full matching history before the page is selected.

Runs are ordered by their most recent report. With `group=intent`, each intent
appears once with its latest run; intents without runs are omitted.
An `updatedAt` field is not a version covering all related resources.

The UI's account, session and key collection loader follows at most 50 pages,
then reports an error rather than displaying an incomplete list.

## Runs

ordos reports the runs it executes for an intent. The board stores the latest
report of each run, shows it on the intent and links to the run in ordos. It
does not start or control runs. Reporting requires `runs.create` and
`runs.update`, which the `integration` role holds.

`POST /runs` records a new run and returns 201. `PUT /runs/{run}` replaces
everything the board holds about that run: fields left out are cleared. Both
take the same body, up to 256 KiB:

```json
{
  "id": "run-1",
  "intent": "ORD-42",
  "workflow": "build",
  "url": "https://ordos.example.net/runs/run-1",
  "branch": "ord-42",
  "request": "!12 draft",
  "progress": {"step": "test", "stepIndex": 2, "stepCount": 3},
  "steps": [
    {"name": "code", "status": "done", "elapsed": 340},
    {"name": "test", "status": "now", "jobs": 4},
    {"name": "review", "status": "not reached"}
  ]
}
```

| Field | Meaning |
| --- | --- |
| `id` | ordos's run identifier: 1 to 64 ASCII letters, digits, underscores, dashes or dots. Required by `POST`; `PUT` takes it from the path. |
| `intent` | The intent the run works on. Required. On `PUT`, it must be the run's intent. |
| `workflow` | What ordos ran. |
| `url` | An `http` or `https` address of the run in ordos. |
| `branch` | The working branch. |
| `request` | The merge request as the forge names it, such as `!12 draft`. |
| `progress` | The current `step`, `stepIndex` counted from one, `stepCount`, and an optional closing `summary`. `stepIndex` cannot exceed a nonzero `stepCount`. |
| `steps` | Up to 500 steps, each with a `name`, a `status` (`done`, `now` or `not reached`), an optional `jobs` count and `elapsed` seconds. |

The response is the stored run with `reported`, the time of the latest report.
`POST` with an existing `id` returns 409; `PUT` for an unknown run, or with
another intent, returns 404. An unknown intent returns 404. Closed intents still
accept run reports.

When `request` is set and does not contain `draft` (case-insensitive), the
board records a `run.mergeRequest.ready` event: on the first report of a ready
request, or when a request changes from empty or draft to ready. The event
carries `{{intent.id}}` and `{{run.id}}` for webhooks and counts toward the
intent's `pending` flag.

## Notifications

`GET /notifications` and `GET /intents/{intent}/notifications` read recorded
events independently of webhook configuration. Event kinds are listed under
[webhooks](configuration.md#webhooks). Each notification includes its `kind`,
optional `intent` and a `summary` captured when the event occurred.

`POST /notifications/{notification}:markRead` marks one notification as read.
`POST /notifications:markRead` marks all current notifications as read.
`POST /intents/{intent}/notifications:markRead` marks all current notifications
for that intent as read. Read markers belong to the caller.

Topic comment counts use separate conversation markers.
`POST /topics/{topic}/comments:markRead` marks that topic's current comments as
read for the caller and requires `topics.comments.list`. It also applies to the
reserved `roadmap` topic. Opening a conversation does not mark it as read;
later comments remain unread. Notification acknowledgements do not change these
conversation markers.

Intent comment unread counts use `intent.comment` notifications. A comment's
creation notification is marked as read for its author. Events and webhook
deliveries are recorded in the source change's transaction; idempotent retries
do not emit another event.

## Custom roles

`PUT /iam/roles/{name}` replaces all permissions on a role. Add
`?allowMissing=true` to create the role if it is missing. To create a role
only if the name is available, also send `If-None-Match: *`.

To update or delete only the version you read, send the ETag from
`GET /iam/roles/{name}` in the `If-Match` header of the PUT or DELETE request.
A failed condition returns 412.

## IAM bindings

Bindings assign roles to existing users, service accounts or federated principals.
Each binding returns its `principal`, principal `kind` and assigned `roles`.
`GET /iam/bindings` lists assignments; `/iam/bindings/roles/{role}` addresses a
role's principals, and `/iam/bindings/principals/{principal}` addresses one
principal's roles. Encode the principal as one URL path segment.

Each GET returns an `ETag` for its complete view, independent of pagination.
Send it as `If-Match` on a replacement PUT. To assign a principal's first roles,
use `PUT .../principals/{principal}?allowMissing=true` with `If-None-Match: *`.
A stale condition returns 412; a missing condition returns 428. A replacement
must contain the complete intended set, not just a page of a listing.

PATCH accepts `add` and `remove` arrays and preserves unrelated assignments.
A value cannot appear in both arrays. DELETE revokes the addressed assignments.
All mutations are atomic, enforce the grant ceiling and preserve an enabled
administrator. Mutation responses are paginated too. Empty principal bindings
are removed; account records remain.

## Federations

`GET /federations/{id}`, and the responses to its creation and replacement,
return an `ETag` for the stored federation. `PUT /federations/{id}` replaces an
existing federation and requires that ETag as `If-Match`: a missing condition
returns 428, and a federation changed since it was read returns 412. Read it
again and reapply the change. The ordos-board CLI federation commands send the
ETag of the federation they read.

## Webhook deliveries

The list and detail endpoints include an `etag` for each webhook. Copy it
verbatim into the optional `If-Match` header on PUT or DELETE. If the webhook
has changed since you read it, the server returns 412 and leaves it unchanged.

`GET /webhooks/deliveries` returns cursor-paginated delivery outcomes under
`webhooks.deliveries.list`. `POST /webhooks/deliveries/{delivery}:retry`
requeues a terminal failure under `webhooks.deliveries.retry`. See
[configuration](configuration.md#webhooks) for retry timing and receiver
deduplication.

## MCP

The server exposes Streamable HTTP MCP at `/mcp`, outside the `/api/v1` prefix.
There is no separate process or operator CLI.

Authenticate with a service account: sign an assertion with its private key,
exchange it at `POST /api/v1/auth/token`, then send the returned access token as
`Authorization: Bearer TOKEN` on every MCP request. Exchange a new assertion
when the token expires. The client or its connector must support this exchange;
a generic MCP client cannot use the private credential JSON as a bearer token.
Browser cookies and job tokens are not accepted. See [Security](security.md)
for assertion fields and key management.

`tools/list` describes the available operations and their input schemas, derived
from the HTTP contract. Tool names use underscores, for example `list_intents`,
`get_intent`, `create_intent` and `file_proof`. Arguments separate path parameters,
query parameters, the JSON body and supported headers:

```json
{"name":"list_intents","arguments":{"query":{"limit":20}}}
```

```json
{"name":"get_intent","arguments":{"path":{"intent":"ORD-1"}}}
```

Proof and comment tools accept `header: {"Idempotency-Key": "..."}`.
Writes pass through the HTTP validation and authorization routes; MCP grants
no additional permissions. Tool discovery is common to service accounts,
but each call requires the permission of its HTTP operation. Revoking a service
key also invalidates its MCP access.

Tools cover JSON project operations, including intents, proofs, conversations,
runs, notifications and settings. Identity administration and binary
uploads/downloads remain HTTP operations. Requests and retained responses are
bounded to 2 MiB;
use smaller pages or HTTP for larger documents and attachments. Tool failures
set `isError`; HTTP refusals preserve their structured JSON body. A response
limit error does not undo a write that has already completed.

The transport is stateless. An Origin header, when supplied, must match the
configured public origin. Serve MCP through HTTPS like the rest of the API.

## Closed intents

Closing prevents document and outgoing dependency edits and workflow transitions,
including for administrators. Reopening requires `intents.open`, granted to editors
and administrators. Comments, proof filings, run reports and priority ordering
remain available. Closure belongs to the intent, independently of its state.

See [webhooks](configuration.md#webhooks) for source-change events and template
identifiers. All authors, including service accounts, can produce events.
