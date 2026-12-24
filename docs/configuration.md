# Configuration

## Startup files

`ordos-board` requires `./config.yaml`, or the file selected by `--config FILE`.
The configured secrets file defaults to `secrets.yaml`. Unknown and repeated
fields are rejected. Protect secrets with mode 0600; startup does not rewrite
configuration files. `ordos-board check` validates them without writing data.

Start with [the examples](../examples/).

| Setting | Meaning |
| --- | --- |
| `secrets-file` | Credentials file; default `secrets.yaml` |
| `data-directory` | Base for default data paths and encryption key; default `data` |
| `initial-admin` | Administrator identifier initialized once; default `admin` |
| `listen` | One address or a nonempty list of addresses in `host:port` form; serves HTTPS unless `https` is disabled |
| `api-url` | Public origin, also used as the incoming JWT audience; must use `https://` unless `https` is disabled |
| `https` | Defaults to enabled with a generated certificate. See below. |
| `interface` | External UI directory; omit to use the embedded production UI (API-only in dev) |
| `database.sqlite.path` | SQLite database file; default `data-directory/ordos-board.db` when `database` is omitted |
| `database.sqlite.readers` | Read connection limit; defaults to at least two |
| `database.sqlite.wait` | SQLite lock timeout; default `5s` |
| `store.disk.path` | Directory for objects and their index, created at startup |
| `store.disk.wait` | Startup lock timeout; absent or zero means `5s` |
| `store.s3.endpoint`, `bucket`, `region` | Alternative S3 storage settings |

Omitting `store` selects disk at `data-directory/store`. Otherwise choose one
backend. All relative paths use the process working directory, even if the
configuration file is elsewhere. An S3 bucket must already exist. For S3, put `store.s3.access-key` and `store.s3.secret-key` in
`secrets.yaml`.

### OpenID Connect

To enable browser sign-in, register a confidential client with an exact
redirect URI of `api-url` followed by `/api/v1/auth/oidc/callback`. Both
the public board origin and issuer must use HTTPS. Configure the provider
to accept client authentication with HTTP Basic and PKCE S256. Add the
following block to `config.yaml` and put `oidc-client-secret` in the secrets file.

```yaml
oidc:
  issuer: https://identity.example.net
  client-id: ordos-board
  ca-file: identity-ca.pem
  users:
    "c13287c7-c22e-4619-bf63-02b314616481": alice
```

For [RP-Initiated Logout](https://openid.net/specs/openid-connect-rpinitiated-1_0.html),
register the exact HTTPS `api-url` followed by `/sign-in` as a post-logout
redirect URI. The provider must accept `client_id` without `id_token_hint`.

Omit `ca-file` for system trust. Each key in `users` is the exact subject
(`sub`) from this issuer. Create the corresponding local user and assign roles
in the board before sign-in. Without `oidc`, the browser **Login** button is
disabled. Local passwords remain valid for the API and CLI. Restart the board
after changing these files.

### Multiple listen addresses

To listen on both loopback and a VPN interface:

```yaml
listen:
  - 127.0.0.1:8443
  - 192.0.2.10:8443
api-url: https://192.0.2.10:8443
```

All addresses serve the same API and certificate. If one cannot be bound,
startup fails and releases the others. Stopping the server closes all listeners.
The generated certificate covers the host in `api-url` and any
`https.additional-hosts`; adding a listen address does not add a certificate name.

### HTTPS

By default, `ordos-board` generates a root CA and a server certificate for the host
in `api-url` and any `https.additional-hosts`, stored under `data-directory/tls/`. The server certificate is
valid for one year and is renewed at startup when fewer than 30 days remain.
There is no renewal while the server is running: restart it during that window,
before the certificate expires. Renewal preserves the root CA, which is valid
for ten years and is not automatically renewed.

To call the API through additional names or IP addresses:

```yaml
listen: 0.0.0.0:8443
api-url: https://192.0.2.10:8443
https:
  additional-hosts:
    - ordos-board
    - localhost
    - 127.0.0.1
```

Use DNS names or bare IP addresses, without a scheme or port. Each address
must reach a listener (or a published container port). All serve the same API.
`api-url` remains the browser origin and JWT audience, including for service
tokens exchanged through an internal address.

Adding a host renews the server certificate at the next startup and preserves
the CA. `additional-hosts` applies only to generated certificates; when supplying
certificate files, include all required names in that certificate instead.

The root certificate is available in `data-directory/tls/ca.pem` and through
`GET /api/v1/ca`. The route returns 404 when HTTPS is disabled or a certificate
was supplied. To supply your own certificate:

```yaml
https:
  certificate-file: /etc/ordos-board/tls/fullchain.pem  # leaf plus any intermediates
  key-file: /etc/ordos-board/tls/privkey.pem
```

Both fields are required together. To run behind a proxy that terminates TLS
itself, disable native TLS and let `ordos-board` serve plain HTTP on `listen`:

```yaml
https: false
```

The secrets file also accepts `initial-password` (12–72 bytes). It is required
for first startup and `recover-admin`. Startup hashes it into SQLite once and
never reapplies it to existing or deleted identities. Normal password changes
use the API or interface. Recovery explicitly restores an administrator and
revokes their sessions. After initialization, the secrets file may contain `{}`
if it has no remaining credentials.

Outgoing private keys are generated at first startup and encrypted in SQLite.
The generated `data-directory/.encryption-key` file must stay readable only by the server user
and be backed up separately from the database. Losing it prevents decryption.

Configuration → Signing key shows the active public key. To rotate,
`POST /signingKey:rotate` generates a replacement and activates it in one
step. No restart is needed.

## Editable settings

`/settings` stores the upload limit (`uploadLimit`), the ordos address and the
intent ID prefix (`idPrefix`) in SQLite. The ordos address is the setting
`connections.ordosAddress`, read and written as `ordosAddress` on `/settings`.
The interface uses it as the default endpoint and audience of a new webhook;
the board does not call it otherwise.
`/process` stores the ordered workflow states; `/webhooks` manages outgoing calls.
Settings and process PUTs require the observed `version`. Webhook handlers check
the version they read while applying their edit. All share the configuration
version, so concurrent edits can conflict.

`idPrefix` and an incrementing counter produce intent identifiers such as `ORD-42`.
An empty prefix uses `I`. Intent creation does not accept a caller-supplied ID.

Each workflow state has a stable key, display name, optional note and `outside`
flag. States outside the sequence are listed separately. Rename a state without
changing its key. `PUT /process` replaces the states and requires a `reassign`
entry for every removed key, naming a state in the new definition. The same
transaction moves affected intents and removes the old states. See
[Process](process.md) for a walkthrough.

## Webhooks

Each webhook has an endpoint, HTTP method, trigger,
body template, authentication mode and enabled flag, at `/webhooks`.
`/settings` returns the supported events in `triggers`; configured process
state keys are also valid.

| Source | Events |
| --- | --- |
| Intent | `intent.created`, `intent.updated`, `intent.state.changed`, `intent.dependencies.changed`, `intent.closed`, `intent.opened` |
| Brainstorm | `topic.created`, `topic.updated`, `topic.archived`, `topic.unarchived`, `topic.deleted` |
| Proof | `proof.created` |
| Comments | `intent.comment`, `intent.comment.updated`, `intent.comment.deleted` |
| Brainstorm/roadmap messages | `topic.message`, `roadmap.message`, and each name followed by `.updated` or `.deleted` |
| Run | `run.mergeRequest.ready`, when a merge request is first reported ready or leaves draft |

A comment about a proof is an `intent.comment`, tagged with the proof's ID.

An unchanged save emits no update event. `intent.updated` concerns the
document; state and dependency changes have separate events. `:close` fires
`intent.closed`; `:open` fires `intent.opened`; `:transition` fires
`intent.state.changed`.
Deleting a brainstorm emits its deletion event without an event for each
removed message.

All these events are recorded in the [notification log](api.md#notifications),
independently of webhook configuration.

Bodies can include `{{intent.id}}`, `{{topic.id}}`, `{{comment.id}}`,
`{{proof.id}}`, `{{run.id}}` and `{{message}}`. Unavailable values become empty strings.
Comment events identify the parent, comment and proof when applicable. Other
events identify their source; proof events also include the intent ID.
Consumers fetch current source content through the API. A deletion identifies
what to remove from their copies; it is not a new message to answer.

Service-account actions emit events too. Consumers must filter message authors
and track processed messages to avoid answering their own automation. A content
synchronizer normally accepts updates from both human and service accounts.

A call authenticates as `none`, `service` or `federation`. A service call
exchanges a signed assertion for a token at the receiving service. A federation
call sends a token the board signs itself, addressed to the audience and
verified there against the keys the board
[publishes](security.md#outgoing-federation); nothing is exchanged first. Both
require an audience, and the endpoint must belong to it; a federation call's
audience must be an HTTPS origin, because that is where the token is verified.
Redirects are rejected.
Saving a webhook sends nothing. Test sends an actual request, even if disabled.
Automatic deliveries are recorded in SQLite in the same transaction as the
source change.

Network errors, HTTP 408, 429 and 5xx responses retry up to eight attempts:
5, 10, 20, 40, 80, 160 and 300 seconds after the preceding request finishes.
Preparation failures, such as missing signing credentials, stop immediately. Other non-success
responses stop immediately. Process → Deliveries shows outcomes and allows
manual retry of terminal failures. A delivery retains its endpoint and body
from the event; current credentials are resolved when sending.

The receiver should deduplicate `Idempotency-Key`: a lost response or interrupted
server can cause the same delivery to be sent again. Queued deliveries survive
restart; changing or removing a webhook does not remove accepted deliveries.

## Closed intents

An intent's `closed` flag is independent of its workflow state. `POST
/api/v1/intents/{intent}:close` sets it; `:open` clears it. Both take no body,
preserve the current state and are idempotent. New intents start open.

Closed intents reject document edits, dependency edits and workflow transitions.
Comments, proofs, run reports and priority ordering remain available. Reopening
requires `intents.open`, granted to editors and administrators; integrations can
close work but cannot reopen it. `:transition` takes a destination `state` and
an optional `from` to detect concurrent state changes.
