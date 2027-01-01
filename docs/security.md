# Security and access

## People

Passwords use bcrypt. `POST /auth/login` issues a 12-hour session in a
`__Host-ordos-board-session` cookie: Secure, HttpOnly, SameSite=Strict, path `/`.
`GET /auth/me` reads it back, `POST /auth/renew` extends it, `POST
/auth/logout` ends it. The server stores credential hashes. Browser writes
require the configured Origin and `X-CSRF-Token` returned with the session.

Renewal replaces the session. A password reset (`iam.users.resetPassword`,
distinct from the routine name/enabled `PATCH`) and disabling an account
revoke its credentials; an administrator can also revoke one of its sessions
at `DELETE /iam/users/{account}/sessions/{session}`. `GET /auth/sessions` and
`DELETE /auth/sessions/{session}` are the self-service equivalent: they
address only the caller's own sessions and cannot cross account ownership.
The local `recover-admin USER --config FILE` command creates or recovers an
administrator. The API protects the last user capable of administering
identities.

Login limits are global: at most two concurrent password checks, a burst of
five and replenishment of one per second. Per-client network rate limiting
belongs at the reverse proxy; ordos-board does not implement it.

`ordos-board login https://board.example.net --account admin` prompts for a
password. Use `--credentials FILE` for a service account instead. Supply an
origin without a path, query or embedded credentials.

Remote commands use the saved credential. `ordos-board logout` attempts to
revoke a browser session and removes the local credential even if the server
is unreachable. `logout --local` skips the server request. Service tokens
expire after five minutes or when their key is revoked.

## Service accounts

Register an Ed25519 public key on a service account. The caller signs a JWT with
`kid`, `sub`, `aud`, `iat`, `exp` and unique `jti`, then posts
`{"assertion":"..."}` to `/api/v1/auth/token`. The audience is ordos-board's public
origin. Assertions last at most one minute; validation allows 30 seconds of
clock skew and rejects replays. The returned bearer token lasts five minutes.

Every authenticated request checks the account and key. To rotate an incoming
key, register the replacement, update the caller, then revoke the old key.
Revoking it also invalidates tokens issued through it.

ordos-board stores only incoming public keys. `POST /iam/serviceAccounts/{account}/keys`
accepts two modes. `register` stores a caller-supplied `publicKey`.
`generate` creates a key pair on the server and returns the private key once
for the browser to download.

The CLI command `ordos-board service-account key generate ID KEY --output FILE`
creates the pair locally, writes a new private file and registers only the
public key. If registration fails, the file is removed. Use
`ordos-board login https://board.example.net --credentials FILE` to sign in.
A lost private key cannot be recovered. Outgoing webhook private keys are encrypted in SQLite with the installation
`data-directory/.encryption-key`, stored outside the database with owner-only access. Back up both.
`POST /signingKey:rotate` generates a replacement outgoing key and activates
it in one call; no restart is needed.

Anyone can fetch a service account's registered public keys from
`GET /iam/serviceAccounts/{id}/jwks.json`. This endpoint returns a JWK Set
(`kty: OKP`, `crv: Ed25519`) that verifiers can cache for 60 seconds.
The authenticated `GET .../keys` endpoint returns the same keys in PEM format.

## Outgoing federation

A webhook with `authentication: federation` presents a JWT the board signs with
its active outgoing key, instead of exchanging an assertion for a token. The
claims are `iss` (this board's `api-url`), `sub` (the signing account), `aud`
(the call's audience), `call`, `trigger`, `iat`, `exp` and a unique `jti`. A
token lasts five minutes and is sent only to its audience; redirects are never
followed. The board refuses to sign when `api-url` is not an HTTPS origin,
because that origin is where the receiver fetches the verifying keys.

Two public endpoints serve that receiver, at the origin's root rather than under
`/api/v1`:

| Endpoint | Content |
| --- | --- |
| `/.well-known/openid-configuration` | `issuer`, `jwks_uri` and `EdDSA` as the signing algorithm |
| `/.well-known/jwks.json` | The active outgoing key and keys retired in the last six minutes, as a JWK Set (cached 60 seconds) |

`POST /signingKey:rotate` generates and activates a replacement key atomically.
A receiver refreshes its cached JWK Set when it encounters an unknown `kid`
(see below). The retired key remains published for six minutes, covering the
five-minute token lifetime and clock skew.

Register this board at the receiver as a federation whose issuer is the board's
`api-url`, and whose audience is what the calls address. A federation call's
audience must be an HTTPS origin, with no path, query or fragment: it names the
receiver that verifies the token, and nothing else.

## Incoming federation

ordos-board can also authenticate a bearer token issued by an external, trusted
identity provider — a GitHub Actions OIDC token, another ordos-board or ordos instance,
anything that exposes OIDC discovery and a JWKS — without creating a local
account for it. `POST /federations` registers one:

```
ordos-board federation create github-actions \
  --issuer https://token.actions.githubusercontent.com \
  --audience https://ordos-board.example.net \
  --subject '{{repository}}:{{ref}}'
ordos-board federation attribute add github-actions --name repo --value '{{repository}}'
```

A federation renders values from the verified claims with templates. A
placeholder names a claim, `{{sub}}`; a nested field is a path,
`{{actor/login}}`, and an array element an index, `{{groups/0}}`. Text outside
the braces is literal, so `{{repository}}:{{ref}}` and `{{owner}}_{{repo}}`
both work. Nothing else is interpreted — no filters, defaults or conditions.
A template must reference at least one claim, and a claim that is missing or
is not a string, number or boolean rejects the token rather than resolving to
nothing.

Use `subject set` to choose which claims identify a caller. The rendered
subject becomes part of the caller's ID, `fed:<federation>:subject:<identity>`.
Use `attribute add` to map other claims for role assignments. The name
`subject` is reserved for the identity template.

For an issuer with a private certificate authority, supply its PEM certificates
with `--ca-bundle FILE`. The board always verifies TLS certificates.

A federation binding grants roles to a principal of the form
`fed:<federation-id>:<attribute>:<value>`. The value includes everything after
the third colon, so it can contain slashes, colons or `@`. Federation IDs and
attribute names use lowercase letters, digits and hyphens.

```
ordos-board iam-binding create fed:github-actions:repo:org/name --role reader
ordos-board iam-binding create fed:github-actions:subject:org/name:refs/heads/main --role editor
```

Each binding matches one attribute. Use `subject` to grant roles to one caller
or a mapped attribute to grant them to everyone with the same value. A caller
receives the union of all matching roles. The board denies access if no binding
grants a role.

When combining claims, choose a separator that cannot appear in either claim.
For example, `{{a}}{{b}}` produces the same identity for `x` and `yz` as it does
for `xy` and `z`.

`ordos-board federation disable <id>` stops authenticating its
tokens on the very next request; deleting a federation cascades its grants.
Changing a federation requires permission to grant its existing roles.
On creation, a federation defaults to enabled. On replacement, omitting
`enabled` preserves its current state. The body ID must match the URL.
Use HTTPS URLs without embedded credentials or fragments, an issuer without
a query string, and at least one nonblank audience.
The board rejects credentials over 64 KiB and claims over 16 KiB before
contacting the issuer. It fetches the discovery document and JWKS with a
five-second timeout, a 64 KiB response limit and no redirects. It trusts
system roots and any certificates supplied with `--ca-bundle`. The cache
lasts up to ten minutes. An unknown `kid` can trigger an early refresh.
The board limits how often it refreshes and combines concurrent requests.

## Permissions

Grants are project-wide. There are no per-intent access lists. Each API
operation declares its permission; nested-resource ownership and
composite-view checks happen in handlers.

| Role | Access |
| --- | --- |
| `reader` | Read work, process, the filed proof, notifications, discussions and roles |
| `editor` | Reader plus document edits (including dependencies), lifecycle and order changes, discussions, uploads, and read access to settings and webhooks |
| `admin` | All permissions except editing and deleting comments |
| `integration` | Create, edit, move, reorder and close intents. Read and file proofs, report runs, read the process and notifications, download and upload files, read and update topics, read and post topic comments, and manage intent comments. |

The exact grants live in [role.go](../internal/access/role.go).
States have no owner. Closure belongs to each intent. Closed intents reject
document and dependency edits and workflow transitions, even for administrators.
`intents.open` permits reopening; editors and administrators hold it, integrations
do not. Comments, proofs and run reports remain available. Comment update and
delete permissions do not depend on authorship.

An account can have several roles. `GET /iam/users/{id}` and
`GET /iam/serviceAccounts/{id}` return its assigned `roles`, possibly empty.
Account creation and PATCH requests do not accept roles; use IAM bindings to
manage assignments. Account lists accept `name`, a case-insensitive substring
filter on the ID or display name, applied before pagination.

`PUT /iam/roles/{name}` replaces a custom role's `permissions`. Add
`allowMissing=true` to create a missing role. To avoid replacing an existing
role, also send `If-None-Match: *`. To update or delete
only the version you read, send the ETag returned by GET in the `If-Match`
header of the PUT or DELETE request. A failed condition returns 412.

By default, `ordos-board role update` and `role delete` skip the version check.
To enable it, pass the `etag` from `ordos-board role show NAME` with `--etag`.
The CLI requires at least one
`--permission` for role creation or replacement and at least one `--role` for
binding creation or replacement. Use
`iam-binding delete` to revoke all roles from a principal.

`GET /iam/roles` requires `iam.roles.list` and returns each role's `name` and
`builtin` flag. `GET /iam/roles/{name}` requires `iam.roles.get` and includes
the role's permissions. Readers, editors and administrators have both permissions.
Integrations have neither. Any authenticated caller can read the permission
catalog with `GET /iam/permissions`.

Custom roles cannot use built-in role names. Callers can grant only permissions
they hold, with one exception. Callers with all the permissions of `admin`
can also grant permission to edit and delete comments. They need a separate
grant to edit or delete comments themselves.

The board checks role permissions on every authenticated request. Changing an
account's role assignments revokes its active sessions and access tokens.
The API contract lists each operation's permission (`x-ordos-board-permission`).
The interface uses those permissions to decide which pages and actions to show.
`DELETE /iam/roles/{name}` rejects built-in roles and returns 409 if the role
is still assigned.

A binding identifies its principal as an account ID for a user, `sa:<name>` for
a service account, or `fed:<federation-id>:<attribute>:<value>` for a federated
principal. URL-encode the complete string when using it as a path segment.
`GET/PUT /iam/bindings` lists or replaces all assignments. Role and principal
views support GET, PUT, PATCH and DELETE at `/iam/bindings/roles/{role}` and
`/iam/bindings/principals/{principal}`. `iam.bindings.list` reads every
assignment, `iam.bindings.get` reads a role or principal view, and
`iam.bindings.update` covers every change, including replacing all assignments.
See [IAM bindings](api.md#iam-bindings) for replacement preconditions.
`ordos-board iam-binding list|create|show|update|delete` uses the same principal strings.

## Deployment and content

Serve browser traffic over HTTPS with `api-url` matching the public origin.
Native HTTPS is enabled by default; see [configuration](configuration.md) for
certificates and proxy deployment.

Protect the board directory and secret file using filesystem permissions.
Documents and proof output are rendered as data. Attachments download as files;
they are not executed by ordos-board.

Webhook configuration and testing require administrative permissions. Test
sends a real request. Service-authenticated endpoints must match their audience;
redirects are rejected. Delivery errors do not roll back the triggering change.

Exchange a service account assertion for an access token before calling `/mcp`.
The board checks the token on every request. Each tool requires the same
permission as its HTTP route. MCP does not accept browser sessions.
See [API](api.md#mcp) for the transport and token exchange.
