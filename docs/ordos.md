# Connect ordos

[ordos](https://github.com/Kilantis/ordos) runs workflows in containers.
ordos-board and ordos talk through their public APIs in two directions:

- The board sends webhooks to ordos when an intent reaches a state or another
  event occurs.
- ordos calls the board's API as a service account: it reports runs, files
  proofs and comments, and reads intents.

Any other tool can integrate the same way.

## 1. Create a service account for ordos

Give ordos its own service account with the `integration` role. In the
interface, use **IAM → Service accounts** and **IAM → Role assignments**. With
the CLI, sign in as an administrator first:

```sh
ordos-board login https://board.example.net --account admin
ordos-board service-account create ordos --name ordos
ordos-board service-account key generate ordos main --output ordos-board-key.json
ordos-board iam-binding create sa:ordos --role integration
```

`key generate` writes a credentials file with the account, the key ID and the
private key. The board keeps only the public key; a lost file cannot be
recovered, only replaced with a new key. Store the file in ordos as its
credential for the board. To keep the private key elsewhere, register an
existing Ed25519 public key with `ordos-board service-account key add` instead.

When the board uses its generated certificate, the CLI and ordos must trust
`data/tls/ca.pem`, also served at `GET /api/v1/ca`. For the CLI, set
`SSL_CERT_FILE` to that file on Linux.

ordos authenticates by signing a short assertion with the key and exchanging it
at `POST /api/v1/auth/token` for a five-minute bearer token. See
[service accounts](security.md#service-accounts) for the assertion's claims.

The `integration` role can create and update intents, transition, close and
reorder them, file proofs with their screenshots, report runs, and read and write
comments. It cannot reopen intents or change configuration. See
[permissions](security.md#permissions).

ordos can also authenticate as a federated identity instead of a service
account; see [incoming federation](security.md#incoming-federation).

## 2. Set the ordos address

Under **Configuration → Settings**, set the ordos address: the origin of the
ordos server, such as `https://ordos.example.net`. It is stored as
`connections.ordosAddress` and exposed as `ordosAddress` on `/api/v1/settings`.
The interface uses it as the default endpoint and audience of new webhooks.

## 3. Send webhooks to ordos

Under **Process → Webhooks**, add a webhook for each event that should start
work in ordos. A typical one triggers on a process state, such as `coding`, and
posts the intent's identifier to an ordos endpoint:

| Field | Example |
| --- | --- |
| Trigger | `coding` (a state key) or an event such as `intent.comment` |
| Method | `POST` |
| Endpoint | The full URL of the receiving endpoint in ordos |
| Body | `{"intent": "{{intent.id}}"}` |
| Authentication | `service` or `federation` |
| Audience | The ordos origin; the endpoint must be under it |

The receiving endpoint and the body it expects are defined in ordos; see its
documentation. Every delivery carries an `Idempotency-Key` header that ordos
can use to ignore repeated deliveries.

Two authentication modes identify the board to ordos:

- `service`: the board signs an assertion with its outgoing key, exchanges it at
  `{audience}/api/v1/auth/token` and sends the token it receives. In ordos,
  create a service account for the board and register the board's public key.
  **Configuration → Signing key** and `GET /api/v1/signingKey` show the key and
  the account name it signs as (`ordos-board` by default).
- `federation`: the board sends a token it signs itself, and ordos verifies it
  against the keys the board publishes at `/.well-known/jwks.json`. In ordos,
  register the board as a federation whose issuer is the board's `api-url`. The
  audience and `api-url` must both be HTTPS origins. See
  [outgoing federation](security.md#outgoing-federation).

Saving a webhook sends nothing. **Test** sends a real request and displays the
result immediately. Test requests do not appear in **Process → Deliveries**,
which tracks automatic deliveries. See [webhooks](configuration.md#webhooks)
for retry rules.

## 4. How ordos reports runs

When ordos starts a run for an intent, it calls `POST /api/v1/runs` with the
run's identifier, the intent, the workflow, a link to the run and its steps. As
the run progresses, it calls `PUT /api/v1/runs/{run}` with the full current
report. The board shows the latest report on the intent and under **Runs**.

When a report names a merge request that is not a draft, the board records
`run.mergeRequest.ready`. The intent is then flagged as pending for its
readers, and a webhook can trigger on the event.

Jobs in ordos can also file a proof with `PUT /api/v1/intents/{intent}/proof`
and comments on the intent. See [Runs](api.md#runs) for the request bodies and
[document formats](formats/README.md) for proofs.
