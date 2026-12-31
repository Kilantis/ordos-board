# Intent and proof documents

ordos-board and [ordos](https://github.com/Kilantis/ordos) share the proof
format and intent sections. Unlike an ordos intent file, a Board creation
request omits the intent ID. The schemas below describe the JSON accepted
by the Board. Convert YAML to JSON before posting.

## Intent

[Schema](intent.schema.json) · [YAML example](intent.example.yaml) · [JSON example](intent.example.json)

Send the document to `POST /api/v1/intents`. Omit `id`; the server generates
it from `idPrefix` and a counter. Replace the document with
`PUT /api/v1/intents/{id}`, or edit part of it with
`PATCH /api/v1/intents/{id}`; both accept the `etag` of the last read in `If-Match`,
to refuse a document edited since (see the [API reference](../api.md)). A title is
enough to begin an item on the roadmap. Add sections as the intent develops; no architecture, UX or
testing section is mandatory. Each section has a reader-facing `title` and an
optional semantic `type`, with optional `body`, `items`, `open` and
structured `data`.

Use `type: criteria` for acceptance criteria regardless of the displayed language.
Use `open: true` for an unresolved question. Custom types and structured data are
preserved and displayed. State, priority and dependencies have their own APIs;
editing the document does not change them.

## Proof

[Schema](proof.schema.json) · [YAML example](proof.example.yaml) · [JSON example](proof.example.json)

Send `id` (the intent identifier, which must match the intent addressed in
the path), `title`, optional `summary`, and `sections` to
`PUT /api/v1/intents/{id}/proof`. The server keeps its JSON unchanged,
including extension data. Each intent has one current proof. Replacing it emits a new notification. Previous notifications
and their reading markers remain. No commit or environment is required.

Sections appear in document order and need not follow a fixed template:

- `text`: title and body, with optional structured data.
- `scenarios`: a `surface` and ordered `scenarios`. Surface means **entry channel**:
  an API scenario remains there when later steps inspect SQL or use the UI.
  There are no copies or cross-references under its later surfaces.
- `changes`: `data` lists changes with `kind`, `name`, `change` and relevant
  `before`/`after` values. This includes tables, columns, constraints, indexes,
  API models, command options or other changed contracts.
- Other types: their recorded structure is displayed without discarding fields.

A scenario has a unique `id`, `title`, `status`, and chronological `steps`.
An optional `test` identifies its maintained test; `criteria` can name the outcomes
it supports. A scenario need not be newly added to be recorded again.

Statuses are `passed`, `failed`, `interrupted` and `skipped`. A recorded HTTP error
or nonzero command exit may be expected and pass its check. The server summarizes
explicit scenario results: failed first, then interrupted, then incomplete for
skipped or absent scenarios, otherwise passed. A passed scenario cannot contain
a failed, interrupted or skipped step. This is an interpretation of the recorder's
observations, not an independent verification by the tracker.

Each step has a `type`, `title`, optional `status` and a `data` object.
An interrupted or failed operation may lack a response or exit code; the record
keeps its available observations without inventing those results:

| Type | Recorded data |
| --- | --- |
| `api` | Request method, actual URL, query, path parameters, useful headers, body and model; response status, headers, body and model |
| `cli` | Command, optional stdin, stdout and stderr, exit status |
| `sql` | Query, parameters, column names and typed rows; null stays null |
| `ui` | Page URL, action, observed result, optional screenshot and video references |
| `file` | Path and content |
| Other | Structured data, displayed generically |

Models describe the actual request/response media type and status, not just an
operation's generic success model. Preserve full model structure, including unions
and arrays. Do not include secret header values or credentials in recordings.

## Media

Upload screenshots and videos through `POST /api/v1/objects`. Reference the returned
ID as `/api/v1/objects/{id}` in `screenshot` or `video`. The viewer requests
`preview=true`; authentication and `objects.get` permission apply. PNG, JPEG,
GIF, WebP, MP4 and WebM can display inline. Other types remain attachments.
External media references are shown as text without loading third-party resources.
Media bytes do not belong inside the proof's JSON; the runtime upload limit applies
to each uploaded file. Videos stream through the existing content endpoint; range
seeking is not implemented by that endpoint.

Prepare recordings with a readable URL bar, pointer and click indicators when
these help explain the interaction. ordos-board plays the supplied recording; it does
not generate or modify it. Missing or deleted attachments cannot be recovered
from the proof document.

## Maintenance

ordos ships copies of these schemas and examples. Update both repositories when
changing the format. ordos-board's round-trip test sends the examples to its real
API; interface tests exercise the mixed scenario and extension rendering.
