# Security and access

## People

Passwords use bcrypt. `POST /auth/login` issues a 12-hour session in a
`__Host-ordos-board-session` cookie: Secure, HttpOnly, SameSite=Strict, path `/`.
`GET /auth/me` reads it back, `POST /auth/renew` extends it, `POST
/auth/logout` ends it. The server stores credential hashes. Browser writes
require the configured Origin and `X-CSRF-Token` returned with the session.

Browser sign-in through [OpenID Connect](configuration.md#openid-connect) uses
the authorization code flow with PKCE. The board binds each request to a
five-minute browser transaction and verifies state, issuer, signature, audience,
expiry and nonce. Only a mapped subject with an enabled local user can open a
session. The board uses its own roles and groups and creates no account on
sign-in. Local passwords remain available through the API and CLI. After OIDC
sign-in, browser logout revokes the board session and visits the provider's
advertised `end_session_endpoint` when available. The board sends its client ID
and registered return URI without retaining ID tokens. Confirm logout at the
provider to end SSO. A host-only cookie requests `prompt=login` on the next
attempt even if the confirmation was interrupted. Other applications keep their
local sessions.

Removing a mapping stops future sign-ins. Revoke existing sessions
separately when withdrawing access.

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

`ordos-board login <url>` signs the CLI itself in as a remote HTTPS client — a
person's account and password, or `--credentials FILE` for a service
account's downloaded key — and stores the resulting credential locally for
`ordos-board user|service-account|role|permission|federation|iam-binding ...` to use
against that server. `ordos-board logout` removes the local credential and
attempts to revoke a browser session on the server. It still removes the local
credential if the server cannot be reached. Service tokens are not revoked by
logout; they expire after five minutes, or when their key is revoked.
`logout --local` skips the server request. Starting the server
(`ordos-board` with no command), `check` and `recover-admin` act on the local
configuration and storage instead.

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
takes an explicit `mode`: `register` stores a caller-supplied `publicKey`;
`generate` has the API generate a key pair and return the private key once,
to the administrator's browser for download, or to a local file with
`ordos-board service-account key generate ID KEY --output FILE`. Either way, that
file is `ordos-board login --credentials FILE`'s input for signing in as the
service account. A lost private key cannot be recovered. Outgoing webhook
private keys are encrypted in SQLite with the installation
`data-directory/.encryption-key`, stored outside the database with owner-only access. Back up both.
`POST /signingKey:rotate` generates a replacement outgoing key and activates
it in one call; no restart is needed.

`GET /iam/serviceAccounts/{id}/jwks.json` is public and republishes the same
registered keys as a standard `{"keys":[...]}` JWK Set (`kty: OKP`, `crv:
Ed25519`, cached 60 seconds) — for a third party that wants to verify a
signature made with `{APIURL}/api/v1/iam/serviceAccounts/{id}/jwks.json` as
the key source, without needing its own copy of the PEM. `GET .../keys` returns
the same keys as PEM.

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

`subject set` is the identity template: what tells two callers of this
federation apart. It becomes the caller's id, `fed:<federation>:subject:<identity>`,
and `subject` is reserved for it — no mapped attribute may be named that, so
a mapping can never shadow an identity. `attribute add` renders the other
values a binding can require. A federation with a privately hosted issuer
trusts an extra `--ca-bundle FILE` of PEM CA certificates — TLS verification
itself is never optional or disableable.

A grant is an IAM binding whose principal is
`fed:<federation-id>:<attribute>:<value>`, read by cutting its first three
colons; the value is the literal remainder, so a slash, a colon or an `@`
needs no escaping. Federation ids and attribute names are lowercase letters,
digits and hyphens:

```
ordos-board iam-binding create fed:github-actions:repo:org/name --role reader
ordos-board iam-binding create fed:github-actions:subject:org/name:refs/heads/main --role editor
```

Exactly one attribute scopes each binding, and it is required: there is no
federation-wide grant. Requiring `subject` targets one exact caller; requiring
a mapped attribute targets everyone it renders the same value for. One caller
can match several bindings at once, and its effective roles are the union of
everything it matches. No match at all is a plain refusal — nothing is
auto-provisioned. Concatenating claims without a separator they cannot contain
can make two identities render one value (`{{a}}{{b}}` matches `x`+`yz` and
`xy`+`z` alike); choosing the format is the operator's.

`ordos-board federation disable <id>` stops authenticating its
tokens on the very next request; deleting a federation cascades its grants.
Changing a federation also requires permission to grant its existing roles.
The discovery document and JWKS are fetched bounded (5s, 64KB, no redirects,
system roots plus the configured `--ca-bundle`) and cached up to 10 minutes,
refreshing early — coalesced, rate-limited — only when a token's `kid` is not
yet in the cached set. A presented token is bounded before it is read at all:
at most 64KB of credential and 16KB of claims, so an oversized one is refused
without the issuer being contacted. A caller that matches only grants conferring
no role is refused like one that matches nothing.

## Permissions

Grants are project-wide. There are no per-intent access lists. Each API
operation declares its permission; nested-resource ownership and
composite-view checks happen in handlers.

| Role | Access |
| --- | --- |
| `reader` | Read work, process, the filed proof, notifications, discussions and roles |
| `editor` | Reader plus document edits (including dependencies), lifecycle and order changes, discussions, uploads and readable settings |
| `admin` | Configuration and accounts, excluding comment update/delete |
| `integration` | Publish and update intents; close them (not reopen); maintain roadmap order; file proofs; report runs; read process, notifications and files; read, create, update and delete comments |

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
`allowMissing=true` to create a missing role; otherwise it returns 404.
`GET /iam/roles` requires `iam.roles.list` and returns each role's `name` and
`builtin` flag. `GET /iam/roles/{name}` requires `iam.roles.get` and includes
the role's permissions. Readers, editors and administrators have both permissions.
Integrations have neither. Any authenticated caller can read the permission
catalog with `GET /iam/permissions`.

Custom roles cannot use builtin names. Callers can grant only permissions they
already have, including when editing a role. Permissions are resolved on every
authenticated request, so assignment and role changes take effect on the next
request. The API contract names the permission each operation requires
(`x-ordos-board-permission`); the interface shows only the pages and actions
whose operations the caller may call. `DELETE /iam/roles/{name}` rejects builtin
roles and returns 409 if the role is still assigned.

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

MCP at `/mcp` uses these same service-account JWTs and checks them on every
request. Each tool keeps its HTTP route permission; browser sessions cannot
authenticate MCP. See [API](api.md#mcp) for the transport and token exchange.
