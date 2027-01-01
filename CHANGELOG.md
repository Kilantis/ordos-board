# Changelog

Notable changes to this project are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

No version has been released yet.

### Added

- The interface uses the API contract to show the pages and actions available
  to the signed-in user. Opening a restricted page directly shows an access
  denied message.
- The contract names the permission of the read-marker routes
  (`POST .../notifications:markRead`, `POST /topics/{topic}/comments:markRead`).
- Intents, roles and webhooks have an `etag`. `PUT` and `PATCH` of an intent,
  and `PUT` and `DELETE` of a role or a webhook, accept it in `If-Match` and
  return 412 if the resource has changed since you read it. Omitting the
  header skips the version check.

### Changed

- Attachments and proofs require an S3-compatible bucket. `store.s3` is now
  required in `config.yaml`; the local `store.disk` and its default no longer
  exist. Files kept on disk are not copied to a bucket. The Docker example
  includes an S3 server, and the Helm chart requires `store.endpoint` and
  `store.bucket`.
- Building requires Go 1.27.5 and Node.js 26.
- `GET /iam/roles` now requires `iam.roles.list` and returns only `name` and
  `builtin` for each role. To read permissions, use `GET /iam/roles/{name}`
  with `iam.roles.get`. Readers, editors and administrators have both
  permissions. Integrations have neither.
- The builtin `integration` role can upload files (`objects.create`), such as the
  screenshots of a proof.
- On upgrade, custom roles with `iam.bindings.update` gain `iam.roles.list`.
  Those with `iam.roles.update` or `iam.roles.delete` gain both read permissions.
  Grant other custom roles the read permissions they need.
- Review custom roles before upgrading. A role that could only revoke a
  principal's assignments can now grant roles and replace all assignments
  with `iam.bindings.update`, subject to the caller's grant limits. A role
  with `objects.metadata.get` can now read file contents with `objects.get`.
- Operations on the same data share one permission, and a GET on a collection
  uses `list`. Custom roles holding a merged or renamed permission hold the
  permission that now covers its routes:
  - `objects.metadata.get` becomes `objects.get`.
  - `iam.serviceAccounts.keys.list` and `iam.serviceAccounts.keys.get` become
    `iam.serviceAccounts.get`.
  - `iam.bindings.principals.get` and `iam.bindings.roles.get` become
    `iam.bindings.get`; `iam.bindings.principals.update/delete`,
    `iam.bindings.roles.update/delete` and `iam.bindings.replaceAll` become
    `iam.bindings.update`.
  - `intents.comments.get` and `topics.comments.get` become
    `intents.comments.list` and `topics.comments.list`.
- Searching the messages of topics and reading their `preview` require
  `topics.comments.list`.
