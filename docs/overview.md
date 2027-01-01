# Overview

ordos-board is a tracker for one project. People and automated clients write
intents, move them through a configurable process, discuss them, and file
proofs that the work was done. A single Go process serves the web interface,
the HTTP API and an MCP endpoint, and keeps its data in SQLite and a disk or S3
object store.

ordos-board works on its own. It also works with
[ordos](https://github.com/Kilantis/ordos), a workflow engine that runs jobs in
containers: the board sends webhooks to ordos, and ordos reports its runs back
through the board's API. See [Connect ordos](ordos.md).

## Concepts

```mermaid
flowchart LR
    process["Process<br/>(ordered states)"]
    intent["Intent"]
    comment["Comments"]
    proof["Proof"]
    run["Runs"]
    topic["Topic"]
    event["Notifications"]
    webhook["Webhooks"]
    ordos["ordos or another receiver"]

    process -- "state of" --> intent
    intent --- comment
    intent --- proof
    run -- "reported for" --> intent
    topic --- comment
    intent -- "changes record" --> event
    topic -- "changes record" --> event
    event -- "trigger" --> webhook
    webhook --> ordos
    ordos -- "POST/PUT /runs" --> run
```

| Term | Meaning |
| --- | --- |
| Intent | A requested outcome: a document with sections and acceptance criteria, a state, dependencies on other intents, and a conversation. Its identifier combines a prefix and a counter, such as `ORD-42`. |
| Roadmap | All intents in priority order. Positions count from zero across the whole project, closed intents included. |
| Board | The same intents arranged in columns by state. |
| Process | The ordered list of states an intent moves through. |
| State | A stable key with an editable display name and an optional note. A state marked `outside` is valid but not part of the ordinary sequence; screens list it separately. New intents default to the first state in the sequence. |
| Closed | A flag on the intent, independent of its state. A closed intent keeps its state but rejects document edits, dependency edits and transitions. |
| Topic | A conversation not tied to an intent. The interface lists topics under **Brainstorming** and calls each one a brainstorm; a topic starts with its first message. The reserved `roadmap` topic holds roadmap discussion. |
| Comment | A message in an intent's or a topic's conversation, with optional attachments. A comment on an intent can name the proof it discusses. |
| Proof | The one structured verification report currently filed for an intent: scenarios, steps and recorded observations. A new filing replaces it. See [document formats](formats/README.md). |
| Run | The latest report of an execution that ordos ran for an intent: workflow, progress, steps, branch and merge request. The board stores and displays it; ordos owns the execution. |
| Notification | A recorded event, such as a new comment or a state change, with a read marker per account. Events are recorded whether or not a webhook uses them. |
| Webhook | An outgoing HTTP request sent when an event occurs or an intent enters a given state. Saving one sends nothing; **Test** sends a real request. |
| Delivery | A queued webhook request and the outcome of its attempts. The board retries transient failures automatically. You can retry terminal failures manually. |
| Account and role | A user or service account receives roles through bindings. Builtin roles are `reader`, `editor`, `admin` and `integration`; custom roles combine permissions. Grants apply to the whole project. |
| Service account | A non-human identity that signs in with a registered Ed25519 key. ordos and other tools use one. |
| Federation | A trusted external token issuer, such as GitHub Actions or an ordos server. Its callers are identified by claims mapped from their tokens, without local accounts. The board can also sign its own tokens for webhooks (outgoing federation). |

State keys are references; names are presentation. Renaming a state changes
what people read and nothing else. A run's steps are ordos's execution steps,
not process states.

## Where to go next

- [Quickstart](quickstart.md): build and start a local board.
- [Process](process.md): configure states and closed intents.
- [Connect ordos](ordos.md): service accounts, webhooks and run reports.
- [Production](production.md): run a board for a team.
- [API](api.md) and [Security](security.md): reference.
