# Process

The process is the ordered list of states an intent moves through. Each board
has one process. Edit it in the interface under **Process → Editor**, or with
`GET` and `PUT /api/v1/process`. Editing requires `process.update`, granted by
the built-in `admin` role or a custom role containing that permission.

## States

Each state has:

| Field | Meaning |
| --- | --- |
| `key` | Stable identifier: 1 to 64 lowercase letters, digits or dashes, not starting or ending with a dash. Intents and webhooks reference it. |
| `name` | Display name, 1 to 120 bytes, unique. Rename freely; the key stays. |
| `note` | Optional explanation shown with the process, up to 500 bytes. |
| `outside` | `true` for a state that is not part of the ordinary sequence, such as one where work is parked. Required in requests. |

The process must include at least one state with `outside: false`. By default,
new intents start in the first such state. You can choose a different initial
`state` in `POST /intents`. Move an open intent to any configured state with
`POST /intents/{intent}:transition`.

A new board starts with this process, meant to be edited:

| Key | Name | Outside |
| --- | --- | --- |
| `written` | written | no |
| `coding` | being coded | no |
| `review` | waiting for review | no |
| `released` | released | no |
| `parked` | parked | yes |

## Replacing the process

`PUT /process` replaces all states at once. Send the `version` from your last
read; a save built on an older version returns 409. The process shares this
version with the settings and webhooks, so a concurrent edit to any of them
causes the conflict.

Removing a state requires a `reassign` entry that maps its key to a state in the
new definition. Intents in the removed state, open or closed, move there in the
same transaction, and each move records `intent.state.changed`. A removed state
without a valid mapping returns 400.

```json
{
  "version": 3,
  "states": [
    {"key": "written", "name": "Written", "outside": false},
    {"key": "building", "name": "Building", "outside": false},
    {"key": "done", "name": "Done", "outside": false},
    {"key": "parked", "name": "Parked", "outside": true}
  ],
  "reassign": {"coding": "building", "review": "building", "released": "done"}
}
```

A state that a webhook uses as its trigger cannot be removed: change or delete
the webhook first.

## Intent identifiers

`idPrefix` in `/settings` (**Configuration → Settings**) and an incrementing
counter form intent identifiers: prefix `ORD` gives `ORD-1`, `ORD-2`, and so on.
The prefix is empty or up to 20 letters, digits or dashes; an empty prefix uses
`I`. Changing it affects only new intents. Clients cannot choose an identifier.

## Closed intents

Closing is separate from the process. `POST /intents/{intent}:close` sets the
intent's `closed` flag and `:open` clears it. Neither takes a body, both keep
the current state, and repeating either changes nothing. New intents start open.

A closed intent rejects document edits, dependency edits and transitions, even
from administrators. Comments, proofs, run reports and priority ordering still
work. Editors, administrators and the `integration` role can close an intent;
only editors and administrators hold `intents.open` to reopen it.

Use a state for where work is in the process, and `closed` for whether the
intent is still being worked on. Filter on either with `GET /intents?state=...`
or `?closed=true`.

## States as webhook triggers

A webhook's `trigger` is either an event name or a state key. With a state
key, the webhook fires each time an intent moves into that state, by a
transition or by reassignment. Creating an intent in its first state does not
fire it; use `intent.created` for that. The body template can use
`{{intent.id}}`.

This is how a state starts automation: for example, a webhook on `coding` can
ask ordos to run a workflow for the intent. See [Connect ordos](ordos.md) and
[webhooks](configuration.md#webhooks).
