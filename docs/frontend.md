# Frontend

The UI uses the same API as integrations. `src/api/http.ts` owns transport,
credentials and pagination; the other adapters map responses into screen
models. Shared screen types live in `src/api/models.ts`; HTTP response types
stay beside their adapters. `ApiResult<T>` is the result wrapper used by the
page adapters. Configuration and topic adapters reject with structured errors
handled by their callers.

## Source map

| Path under `ui/` | Responsibility |
| --- | --- |
| `src/api/` | HTTP transport, adapters and response models |
| `src/process.ts` | State display and transition choices |
| `src/shell/` | Navigation, layout, theme and shared queries |
| `src/parts/` | Shared components |
| `src/pages/` | Screens, styles and screen tests |
| `src/testing/` | HTTP fixtures, including recorded proof examples |
| `styles/` | Theme and shared styles |

## Navigation and layout

Use shared `PageFrame`, `PageTabs`, `FilterBar`, `StatusSelect` and
`PresentationSwitch`. Filters and tabs belong in the content area. Page actions
align above the central column; editing helpers stay beside the editor.

Intent and Proof are tabs sharing `DiscussionPanel` and `Conversation`. On wide
screens the discussion collapses to a narrow rail; on small screens its control
moves to the top bar. Breadcrumbs follow the entry route. Preserve drafts and
attachments when panels collapse.

Roadmap uses presence indicators for unread comments and proofs, global search,
state and unread filters, an order selector and pagination. Kanban columns come
from configured state keys and can be selected. Brainstorming starts with the
first message rather than a separate title form. The roadmap discussion uses
the reserved topic ID `roadmap`.

List view and Board view link the two intent presentations, carrying their
shared search and unread filters. Add intent is available in both. Intent Edit
supports summary points, document sections and items, open questions and facts;
unknown fields returned by the API are preserved on save. The UI does not edit
published proofs; a producer can replace an intent’s current proof through the
API.

## Data and refresh

React Query refreshes active queries every ten seconds and on window focus.
Interval refresh pauses while the browser tab is hidden. Refresh must preserve
drafts, unsaved settings and folded document sections. Reading is explicit;
opening a page does not acknowledge it. Marking intent notifications as read
requires `intents.notifications.list`; marking topic comments as read requires
`topics.comments.list`. Proof and intent comments use the same thread,
with a proof ID on comments written from a proof.

Project data and reading markers live on the server. Browser storage holds
local preferences and drafts. The interface hides the pages and actions whose
API operations the caller may not call, as described in
[Development](development.md#permissions-in-the-interface); the server
authorizes every request regardless. The state-update permission exposes every
configured state, referenced by stable key rather than its display name.

Runtime settings and workflow edits submit the configuration version they read.
State transitions submit the observed state, so a concurrent transition is
rejected. A federation edit starts from the version read with its ETag; saving
after another change to that federation is refused, and the editor says so.
Intent edits, webhook edits and webhook deletions also send the ETag of the
version the user opened; a conflict leaves the draft in the editor. Dependency
changes read the current set before replacing it in a second request, so
simultaneous changes can overwrite each other.

Comment drafts, new brainstorms and breadcrumb history are stored per account
in the current tab. Leaving unsaved settings requires confirmation. Webhooks
open from a searchable list; Reset YAML restores the last valid webhook without
discarding other settings edits. IAM separates users, service accounts, role
assignments and built-in roles. Collapsed navigation shows one icon per section;
each opens its page links, with Escape returning focus to that icon. Account
changes apply immediately. The role and permission catalogs are read from the
server. The browser asks the server to test a webhook; it never signs outgoing
assertions itself.

Tests use mocked HTTP with the real router, adapters and cache. Run the
frontend checks in [Development](development.md). Use explicit error responses
for rejected operations instead of implementing backend rules in the fake. A
passing UI test does not validate server persistence, authentication or webhook
delivery. Composite API views have explicit size limits described in
[API](api.md#pagination-and-limits).

Roadmap, Brainstorming, Activity and Runs request one cursor page at a time.
The shared pagination hook remembers visited cursors for Previous / Next; the
number shown counts visited pages and is never sent to the server. Filters,
sort and page size reset this history. Refresh reads only the displayed page.

Each visible Kanban column requests its own page, filtered by state. Hidden
columns make no requests. Brainstorm lists contain previews; only the selected
conversation loads messages. Opening an execution reads its intent directly,
independently of the list page.

Users, service accounts, federations and assignments request one page using the
API’s `after` continuation. Session and key lists, and account selectors,
follow `after` to load their complete collections. Project screens use `cursor`
instead.

## Documents

Intents use titled sections with optional prose, lists and structured data.
Proof sections follow their recorded order. Scenarios are grouped by entry
channel, while their individual steps may use API, CLI, SQL, UI or extension
types. Request/response models and bodies are displayed together; SQL rows
retain their values. Contract changes show before and after. Images and videos
use authenticated file previews. See [formats](formats/README.md) for the
producer contract.
