/** In-memory fetch fake for UI interactions. Inject server refusals with respondOnce;
 * product validation is tested against the Go API. */
import {
  about,
  account,
  ago,
  declared,
  files,
  findIntent,
  intentRecords,
  openQuestion,
  order as roadmapOrder,
  runProgress,
  steps,
  unwritten,
  restore,
  updatedAt,
  verdict,
  type DemoIntent,
  type TestMessage,
} from "./board";
import { setCSRFToken } from "../api/http";

/** Permissions returned by the default test session. Use allows() to narrow them. */
const everyPermission = [
  "intents.list",
  "intents.get",
  "intents.create",
  "intents.update",
  "intents.close",
  "intents.open",
  "intents.transition",
  "intents.reorder",
  "intents.dependencies.list",
  "intents.notifications.list",
  "notifications.list",
  "runs.list",
  "runs.get",
  "runs.create",
  "runs.update",
  "intents.proof.get",
  "intents.proof.update",
  "process.get",
  "process.update",
  "intents.comments.list",
  "intents.comments.create",
  "intents.comments.update",
  "intents.comments.delete",
  "topics.comments.list",
  "topics.comments.create",
  "topics.comments.update",
  "topics.comments.delete",
  "topics.list",
  "topics.get",
  "topics.create",
  "topics.update",
  "topics.delete",
  "objects.list",
  "objects.get",
  "objects.create",
  "objects.delete",
  "webhooks.list",
  "webhooks.get",
  "webhooks.create",
  "webhooks.update",
  "webhooks.delete",
  "webhooks.test",
  "webhooks.deliveries.list",
  "webhooks.deliveries.retry",
  "settings.get",
  "settings.update",
  "signingKey.get",
  "signingKey.rotate",
  "iam.users.list",
  "iam.users.get",
  "iam.users.create",
  "iam.users.update",
  "iam.users.resetPassword",
  "iam.users.delete",
  "iam.users.sessions.list",
  "iam.users.sessions.revoke",
  "iam.serviceAccounts.list",
  "iam.serviceAccounts.get",
  "iam.serviceAccounts.create",
  "iam.serviceAccounts.update",
  "iam.serviceAccounts.delete",
  "iam.serviceAccounts.keys.create",
  "iam.serviceAccounts.keys.delete",
  "iam.roles.list",
  "iam.roles.get",
  "iam.roles.update",
  "iam.roles.delete",
  "federations.list",
  "federations.get",
  "federations.create",
  "federations.update",
  "federations.delete",
  "iam.bindings.list",
  "iam.bindings.get",
  "iam.bindings.update",
];

/** The builtin role catalog, mirroring ordos-board's four fixed roles closely
 * enough for UI testing; exact grants are a Go-level concern. */
const builtinRolePermissions: Record<string, string[]> = {
  reader: everyPermission.filter(
    (one) => one.endsWith(".list") || one.endsWith(".get"),
  ),
  editor: everyPermission.filter(
    (one) =>
      one.endsWith(".list") ||
      one.endsWith(".get") ||
      one.startsWith("topics.") ||
      one.startsWith("intents.comments.") ||
      one.startsWith("topics.comments.") ||
      one.startsWith("objects.") ||
      one === "intents.transition" ||
      one === "intents.reorder" ||
      one === "settings.get",
  ),
  admin: everyPermission,
  integration: everyPermission.filter(
    (one) =>
      one.startsWith("intents.") ||
      one.startsWith("runs.") ||
      one.startsWith("proofs.") ||
      one.startsWith("intents.comments.") ||
      one.startsWith("topics.comments.") ||
      one.startsWith("topics.") ||
      one === "process.get" ||
      one === "objects.get",
  ),
};

/** allows narrows what this board says the reader may do. */
export function allows(...permissions: string[]): void {
  testBoard().permissions = permissions;
}

/** key names a state the way the board stores it: stable, and not a label. */
function key(name: string): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
}

/** A process state inside or outside the main sequence. */
interface ServedState {
  key: string;
  name: string;
  note: string;
  outside: boolean;
}

/** The board's own state, which a test changes by using the interface. */
interface Board {
  /** Intents closed by the reader, independent of their workflow state. */
  closedIntents: Record<string, boolean>;
  states: ServedState[];
  calls: Record<string, unknown>[];
  ordosAddress: string;
  /** The origin this board's own API is reachable on, used to build public
   * URLs such as a service account's JWKS. */
  apiURL: string;
  version: number;
  uploadLimit: number;
  idPrefix: string;
  /** The board's own outgoing credential for federated webhook calls. */
  signingKey: { account: string; keyId: string; publicKey: string };
  /** Deliveries a test seeds directly through the board, rather than through
   * `respondOnce`. Empty by default: most tests inject a delivery page. */
  deliveries: Record<string, unknown>[];
  /** How far the reader has read each conversation. */
  readThrough: Record<string, string>;
  /** Which recording the reader has read, by its version. */
  readProof: Record<string, string>;
  /** The intents nobody has written, and the states they are parked in. */
  ideaStates: Record<string, string>;
  ideaComments: Record<string, TestMessage[]>;
  topics: {
    id: string;
    title: string;
    archived: boolean;
    updated: string;
    messages: TestMessage[];
  }[];
  order: string[];
  /** The files somebody attached. */
  files: { id: string; name: string; bytes: number }[];
  /** What this board says the reader may do. */
  permissions: string[];
  /** Fixed expiration, as returned by the real API. */
  sessionExpires: string;
  /** How many times it was asked to renew one. */
  renewals: number;
  /** The credentials the users who sign in are holding. */
  sessions: { id: string; account: string; created: string; expires: string }[];
  /** The users who sign in. */
  users: {
    id: string;
    name: string;
    kind: "user";
    roles: string[];
    enabled: boolean;
  }[];
  /** The programs that call this board, and the keys they sign with. */
  services: {
    id: string;
    name?: string;
    roles: string[];
    enabled?: boolean;
    keys: { id: string; publicKey: string; created: string }[];
  }[];
  /** Custom roles this board has defined, beyond the four builtin ones. */
  customRoles: { name: string; permissions: string[] }[];
  /** Trusted external token issuers. */
  federations: {
    id: string;
    name: string;
    issuer: string;
    discoveryURL: string;
    audiences: string[];
    caBundle: string;
    attributes: { name: string; value: string }[];
    subject: { value: string };
    enabled: boolean;
    created: string;
    updated: string;
  }[];
  /** Roles granted to federated callers, by one attribute criterion. */
  grants: {
    federationID: string;
    attribute: string;
    value: string;
    roles: string[];
    created: string;
  }[];
}

let board: Board | undefined;
let nextResponse:
  { method: string; path: string; status: number; body: unknown } | undefined;

/** Supply a server response for one UI interaction, without reproducing the server rule. */
export function respondOnce(
  method: string,
  path: string,
  status: number,
  body: unknown,
): void {
  nextResponse = { method, path, status, body };
}

/** running reports whether a test has already started a board. */
export function running(): boolean {
  return board !== undefined;
}

/** stop forgets the board, so the next test starts from the records again. */
export function stop(): void {
  board = undefined;
  nextResponse = undefined;
}

/** Reset the fixtures and install the fetch fake. Call before opened() to prepare test data. */
export function start(): void {
  nextResponse = undefined;
  restore();
  for (const intent of intentRecords) intent.state = key(intent.state);
  board = {
    closedIntents: {},
    states: [...declared.stages, ...declared.exceptionStates].map((one) => ({
      key: key(one.state),
      name: one.state,
      note: one.note,
      outside: declared.exceptionStates.includes(one),
    })),
    calls: [
      {
        id: "refine",
        name: "Refine an intent",
        trigger: "intent.comment",
        method: "POST",
        endpoint: "http://127.0.0.1:8080/api/v1/runs",
        authentication: "none",
        body: '{"workflow":"intent","intent":"{{intent.id}}"}',
        enabled: true,
      },
      {
        id: "code",
        name: "Start implementation",
        trigger: key("ready to code"),
        method: "POST",
        endpoint: "http://127.0.0.1:8080/api/v1/runs",
        authentication: "none",
        body: '{"workflow":"code","intent":"{{intent.id}}"}',
        enabled: true,
      },
      {
        id: "discuss",
        name: "Reply to a topic",
        trigger: "topic.message",
        method: "POST",
        endpoint: "http://127.0.0.1:8080/api/v1/runs",
        authentication: "none",
        body: '{"workflow":"discussion","topic":"{{topic.id}}","message":"{{message}}"}',
        enabled: true,
      },
    ],
    ordosAddress: "http://127.0.0.1:8080",
    apiURL: "https://ordos-board.example",
    version: 0,
    uploadLimit: 8388608,
    idPrefix: "ORD",
    signingKey: {
      account: "ordos-board",
      keyId: "outgoing-1",
      publicKey: "-----BEGIN PUBLIC KEY-----\nfake\n-----END PUBLIC KEY-----\n",
    },
    deliveries: [],
    readThrough: {},
    readProof: {},
    ideaStates: {},
    ideaComments: {},
    topics: [
      {
        id: "project-direction",
        title: "What should ordos-board help us decide?",
        archived: false,
        updated: ago(3600),
        messages: [
          {
            who: "you",
            at: ago(3600),
            text: "I want a place to explore ideas with the AI before they become work on the roadmap.",
          },
          {
            who: "ordos",
            at: ago(3500),
            text: "We could keep each idea in its own topic, with the conversation alongside it. What would help you decide that an idea is ready to become an intent?",
          },
        ],
      },
      {
        id: "review-experience",
        title: "Make reviewing work easier",
        archived: false,
        updated: ago(7200),
        messages: [
          {
            who: "you",
            at: ago(7200),
            text: "When I return to the project, I want to understand what needs my attention without opening every intent.",
          },
        ],
      },
    ],
    order: [...roadmapOrder],
    permissions: everyPermission,
    sessionExpires: new Date(Date.now() + 12 * 3600_000).toISOString(),
    renewals: 0,
    files: [],
    users: [
      {
        id: account,
        name: account,
        kind: "user",
        roles: ["admin"],
        enabled: true,
      },
    ],
    sessions: [
      {
        id: "this-one",
        account,
        created: ago(3600),
        expires: new Date(Date.now() + 3600_000).toISOString(),
      },
      {
        id: "a-phone",
        account,
        created: ago(86_400),
        expires: new Date(Date.now() + 7_200_000).toISOString(),
      },
    ],
    services: [],
    customRoles: [],
    federations: [],
    grants: [],
  };
  setCSRFToken("a-session-token");
  globalThis.fetch = handle as typeof fetch;
}

/** Set the session expiration for renewal tests. */
export function sessionEndsIn(hours: number): void {
  testBoard().sessionExpires = new Date(
    Date.now() + hours * 3600_000,
  ).toISOString();
}

/** How many times the board was asked to renew a session. */
export function renewals(): number {
  return testBoard().renewals;
}

/** testBoard is the running board. Reaching one means a test has started it. */
function testBoard(): Board {
  if (!board) throw new Error("no board is running; call start() first");
  return board;
}

/* ── answering ──────────────────────────────────────────────────────────── */

/** jsonResponse writes one JSON response. */
function jsonResponse(
  body: unknown,
  status = 200,
  headers: Record<string, string> = {},
): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

/** Return an API error response. */
function errorResponse(
  code: string,
  message: string,
  status: number,
): Response {
  return jsonResponse({ code, message }, status);
}

/** handle routes one request to the board. */
async function handle(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<Response> {
  const address = new URL(String(input), "http://board.test");
  const path = address.pathname.replace(/^\/api\/v1/, "");
  const method = (init?.method ?? "GET").toUpperCase();
  if (nextResponse?.method === method && nextResponse.path === path) {
    const response = nextResponse;
    nextResponse = undefined;
    return jsonResponse(response.body, response.status);
  }
  const body: Record<string, unknown> =
    typeof init?.body === "string" && init.body ? JSON.parse(init.body) : {};
  const parts = path.split("/").filter(Boolean);
  const headers = new Headers(init?.headers);

  const answered = route(method, parts);
  if (!answered) {
    return errorResponse("NOT_FOUND", `no route serves ${method} ${path}`, 404);
  }
  return answered({
    parts,
    body,
    query: address.searchParams,
    headers,
    name: headers.get("X-File-Name") ?? undefined,
    length: init?.body instanceof Blob ? init.body.size : undefined,
  });
}

/** Whether one path segment matches a declared one: an exact literal, the
 * bare placeholder `{id}`, or a placeholder with a literal `:action` suffix
 * such as `{id}:test`. */
function segmentMatches(pattern: string, actual: string): boolean {
  if (pattern === actual) return true;
  const at = pattern.indexOf("{id}");
  if (at < 0) return false;
  const prefix = pattern.slice(0, at);
  const suffix = pattern.slice(at + "{id}".length);
  return (
    actual.startsWith(prefix) &&
    actual.endsWith(suffix) &&
    actual.length > prefix.length + suffix.length
  );
}

/** Match the first route; declare literal paths before parameter paths. */
function route(
  method: string,
  parts: string[],
): ((request: TestRequest) => Response) | undefined {
  for (const [declaration, handler] of Object.entries(routes)) {
    const [verb, pattern] = declaration.split(" ");
    if (verb !== method) continue;
    const segments = pattern.split("/").filter(Boolean);
    if (
      segments.length === parts.length &&
      segments.every((segment, index) => segmentMatches(segment, parts[index]))
    )
      return handler;
  }
}

interface TestRequest {
  parts: string[];
  body: Record<string, unknown>;
  query: URLSearchParams;
  /** An uploaded file's name and size, when the request carried one. */
  name?: string;
  length?: number;
  headers: Headers;
}

/* ── what the board answers ─────────────────────────────────────────────── */

/** stateOf reads the key an intent is in. */
function stateOf(one: DemoIntent): string {
  return one.state;
}

/** pathID reads the identifier at a place in the path, stripping a literal
 * `:action` suffix on that segment when one is given. */
function pathID(request: TestRequest, at: number, suffix = ""): string {
  const raw = decodeURIComponent(request.parts[at]);
  return suffix && raw.endsWith(suffix) ? raw.slice(0, -suffix.length) : raw;
}

/** Whether an account matches a `name` filter: no filter, or a
 * case-insensitive substring of its id or display name. */
function matchesName(filter: string | null, id: string, name: string): boolean {
  if (!filter) return true;
  const needle = filter.toLowerCase();
  return (
    id.toLowerCase().includes(needle) || name.toLowerCase().includes(needle)
  );
}

/** messages reads a conversation, whether the intent is written or not. */
function messages(intent: string): TestMessage[] {
  const one = findIntent(intent);
  return one ? one.conversation : (testBoard().ideaComments[intent] ?? []);
}

/** unreadOf counts what the reader has not read and did not write. */
function unreadOf(intent: string): number {
  const through = testBoard().readThrough[intent];
  return messages(intent).filter(
    (message) => message.who !== "you" && (!through || message.at > through),
  ).length;
}

/** proofOf is the identifier of an intent's filed proof, when there is one.
 * A proof is a singleton keyed by its intent: it carries no id of its own. */
function proofOf(intent: string): string | undefined {
  return files[intent] ? intent : undefined;
}

/** Reading markers refer to a version; a new recording is unread. */
function proofUnreadOf(intent: string): boolean {
  const recording = files[intent];
  if (!recording) return false;
  return testBoard().readProof[intent] !== recording.id;
}

/** waitingOn reports whether something here is waiting on the reader: an
 * unread proof, or whatever else the demo record says is waiting. */
function waitingOn(one: DemoIntent): boolean {
  if (proofUnreadOf(one.intent)) return true;
  return one.waiting !== undefined;
}

/**
 * A comment is addressed under the thread it hangs on; these two check that it
 * is there before changing it, as the board does.
 */
function rewriteComment(
  intent: string,
  comment: string,
  request: TestRequest,
): Response {
  const at = Number(comment.split("-").pop());
  const message = messages(intent)[at];
  if (!message || !comment.startsWith(`${intent}-`)) {
    return errorResponse("NOT_FOUND", "no such comment", 404);
  }
  message.text = String(request.body.text);
  message.edited = new Date().toISOString();
  return jsonResponse(messageBody(message, at, intent));
}

function removeComment(intent: string, comment: string): Response {
  const at = Number(comment.split("-").pop());
  const conversation = messages(intent);
  if (!conversation[at] || !comment.startsWith(`${intent}-`)) {
    return errorResponse("NOT_FOUND", "no such comment", 404);
  }
  conversation.splice(at, 1);
  return jsonResponse(null, 204);
}

/** attached reads the files a message refers to, as the board holds them. */
function attached(
  request: TestRequest,
): { name: string; bytes: number }[] | undefined {
  const pathID = Array.isArray(request.body.files)
    ? (request.body.files as string[])
    : [];
  if (!pathID.length) return undefined;
  return pathID.map(
    (id) =>
      testBoard().files.find((one) => one.id === id) ?? { name: id, bytes: 0 },
  );
}

/** comment writes one message into a conversation. */
function appendMessage(intent: string, message: TestMessage): void {
  const one = findIntent(intent);
  if (one) one.conversation.push(message);
  else
    testBoard().ideaComments[intent] = [
      ...(testBoard().ideaComments[intent] ?? []),
      message,
    ];
}

/** messageBody presents one comment the way the API answers it, whether it
 * hangs off an intent or a topic. */
function messageBody(
  message: TestMessage,
  at: number,
  intent?: string,
): Record<string, unknown> {
  return {
    id: `${intent ?? "c"}-${at}`,
    author: {
      account: message.who === "you" ? account : message.who,
      name: message.who === "you" ? account : message.who,
      kind: message.who === "you" ? "user" : "service",
    },
    text: message.text,
    proof: message.proof && intent ? proofOf(intent) : undefined,
    step: message.step,
    note: message.note,
    files: message.files?.map((file, index) => ({
      id: `f-${index}`,
      name: file.name,
      bytes: file.bytes,
    })),
    at: message.at,
    edited: message.edited,
    mine: message.who === "you",
  };
}

/** proofSummary presents an intent's filed proof, without its document, the
 * way it rides along inside an intent body. */
function proofSummary(intent: string): Record<string, unknown> | undefined {
  const recording = files[intent];
  if (!recording) return undefined;
  const summary = about[intent];
  return {
    id: intent,
    intent,
    title: recording.title,
    verdict: verdict(intent),
    run: recording.run,
    scenarios: summary.scenarios,
    recorded: summary.recorded,
  };
}

function intentETag(one: DemoIntent): string {
  const { title, want, short, points, document, facts, writtenBy } = one;
  return fixtureETag({ title, want, short, points, document, facts, writtenBy });
}

/** intentBody presents one written intent the way the API answers it. */
function intentBody(one: DemoIntent): Record<string, unknown> {
  return {
    id: one.intent,
    etag: intentETag(one),
    closed: !!testBoard().closedIntents[one.intent],
    pending: waitingOn(one),
    position: testBoard().order.indexOf(one.intent),
    title: one.title,
    want: one.want,
    state: stateOf(one),
    short: one.short,
    written: one.document.length > 0,
    question: openQuestion(one),
    points: one.points,
    document: one.document,
    facts: one.facts,
    writtenBy: one.writtenBy,
    published: one.published,
    comments: messages(one.intent).length,
    unread: unreadOf(one.intent),
    proof: proofSummary(one.intent),
    run: runBody(one),
    created: ago(one.moved),
    updatedAt: ago(one.moved),
    moved: ago(one.moved),
  };
}

/** ideaBody presents an intent nobody has written yet. */
function ideaBody(idea: {
  intent: string;
  title: string;
  want: string;
  moved: number;
}): Record<string, unknown> {
  const parked =
    testBoard().ideaStates[idea.intent] ??
    testBoard().states.find((one) => one.key === "parked")?.key ??
    testBoard().states[0].key;
  return {
    id: idea.intent,
    closed: !!testBoard().closedIntents[idea.intent],
    pending: false,
    position: testBoard().order.indexOf(idea.intent),
    title: idea.title,
    want: idea.want,
    state: parked,
    short:
      "No intent yet. A comment asking for one starts the intent workflow.",
    written: false,
    comments: messages(idea.intent).length,
    unread: unreadOf(idea.intent),
    proof: undefined,
    run: undefined,
    created: ago(idea.moved),
    updatedAt: ago(idea.moved),
    moved: ago(idea.moved),
  };
}

/** runBody presents what ordos reported about an intent's work. */
function runBody(one: DemoIntent): Record<string, unknown> | undefined {
  const progress = runProgress(one);
  const reported = steps(one);
  if (!progress && !reported.length && !one.branch && !one.request)
    return undefined;
  return {
    id: `run-${one.intent}`,
    intent: one.intent,
    url: one.workflow ? `/runs/${one.intent}` : undefined,
    branch: one.branch,
    request: one.request,
    progress,
    steps: reported.map((step) => ({
      name: step.step,
      status: step.status,
      jobs: step.jobs,
      elapsed: step.elapsed,
    })),
    reported: ago(one.moved),
  };
}

/** intentRowBody presents one intent the way `/intents` answers it, whether
 * it has been written yet or is still only an idea. */
function intentRowBody(id: string): Record<string, unknown> | undefined {
  const one = findIntent(id);
  if (one) return intentBody(one);
  const idea = unwritten.find((two) => two.intent === id);
  return idea ? ideaBody(idea) : undefined;
}

/** proofBody presents one filed proof in full, document included. */
function proofBody(intent: string): Record<string, unknown> | undefined {
  const recording = files[intent];
  if (!recording) return undefined;
  return {
    ...proofSummary(intent),
    document: recording,
  };
}

/** One event in the board's persisted log, before it is answered. */
interface NotificationRecord {
  id: string;
  kind: string;
  intent?: string;
  summary: string;
  at: string;
}

/** notificationLog derives the board's event log from the demo data: a
 * comment nobody wrote themselves, and a filed proof, each produce one
 * entry. Newest first. */
function notificationLog(): NotificationRecord[] {
  const list: NotificationRecord[] = [];
  for (const one of intentRecords) {
    one.conversation.forEach((message, at) => {
      if (message.who === "you") return;
      list.push({
        id: `note-${one.intent}-${at}`,
        kind: "intent.comment",
        intent: one.intent,
        summary: message.text,
        at: message.at,
      });
    });
    if (files[one.intent]) {
      list.push({
        id: `note-${one.intent}-proof`,
        kind: "proof.created",
        intent: one.intent,
        summary: `Proof filed: ${files[one.intent].title}`,
        at: about[one.intent].recorded,
      });
    }
  }
  return list.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}

/** Whether the reader has not yet read this event. */
function notificationUnread(note: NotificationRecord): boolean {
  if (note.kind === "proof.created") return proofUnreadOf(note.intent ?? "");
  const through = testBoard().readThrough[note.intent ?? ""];
  return !through || note.at > through;
}

/** nextIntentID assigns the identifier a created intent is given. */
function nextIntentID(): string {
  const prefix = testBoard().idPrefix || "ORD";
  const numbers = [...intentRecords, ...unwritten]
    .map((one) => Number(one.intent.slice(one.intent.lastIndexOf("-") + 1)))
    .filter((n) => !Number.isNaN(n));
  const next = (numbers.length ? Math.max(...numbers) : 0) + 1;
  return `${prefix}-${next}`;
}

/** The events a webhook can trigger on, besides a process state. */
const declaredTriggers = [
  "intent.comment",
  "proof.created",
  "topic.message",
  "roadmap.message",
];

/** newProcessBody presents the configured process as `/process` answers it:
 * the sequence alone, without roadmap grouping or a closed flag. */
function newProcessBody(): Record<string, unknown> {
  return {
    states: testBoard().states.map((one) => ({
      key: one.key,
      name: one.name,
      outside: one.outside,
      ...(one.note ? { note: one.note } : {}),
    })),
    version: testBoard().version,
    updatedAt,
  };
}

/** settingsBody presents the installation's configuration, outside the
 * process and the webhooks. */
function settingsBody(): Record<string, unknown> {
  return {
    uploadLimit: testBoard().uploadLimit,
    ordosAddress: testBoard().ordosAddress,
    idPrefix: testBoard().idPrefix,
    apiURL: testBoard().apiURL,
    version: testBoard().version,
    updatedAt,
    triggers: declaredTriggers,
  };
}

/** topicBody presents one brainstorm. */
function topicBody(topic: Board["topics"][number]): Record<string, unknown> {
  return {
    id: topic.id,
    title: topic.title,
    archived: topic.archived,
    comments: topic.messages.length,
    unread: topic.messages.filter(
      (message) =>
        message.who !== "you" &&
        message.at > (testBoard().readThrough[`topic:${topic.id}`] ?? ""),
    ).length,
    created: topic.updated,
    updatedAt: topic.updated,
  };
}

/* ── the routes ─────────────────────────────────────────────────────────── */

/** The session this board answers with, and when it says it ends. */
function session(): Record<string, unknown> {
  return {
    account: {
      id: account,
      name: account,
      kind: "user",
      roles: ["admin"],
      enabled: true,
    },
    expires: testBoard().sessionExpires,
    csrf: "a-session-token",
    permissions: testBoard().permissions,
  };
}

const routes: Record<string, (request: TestRequest) => Response> = {
  "GET /auth/me": () => jsonResponse(session()),
  "POST /auth/login": (request) =>
    request.body.password
      ? jsonResponse(session())
      : errorResponse("FORBIDDEN", "invalid or expired credentials", 403),
  "POST /auth/renew": () => {
    testBoard().renewals += 1;
    sessionEndsIn(12);
    return jsonResponse(session());
  },
  "POST /auth/logout": () => jsonResponse(null, 204),
  "PUT /auth/password": () => jsonResponse(null, 204),

  "GET /process": () => jsonResponse(newProcessBody()),
  "PUT /process": (request) => {
    if (Number(request.body.version) !== testBoard().version) {
      return errorResponse(
        "CONFLICT",
        "the process changed since this edit was built",
        409,
      );
    }
    const given = request.body.states as {
      key: string;
      name: string;
      outside: boolean;
      note?: string;
    }[];
    const reassign = (request.body.reassign as Record<string, string>) ?? {};
    const kept = new Set(given.map((one) => one.key));
    for (const before of testBoard().states) {
      if (kept.has(before.key)) continue;
      if (!reassign[before.key] || !kept.has(reassign[before.key])) {
        return errorResponse(
          "INVALID_ARGUMENT",
          `state ${before.key} is removed but not covered by reassign`,
          400,
        );
      }
    }
    // Renaming or reordering a state moves nothing: the work references the
    // key. A removed state's intents move to its reassign target.
    for (const intent of intentRecords) {
      if (!kept.has(intent.state) && reassign[intent.state]) {
        intent.state = reassign[intent.state];
      }
    }
    testBoard().states = given.map((one) => ({
      key: one.key,
      name: one.name,
      outside: one.outside,
      note: one.note ?? "",
    }));
    testBoard().version += 1;
    return jsonResponse(newProcessBody());
  },

  "GET /intents": (request) => {
    const q = request.query;
    const normalize = (text: string) =>
      text
        .normalize("NFD")
        .replace(/\p{Diacritic}/gu, "")
        .toLowerCase();
    const closedParam = q.get("closed");
    const stateParam = q.get("state");
    const pendingParam = q.get("pending");
    const search = normalize(q.get("search") ?? "");
    let items = testBoard()
      .order.map(intentRowBody)
      .filter((row): row is Record<string, unknown> => !!row)
      .filter((row) => {
        if (closedParam !== null && row.closed !== (closedParam === "true"))
          return false;
        if (stateParam && row.state !== stateParam) return false;
        if (pendingParam !== null && row.pending !== (pendingParam === "true"))
          return false;
        if (!search) return true;
        return normalize(
          [row.id, row.title, row.want, row.short].join(" "),
        ).includes(search);
      });
    if ((q.get("order") ?? "priority") === "updated") {
      items = [...items].sort(
        (a, b) =>
          Date.parse(String(b.updatedAt)) - Date.parse(String(a.updatedAt)),
      );
    }
    const page = fixturePage(items, q);
    return jsonResponse({ ...page, total: items.length });
  },

  "POST /intents": (request) => {
    const title = String(request.body.title ?? "").trim();
    if (!title) {
      return jsonResponse(
        {
          code: "INVALID_ARGUMENT",
          message: "field title: a title is required",
          details: [{ type: "field_violations", field: "title" }],
        },
        400,
      );
    }
    const id = nextIntentID();
    const start = testBoard().states.find((one) => !one.outside);
    const written: DemoIntent = {
      intent: id,
      title,
      want: String(request.body.want ?? "").trim(),
      state: start ? start.key : "",
      moved: 0,
      facts: [],
      short: "",
      points: [],
      writtenBy: "",
      published: "",
      document: [],
      conversation: [],
      proof: false,
      dependsOn: [],
    };
    intentRecords.push(written);
    testBoard().order.push(id);
    return jsonResponse(intentBody(written), 201);
  },

  "GET /intents/{id}": (request) => {
    const row = intentRowBody(pathID(request, 1));
    if (!row) return errorResponse("NOT_FOUND", "no such intent", 404);
    return jsonResponse(row);
  },

  "PATCH /intents/{id}": (request) => {
    const one = findIntent(pathID(request, 1));
    if (!one) return errorResponse("NOT_FOUND", "no such intent", 404);
    const version = request.headers.get("If-Match");
    if (version && version !== intentETag(one))
      return errorResponse("PRECONDITION_FAILED", "the intent changed", 412);
    if (Array.isArray(request.body.dependencies)) {
      const id = one.intent;
      one.dependsOn = (request.body.dependencies as string[]).filter(
        (other) => other !== id && findIntent(other),
      );
      return jsonResponse(intentBody(one));
    }
    if (!String(request.body.title ?? "").trim()) {
      return jsonResponse(
        {
          code: "INVALID_ARGUMENT",
          message: "field title: a title is required",
          details: [{ type: "field_violations", field: "title" }],
        },
        400,
      );
    }
    // The document is rewritten; the state and the order are not part of it.
    one.title = String(request.body.title);
    one.want = String(request.body.want ?? "");
    one.short = String(request.body.short ?? "");
    one.writtenBy = String(request.body.writtenBy ?? "");
    one.points = (request.body.points ?? []) as DemoIntent["points"];
    one.document = (request.body.document ?? one.document) as DemoIntent["document"];
    one.facts = (request.body.facts ?? []) as DemoIntent["facts"];
    return jsonResponse(intentBody(one));
  },

  "GET /intents/{id}/dependencies": (request) => {
    const id = pathID(request, 1);
    if (!intentRowBody(id))
      return errorResponse("NOT_FOUND", "no such intent", 404);
    const one = findIntent(id);
    const after = (one?.dependsOn ?? [])
      .map((other) => findIntent(other))
      .filter((other): other is DemoIntent => !!other);
    const before = intentRecords.filter((other) =>
      (other.dependsOn ?? []).includes(id),
    );
    return jsonResponse({
      after: after.map(intentBody),
      before: before.map(intentBody),
    });
  },

  "POST /intents/{id}:reorder": (request) => {
    const id = pathID(request, 1, ":reorder");
    const to = Number(request.body.position);
    const from = testBoard().order.indexOf(id);
    if (from < 0) return errorResponse("NOT_FOUND", "no such intent", 404);
    const moved = [...testBoard().order];
    moved.splice(from, 1);
    moved.splice(Math.min(to, moved.length), 0, id);
    testBoard().order = moved;
    return jsonResponse(null, 204);
  },

  "POST /intents/{id}:close": (request) => {
    const id = pathID(request, 1, ":close");
    if (!intentRowBody(id))
      return errorResponse("NOT_FOUND", "no such intent", 404);
    testBoard().closedIntents[id] = true;
    return jsonResponse(null, 204);
  },

  "POST /intents/{id}:open": (request) => {
    const id = pathID(request, 1, ":open");
    if (!intentRowBody(id))
      return errorResponse("NOT_FOUND", "no such intent", 404);
    testBoard().closedIntents[id] = false;
    return jsonResponse(null, 204);
  },

  "POST /intents/{id}:transition": (request) => {
    const id = pathID(request, 1, ":transition");
    const wanted = String(request.body.state ?? "");
    const state = testBoard().states.find((one) => one.key === wanted);
    if (!state) {
      return jsonResponse(
        {
          code: "INVALID_ARGUMENT",
          message: "field state: the process does not configure this state",
          details: [{ type: "field_violations", field: "state" }],
        },
        400,
      );
    }
    const one = findIntent(id);
    if (!one) {
      if (!unwritten.some((two) => two.intent === id)) {
        return errorResponse("NOT_FOUND", "no such intent", 404);
      }
      testBoard().ideaStates[id] = state.key;
      return jsonResponse(
        ideaBody(unwritten.find((two) => two.intent === id)!),
      );
    }
    if (testBoard().closedIntents[id]) {
      return errorResponse("FAILED_PRECONDITION", "the intent is closed", 409);
    }
    one.state = state.key;
    one.moved = 0;
    one.waiting = undefined;
    one.summary = undefined;
    return jsonResponse(intentBody(one));
  },

  "GET /intents/{id}/comments": (request) => {
    const id = pathID(request, 1);
    const list = messages(id).map((message, at) =>
      messageBody(message, at, id),
    );
    if (request.query.get("direction") === "desc") list.reverse();
    const page = fixturePage(list, request.query);
    return jsonResponse({ ...page, unread: unreadOf(id) });
  },

  "POST /intents/{id}/comments": (request) => {
    const id = pathID(request, 1);
    const message: TestMessage = {
      who: "you",
      at: new Date().toISOString(),
      text: String(request.body.text),
      files: attached(request),
      proof: Boolean(request.body.proof),
    };
    appendMessage(id, message);
    return jsonResponse(messageBody(message, messages(id).length - 1, id), 201);
  },

  "PUT /intents/{id}/comments/{id}": (request) =>
    rewriteComment(pathID(request, 1), pathID(request, 3), request),

  "DELETE /intents/{id}/comments/{id}": (request) =>
    removeComment(pathID(request, 1), pathID(request, 3)),

  "PUT /topics/{id}/comments/{id}": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    const at = Number(pathID(request, 3).split("-").pop());
    const message = topic.messages[at];
    if (!message) return errorResponse("NOT_FOUND", "no such comment", 404);
    message.text = String(request.body.text);
    message.edited = new Date().toISOString();
    return jsonResponse(messageBody(message, at, topic.id));
  },

  "DELETE /topics/{id}/comments/{id}": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    const at = Number(pathID(request, 3).split("-").pop());
    if (!topic.messages[at])
      return errorResponse("NOT_FOUND", "no such comment", 404);
    topic.messages.splice(at, 1);
    return jsonResponse(null, 204);
  },

  "POST /intents/{id}/notifications:markRead": (request) => {
    const id = pathID(request, 1);
    testBoard().readThrough[id] = new Date().toISOString();
    const recording = files[id];
    if (recording) testBoard().readProof[id] = recording.id;
    return jsonResponse(null, 204);
  },

  "GET /intents/{id}/proof": (request) => {
    const id = pathID(request, 1);
    const body = proofBody(id);
    if (!body) return errorResponse("NOT_FOUND", "no such proof", 404);
    return jsonResponse(body);
  },

  "GET /runs": (request) => {
    const search = (request.query.get("search") ?? "").toLowerCase();
    const items = intentRecords
      .filter(
        (intent) =>
          !search ||
          `${intent.intent} ${intent.title} ${runBody(intent)?.id ?? ""}`
            .toLowerCase()
            .includes(search),
      )
      .map((one) => runBody(one))
      .filter((run): run is Record<string, unknown> => !!run);
    return jsonResponse(fixturePage(items, request.query));
  },

  "GET /notifications": (request) => {
    const q = request.query;
    let items = notificationLog();
    if (q.get("unread") === "true") items = items.filter(notificationUnread);
    if (q.get("perIntent") === "top") {
      const seen = new Set<string>();
      items = items.filter((note) => {
        if (!note.intent) return true;
        if (seen.has(note.intent)) return false;
        seen.add(note.intent);
        return true;
      });
    }
    return jsonResponse(fixturePage(items, q));
  },

  "GET /topics": (request) => {
    const q = request.query;
    const search = (q.get("search") ?? "").toLowerCase();
    const items = testBoard()
      .topics.filter(
        (one) =>
          one.id !== "roadmap" &&
          one.archived === (q.get("archived") === "true") &&
          [one.title, ...one.messages.map((m) => m.text)]
            .join(" ")
            .toLowerCase()
            .includes(search),
      )
      .sort(
        (a, b) =>
          b.updated.localeCompare(a.updated) || b.id.localeCompare(a.id),
      );
    const page = fixturePage(items, q);
    return jsonResponse({
      ...page,
      items: page.items.map((one) => ({
        ...topicBody(one),
        preview: one.messages.at(-1)?.text ?? "",
      })),
    });
  },

  "POST /topics": (request) => {
    const message =
      typeof request.body.message === "string" ? request.body.message : "";
    const title =
      (typeof request.body.title === "string" && request.body.title) ||
      message.trim().replace(/\s+/g, " ").slice(0, 64) ||
      "New conversation";
    const topic = {
      id:
        typeof request.body.id === "string" && request.body.id
          ? request.body.id
          : `t-${testBoard().topics.length + 1}`,
      title,
      archived: false,
      updated: new Date().toISOString(),
      messages: [] as TestMessage[],
    };
    testBoard().topics.unshift(topic);
    if (message.trim()) {
      topic.messages.push({
        who: "you",
        at: topic.updated,
        text: message.trim(),
      });
    }
    return jsonResponse(topicBody(topic), 201);
  },

  "GET /topics/{id}": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    return jsonResponse(topicBody(topic));
  },

  "PUT /topics/{id}": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    topic.title = String(request.body.title);
    topic.archived = Boolean(request.body.archived);
    topic.updated = new Date().toISOString();
    return jsonResponse(topicBody(topic));
  },

  "DELETE /topics/{id}": (request) => {
    testBoard().topics = testBoard().topics.filter(
      (one) => one.id !== pathID(request, 1),
    );
    return jsonResponse(null, 204);
  },

  "GET /topics/{id}/comments": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    const items = topic.messages.map((message, at) =>
      messageBody(message, at, topic.id),
    );
    if (request.query.get("direction") === "desc") items.reverse();
    return jsonResponse({
      ...fixturePage(items, request.query),
      unread: topicBody(topic).unread,
    });
  },

  "POST /topics/{id}/comments:markRead": (request) => {
    const id = pathID(request, 1);
    if (!testBoard().topics.some((topic) => topic.id === id))
      return errorResponse("NOT_FOUND", "no such topic", 404);
    testBoard().readThrough[`topic:${id}`] = new Date().toISOString();
    return jsonResponse(null, 204);
  },

  "POST /topics/{id}/comments": (request) => {
    const topic = testBoard().topics.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!topic) return errorResponse("NOT_FOUND", "no such topic", 404);
    const message: TestMessage = {
      who: "you",
      at: new Date().toISOString(),
      text: String(request.body.text),
    };
    topic.messages.push(message);
    topic.updated = message.at;
    return jsonResponse(
      messageBody(message, topic.messages.length - 1, topic.id),
      201,
    );
  },

  "POST /objects": (request) => {
    // The board keeps the bytes; what a test can see is the record of them.
    const id = `f-${testBoard().files.length + 1}`;
    const file = {
      id,
      name: request.name ?? "attachment",
      bytes: request.length ?? 0,
    };
    testBoard().files.push(file);
    return jsonResponse(file, 201);
  },

  "GET /webhooks/deliveries": () =>
    jsonResponse({ items: testBoard().deliveries }),
  "POST /webhooks/deliveries/{id}:retry": (request) => {
    const id = pathID(request, 2, ":retry");
    const delivery = testBoard().deliveries.find((one) => one.id === id);
    if (!delivery) {
      return errorResponse(
        "CONFLICT",
        "Only failed deliveries can be retried",
        409,
      );
    }
    testBoard().deliveries = testBoard().deliveries.filter(
      (one) => one.id !== id,
    );
    return jsonResponse(null, 204);
  },

  "GET /webhooks": () => jsonResponse({ items: testBoard().calls }),
  "GET /webhooks/{id}": (request) => {
    const call = testBoard().calls.find((one) => one.id === pathID(request, 1));
    if (!call) return errorResponse("NOT_FOUND", "no such webhook", 404);
    return jsonResponse(call);
  },
  "POST /webhooks": (request) => {
    const id = String(request.body.id);
    if (testBoard().calls.some((one) => one.id === id)) {
      return errorResponse(
        "CONFLICT",
        "a webhook is already configured as this identifier",
        409,
      );
    }
    testBoard().calls.push(request.body);
    return jsonResponse(request.body, 201);
  },
  "PUT /webhooks/{id}": (request) => {
    const id = pathID(request, 1);
    const at = testBoard().calls.findIndex((one) => one.id === id);
    if (at < 0) return errorResponse("NOT_FOUND", "no such webhook", 404);
    const written = { ...request.body, id };
    testBoard().calls[at] = written;
    return jsonResponse(written);
  },
  "DELETE /webhooks/{id}": (request) => {
    const id = pathID(request, 1);
    if (!testBoard().calls.some((one) => one.id === id)) {
      return errorResponse("NOT_FOUND", "no such webhook", 404);
    }
    testBoard().calls = testBoard().calls.filter((one) => one.id !== id);
    return jsonResponse(null, 204);
  },
  "POST /webhooks/{id}:test": (request) => {
    const call = testBoard().calls.find(
      (one) => one.id === pathID(request, 1, ":test"),
    );
    if (!call) return errorResponse("NOT_FOUND", "no such webhook", 404);
    return jsonResponse({ status: 202, elapsedMs: 12 });
  },

  "GET /settings": () => jsonResponse(settingsBody()),

  "PUT /settings": (request) => {
    testBoard().ordosAddress = String(request.body.ordosAddress ?? "");
    testBoard().idPrefix = String(request.body.idPrefix ?? "");
    testBoard().uploadLimit = Number(request.body.uploadLimit);
    testBoard().version += 1;
    return jsonResponse(settingsBody());
  },

  "GET /signingKey": () => jsonResponse(testBoard().signingKey),
  "POST /signingKey:rotate": (request) => {
    testBoard().signingKey = {
      account: String(request.body.account ?? testBoard().signingKey.account),
      keyId: `outgoing-${Date.now()}`,
      publicKey:
        "-----BEGIN PUBLIC KEY-----\nrotated\n-----END PUBLIC KEY-----\n",
    };
    return jsonResponse(testBoard().signingKey);
  },

  "GET /iam/serviceAccounts": (request) =>
    jsonResponse({
      items: testBoard()
        .services.map((one) => ({
          id: one.id,
          name: one.name ?? one.id,
          kind: "service",
          roles: one.roles,
          enabled: one.enabled ?? true,
        }))
        .filter((one) =>
          matchesName(request.query.get("name"), one.id, one.name),
        ),
    }),

  "POST /iam/serviceAccounts/{id}": (request) => {
    const id = pathID(request, 2);
    if (testBoard().services.some((one) => one.id === id)) {
      return errorResponse(
        "CONFLICT",
        "an account with this identifier already exists",
        409,
      );
    }
    const name =
      typeof request.body.name === "string" ? request.body.name : undefined;
    testBoard().services.push({ id, name, roles: [], keys: [] });
    return jsonResponse(
      { id, name: name ?? id, kind: "service", roles: [], enabled: true },
      201,
    );
  },

  "PATCH /iam/serviceAccounts/{id}": (request) => {
    const account = testBoard().services.find(
      (one) => one.id === pathID(request, 2),
    );
    if (!account) return errorResponse("NOT_FOUND", "No account", 404);
    if (typeof request.body.name === "string") account.name = request.body.name;
    if (typeof request.body.enabled === "boolean")
      account.enabled = request.body.enabled;
    return jsonResponse({
      id: account.id,
      name: account.name ?? account.id,
      kind: "service",
      roles: account.roles,
      enabled: account.enabled ?? true,
    });
  },
  "DELETE /iam/serviceAccounts/{id}": (request) => {
    testBoard().services = testBoard().services.filter(
      (one) => one.id !== pathID(request, 2),
    );
    return new Response(null, { status: 204 });
  },

  "GET /iam/serviceAccounts/{id}/keys": (request) => {
    const account = testBoard().services.find(
      (one) => one.id === pathID(request, 2),
    );
    if (!account) return errorResponse("NOT_FOUND", "no such account", 404);
    return jsonResponse({ items: account.keys });
  },

  "POST /iam/serviceAccounts/{id}/keys": (request) => {
    const account = testBoard().services.find(
      (one) => one.id === pathID(request, 2),
    );
    if (!account) return errorResponse("NOT_FOUND", "no such account", 404);
    const id = String(request.body.id);
    if (account.keys.some((one) => one.id === id)) {
      return errorResponse(
        "CONFLICT",
        "a key with this identifier already exists",
        409,
      );
    }
    const mode = request.body.mode;
    const key = {
      id,
      publicKey:
        mode === "register"
          ? String(request.body.publicKey ?? "")
          : "-----BEGIN PUBLIC KEY-----\nfake\n-----END PUBLIC KEY-----\n",
      created: new Date().toISOString(),
    };
    account.keys.push(key);
    const body: Record<string, unknown> = { ...key };
    if (mode === "generate") {
      body.credentials = {
        account: account.id,
        keyID: id,
        privateKey:
          "-----BEGIN PRIVATE KEY-----\nfake\n-----END PRIVATE KEY-----\n",
      };
    }
    return jsonResponse(body, 201);
  },

  "DELETE /iam/serviceAccounts/{id}/keys/{id}": (request) => {
    const account = testBoard().services.find(
      (one) => one.id === pathID(request, 2),
    );
    if (!account) return errorResponse("NOT_FOUND", "no such account", 404);
    account.keys = account.keys.filter((one) => one.id !== pathID(request, 4));
    return jsonResponse(null, 204);
  },

  "GET /iam/users": (request) =>
    jsonResponse({
      items: testBoard().users.filter((one) =>
        matchesName(request.query.get("name"), one.id, one.name),
      ),
    }),

  "GET /iam/users/{id}/sessions": (request) => {
    const person = testBoard().users.find(
      (one) => one.id === pathID(request, 2),
    );
    if (!person) return errorResponse("NOT_FOUND", "no such account", 404);
    return jsonResponse({
      items: testBoard().sessions.filter((one) => one.account === person.id),
    });
  },

  "DELETE /iam/users/{id}/sessions/{id}": (request) => {
    const session = pathID(request, 4);
    if (!testBoard().sessions.some((one) => one.id === session)) {
      return errorResponse("NOT_FOUND", "no such session", 404);
    }
    testBoard().sessions = testBoard().sessions.filter(
      (one) => one.id !== session,
    );
    return jsonResponse(null, 204);
  },

  "POST /iam/users/{id}": (request) => {
    const id = pathID(request, 2);
    if (testBoard().users.some((one) => one.id === id)) {
      return errorResponse(
        "CONFLICT",
        "an account with this identifier already exists",
        409,
      );
    }
    const name = typeof request.body.name === "string" ? request.body.name : id;
    const person = {
      id,
      name,
      kind: "user" as const,
      roles: [] as string[],
      enabled: request.body.enabled !== false,
    };
    testBoard().users.push(person);
    return jsonResponse(person, 201);
  },

  "PATCH /iam/users/{id}": (request) => {
    const id = pathID(request, 2);
    const person = testBoard().users.find((one) => one.id === id);
    if (!person) return errorResponse("NOT_FOUND", "no such account", 404);
    if (typeof request.body.name === "string") person.name = request.body.name;
    if (typeof request.body.enabled === "boolean")
      person.enabled = request.body.enabled;
    return jsonResponse(person);
  },

  "POST /iam/users/{id}:resetPassword": () => jsonResponse(null, 204),

  "DELETE /iam/users/{id}": (request) => {
    const id = pathID(request, 2);
    if (!testBoard().users.some((one) => one.id === id)) {
      return errorResponse("NOT_FOUND", "no such account", 404);
    }

    testBoard().users = testBoard().users.filter((one) => one.id !== id);
    return jsonResponse(null, 204);
  },

  "GET /iam/roles": () =>
    jsonResponse(roleCatalog().map(({ name, builtin }) => ({ name, builtin }))),

  "GET /iam/roles/{id}": (request) => {
    const name = pathID(request, 2);
    const found = roleCatalog().find((one) => one.name === name);
    return found
      ? jsonResponse(found, 200, { ETag: fixtureETag(found.permissions) })
      : errorResponse("NOT_FOUND", "no such role", 404);
  },

  "PUT /iam/roles/{id}": (request) => {
    const name = pathID(request, 2);
    if (Object.keys(builtinRolePermissions).includes(name)) {
      return errorResponse(
        "FORBIDDEN",
        "a builtin role cannot be replaced",
        403,
      );
    }
    const permissions =
      (request.body.permissions as string[] | undefined) ?? [];
    const existing = testBoard().customRoles.find((one) => one.name === name);
    if (existing && request.headers.get("If-None-Match") === "*")
      return errorResponse("PRECONDITION_FAILED", "Role already exists", 412);
    const version = request.headers.get("If-Match");
    if (version && (!existing || version !== fixtureETag(existing.permissions)))
      return errorResponse("PRECONDITION_FAILED", "Role has changed", 412);
    if (!existing && request.query.get("allowMissing") !== "true")
      return errorResponse("NOT_FOUND", "no such role", 404);
    if (existing) existing.permissions = permissions;
    else testBoard().customRoles.push({ name, permissions });
    return jsonResponse({ name, builtin: false, permissions });
  },

  "DELETE /iam/roles/{id}": (request) => {
    const name = pathID(request, 2);
    if (Object.keys(builtinRolePermissions).includes(name)) {
      return errorResponse(
        "FORBIDDEN",
        "a builtin role cannot be deleted",
        403,
      );
    }
    const existing = testBoard().customRoles.find((one) => one.name === name);
    if (existing && request.headers.get("If-Match") !== fixtureETag(existing.permissions))
      return errorResponse("PRECONDITION_FAILED", "Role has changed", 412);
    const inUse =
      testBoard().users.some((one) => one.roles.includes(name)) ||
      testBoard().services.some((one) => one.roles.includes(name)) ||
      testBoard().grants.some((one) => one.roles.includes(name));
    if (inUse) {
      return errorResponse("CONFLICT", "the role is still in use", 409);
    }
    testBoard().customRoles = testBoard().customRoles.filter(
      (one) => one.name !== name,
    );
    return jsonResponse(null, 204);
  },

  "GET /iam/permissions": () =>
    jsonResponse(
      everyPermission.map((name) => ({
        name,
        description: `Permission to ${name.replace(".", " ")}.`,
      })),
    ),

  "GET /iam/bindings": (request) => {
    const prefix = request.query.get("principal") ?? "";
    const role = request.query.get("role") ?? "";
    return jsonResponse({
      items: allBindings().filter(
        (one) =>
          one.principal.startsWith(prefix) &&
          (!role || one.roles.includes(role)),
      ),
    });
  },

  "PUT /iam/bindings": (request) => {
    const entries = Array.isArray(request.body.bindings)
      ? request.body.bindings
      : [];
    const wanted = new Set<string>();
    for (const one of entries as { principal: string; roles: string[] }[]) {
      wanted.add(one.principal);
      applyPrincipalRoles(one.principal, one.roles ?? []);
    }
    for (const binding of allBindings()) {
      if (!wanted.has(binding.principal))
        applyPrincipalRoles(binding.principal, []);
    }
    return jsonResponse({ items: allBindings() });
  },

  "GET /iam/bindings/roles/{id}": (request) => {
    const role = pathID(request, 3);
    return jsonResponse({
      items: allBindings().filter((one) => one.roles.includes(role)),
    });
  },

  "PUT /iam/bindings/roles/{id}": (request) => {
    const role = pathID(request, 3);
    const principals = Array.isArray(request.body.principals)
      ? (request.body.principals as string[])
      : [];
    for (const binding of allBindings()) {
      const wants = principals.includes(binding.principal);
      const has = binding.roles.includes(role);
      if (wants && !has)
        applyPrincipalRoles(binding.principal, [...binding.roles, role]);
      else if (!wants && has)
        applyPrincipalRoles(
          binding.principal,
          binding.roles.filter((one) => one !== role),
        );
    }
    for (const principal of principals) {
      if (!allBindings().some((one) => one.principal === principal))
        applyPrincipalRoles(principal, [role]);
    }
    return jsonResponse({
      items: allBindings().filter((one) => one.roles.includes(role)),
    });
  },

  "PATCH /iam/bindings/roles/{id}": (request) => {
    const role = pathID(request, 3);
    const add = (request.body.add as string[] | undefined) ?? [];
    const remove = (request.body.remove as string[] | undefined) ?? [];
    for (const principal of add) {
      const current =
        allBindings().find((one) => one.principal === principal)?.roles ?? [];
      if (!current.includes(role))
        applyPrincipalRoles(principal, [...current, role]);
    }
    for (const principal of remove) {
      const current =
        allBindings().find((one) => one.principal === principal)?.roles ?? [];
      applyPrincipalRoles(
        principal,
        current.filter((one) => one !== role),
      );
    }
    return jsonResponse({
      items: allBindings().filter((one) => one.roles.includes(role)),
    });
  },

  "DELETE /iam/bindings/roles/{id}": (request) => {
    const role = pathID(request, 3);
    for (const binding of allBindings()) {
      if (binding.roles.includes(role))
        applyPrincipalRoles(
          binding.principal,
          binding.roles.filter((one) => one !== role),
        );
    }
    return jsonResponse(null, 204);
  },

  "GET /iam/bindings/principals/{id}": (request) => {
    const principal = pathID(request, 3);
    const found = allBindings().find((one) => one.principal === principal);
    if (!found) return errorResponse("NOT_FOUND", "no such binding", 404);
    return jsonResponse(found);
  },

  "PUT /iam/bindings/principals/{id}": (request) => {
    const principal = pathID(request, 3);
    const allowMissing = request.query.get("allowMissing") === "true";
    const exists = allBindings().some((one) => one.principal === principal);
    if (!exists && !allowMissing)
      return errorResponse("NOT_FOUND", "no such binding", 404);
    if (request.headers.get("If-None-Match") !== "*")
      return errorResponse(
        "PRECONDITION_REQUIRED",
        "a binding creation requires If-None-Match: *",
        428,
      );
    if (exists)
      return errorResponse(
        "PRECONDITION_FAILED",
        "the binding already exists",
        412,
      );
    const roles = (request.body.roles as string[] | undefined) ?? [];
    const parsed = parsePrincipalString(principal);
    if (!parsed)
      return errorResponse(
        "INVALID_ARGUMENT",
        "the principal cannot be read",
        400,
      );
    applyPrincipalRoles(principal, roles);
    const binding = allBindings().find((one) => one.principal === principal);
    return jsonResponse(binding ?? bindingBodyEmpty(parsed));
  },

  "PATCH /iam/bindings/principals/{id}": (request) => {
    const principal = pathID(request, 3);
    const current = allBindings().find(
      (one) => one.principal === principal,
    )?.roles;
    if (!current) return errorResponse("NOT_FOUND", "no such binding", 404);
    const add = (request.body.add as string[] | undefined) ?? [];
    const remove = (request.body.remove as string[] | undefined) ?? [];
    const next = [...new Set([...current, ...add])].filter(
      (one) => !remove.includes(one),
    );
    applyPrincipalRoles(principal, next);
    return jsonResponse(
      allBindings().find((one) => one.principal === principal),
    );
  },

  "DELETE /iam/bindings/principals/{id}": (request) => {
    applyPrincipalRoles(pathID(request, 3), []);
    return jsonResponse(null, 204);
  },

  "GET /federations": (request) => {
    const filter = (request.query.get("name") ?? "").toLowerCase();
    return jsonResponse({
      items: testBoard().federations.filter(
        (one) =>
          !filter ||
          one.id.toLowerCase() === filter ||
          one.name.toLowerCase() === filter,
      ),
    });
  },

  "POST /federations": (request) => {
    const id = String(request.body.id ?? "");
    if (testBoard().federations.some((one) => one.id === id)) {
      return errorResponse(
        "CONFLICT",
        "a federation with this id already exists",
        409,
      );
    }
    const federation = federationOf(id, request.body);
    testBoard().federations.push(federation);
    return jsonResponse(federation, 201, { ETag: fixtureETag(federation) });
  },

  "GET /federations/{id}": (request) => {
    const federation = testBoard().federations.find(
      (one) => one.id === pathID(request, 1),
    );
    if (!federation)
      return errorResponse("NOT_FOUND", "no such federation", 404);
    return jsonResponse(federation, 200, { ETag: fixtureETag(federation) });
  },

  "PUT /federations/{id}": (request) => {
    const id = pathID(request, 1);
    const index = testBoard().federations.findIndex((one) => one.id === id);
    if (index < 0) return errorResponse("NOT_FOUND", "no such federation", 404);
    const condition = request.headers.get("If-Match");
    if (!condition)
      return errorResponse(
        "PRECONDITION_REQUIRED",
        "supply If-Match with the ETag of the federation being replaced",
        428,
      );
    if (condition !== fixtureETag(testBoard().federations[index]))
      return errorResponse(
        "PRECONDITION_FAILED",
        "the federation changed; read it again before saving it",
        412,
      );
    const federation = federationOf(id, request.body);
    testBoard().federations[index] = federation;
    return jsonResponse(federation, 200, { ETag: fixtureETag(federation) });
  },

  "DELETE /federations/{id}": (request) => {
    const id = pathID(request, 1);
    testBoard().federations = testBoard().federations.filter(
      (one) => one.id !== id,
    );
    testBoard().grants = testBoard().grants.filter(
      (one) => one.federationID !== id,
    );
    return jsonResponse(null, 204);
  },
};

function fixturePage<T extends { id?: unknown }>(
  items: T[],
  q: URLSearchParams,
) {
  const after = q.get("cursor");
  const start = after
    ? items.findIndex((one) => String(one.id) === after) + 1
    : 0;
  const limit = Number(q.get("limit") ?? 25);
  const page = items.slice(start, start + limit);
  return {
    items: page,
    next: start + limit < items.length ? String(page.at(-1)?.id) : undefined,
  };
}

/* ── roles, federations and IAM bindings ───────────────────────────────── */

function roleCatalog(): {
  name: string;
  builtin: boolean;
  permissions: string[];
}[] {
  return [
    ...Object.entries(builtinRolePermissions).map(([name, permissions]) => ({
      name,
      builtin: true,
      permissions,
    })),
    ...testBoard().customRoles.map((one) => ({ ...one, builtin: false })),
  ];
}

type Criterion = { attribute: string; value: string };
type ParsedPrincipal =
  | { kind: "user" | "service"; id: string }
  | ({ kind: "federation"; id: string } & Criterion);

/** The server's grammar: a bare id, "sa:id", or
 * "fed:federation:attribute:value" cut on its first three colons. */
function principalString(
  kind: "user" | "service" | "federation",
  id: string,
  criterion?: Criterion,
): string {
  if (kind === "service") return "sa:" + id;
  if (kind === "federation")
    return `fed:${id}:${criterion?.attribute ?? ""}:${criterion?.value ?? ""}`;
  return id;
}

function parsePrincipalString(raw: string): ParsedPrincipal | undefined {
  if (raw.startsWith("sa:")) {
    const id = raw.slice(3);
    return id ? { kind: "service", id } : undefined;
  }
  if (raw.startsWith("fed:")) {
    const parts = raw.split(":");
    if (parts.length < 4) return undefined;
    const [, id, attribute] = parts;
    const value = parts.slice(3).join(":");
    if (!id || !attribute || !value) return undefined;
    return { kind: "federation", id, attribute, value };
  }
  return raw ? { kind: "user", id: raw } : undefined;
}

function bindingBodyFor(
  kind: "user" | "service",
  account: { id: string; roles: string[] },
) {
  return {
    principal: principalString(kind, account.id),
    kind,
    roles: account.roles,
  };
}

function bindingBodyForGrant(grant: {
  federationID: string;
  attribute: string;
  value: string;
  roles: string[];
  created: string;
}) {
  const principal = principalString("federation", grant.federationID, grant);
  return { principal, kind: "federation" as const, roles: grant.roles };
}

function allBindings() {
  return [
    ...testBoard().users.map((one) => bindingBodyFor("user", one)),
    ...testBoard().services.map((one) => bindingBodyFor("service", one)),
    ...testBoard().grants.map((one) => bindingBodyForGrant(one)),
  ];
}

/** bindingBodyEmpty answers what a principal with no binding yet looks like,
 * for a PUT ?allowMissing=true that ended up granting no roles. */
function bindingBodyEmpty(parsed: ParsedPrincipal): {
  principal: string;
  kind: "user" | "service" | "federation";
  roles: string[];
} {
  return {
    principal:
      parsed.kind === "federation"
        ? principalString("federation", parsed.id, parsed)
        : principalString(parsed.kind, parsed.id),
    kind: parsed.kind,
    roles: [],
  };
}

/** applyPrincipalRoles writes a principal's complete role set: a user or
 * service account keeps existing with no roles; an empty federation grant is
 * deleted rather than kept as a zero-role row. */
function applyPrincipalRoles(principal: string, roles: string[]): void {
  const parsed = parsePrincipalString(principal);
  if (!parsed) return;
  if (parsed.kind !== "federation") {
    const list =
      parsed.kind === "user" ? testBoard().users : testBoard().services;
    const account = list.find((one) => one.id === parsed.id);
    if (account) account.roles = roles;
    return;
  }
  const grants = testBoard().grants;
  const at = grants.findIndex(
    (one) =>
      one.federationID === parsed.id &&
      one.attribute === parsed.attribute &&
      one.value === parsed.value,
  );
  if (roles.length === 0) {
    if (at >= 0) grants.splice(at, 1);
    return;
  }
  if (at >= 0) grants[at].roles = roles;
  else
    grants.push({
      federationID: parsed.id,
      attribute: parsed.attribute,
      value: parsed.value,
      roles,
      created: new Date().toISOString(),
    });
}

/** Like the board's, the fixture's ETag changes with every stored field. */
function fixtureETag(value: object): string {
  let hash = 2166136261;
  for (const character of JSON.stringify(value))
    hash = Math.imul(hash ^ character.charCodeAt(0), 16777619) >>> 0;
  return `"${hash.toString(16)}"`;
}

function federationOf(
  id: string,
  body: Record<string, unknown>,
): Board["federations"][number] {
  const existing = testBoard().federations.find((one) => one.id === id);
  return {
    id,
    name: typeof body.name === "string" ? body.name : "",
    issuer: String(body.issuer ?? ""),
    discoveryURL:
      typeof body.discoveryURL === "string" ? body.discoveryURL : "",
    audiences: Array.isArray(body.audiences)
      ? (body.audiences as string[])
      : [],
    caBundle: typeof body.caBundle === "string" ? body.caBundle : "",
    attributes: Array.isArray(body.attributes)
      ? (body.attributes as { name: string; value: string }[])
      : [],
    subject:
      body.subject && typeof body.subject === "object"
        ? (body.subject as { value: string })
        : { value: "" },
    enabled: body.enabled === undefined ? true : Boolean(body.enabled),
    created: existing?.created ?? new Date().toISOString(),
    updated: new Date().toISOString(),
  };
}
