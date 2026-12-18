import type {
  IntentState,
  ProcessState,
  ProcessDefinition,
  RunProgress,
  ApiResult,
  Notification,
  OverviewData,
  RoadmapItem,
  Roadmap,
  RoadmapQuery,
  RunStepStatus,
  RunStep,
  RunSummary,
  RunsPage,
  OrdosRun,
  OrdosRuns,
  ActivityPage,
  DetailField,
  SummaryPoint,
  DocumentSection,
  Attachment,
  Message,
  Dependency,
  Intent,
  Verdict,
  Proof,
  Credentials,
  Session,
  Thread,
} from "./models";
export type * from "./models";

/** API adapters. Screen models live in models.ts; HTTP response types stay here. */
import { ApiFailure, setCSRFToken, read, write } from "./http";

/** Whether the signed-in caller holds a permission. */
export function may(session: Session | undefined, permission: string): boolean {
  return session?.permissions.includes(permission) ?? false;
}

function sessionOf(body: SessionBody): Session {
  return {
    account: body.account.id,
    name: body.account.name,
    roles: body.account.roles,
    kind: body.account.kind,
    expires: body.expires,
    permissions: body.permissions ?? [],
  };
}

/** Convert API failures to page results, preserving the resource context. */
async function result<T>(
  reading: () => Promise<T>,
  about?: Record<string, string>,
): Promise<ApiResult<T>> {
  try {
    return { ok: true, value: await reading() };
  } catch (thrown) {
    if (thrown instanceof ApiFailure) {
      return {
        ok: false,
        error: { ...thrown.error, args: { ...about, ...thrown.error.args } },
      };
    }
    throw thrown;
  }
}

/* HTTP response types. */

interface StateBody {
  key: string;
  name: string;
  note?: string;
  outside: boolean;
}

interface ProcessBody {
  states: StateBody[];
  version: number;
  updatedAt: string;
}

interface RunBody {
  id: string;
  intent: string;
  workflow?: string;
  url?: string;
  branch?: string;
  request?: string;
  progress?: RunProgress;
  steps?: {
    name: string;
    status: RunStepStatus;
    jobs?: number;
    elapsed?: number;
  }[];
  reported: string;
}

interface ProofBody {
  id: string;
  intent: string;
  title: string;
  verdict: Verdict;
  run?: number;
  scenarios: {
    passed: number;
    failed: number;
    interrupted: number;
    skipped: number;
    surfaces: number;
  };
  recorded: string;
}

interface IntentBody {
  closed: boolean;
  pending: boolean;
  position: number;
  id: string;
  title: string;
  want: string;
  state: string;
  short?: string;
  written: boolean;
  question?: string;
  points?: SummaryPoint[];
  document?: DocumentSection[];
  facts?: DetailField[];
  writtenBy?: string;
  published?: string;
  comments: number;
  unread: number;
  proof?: ProofBody;
  run?: RunBody;
  created: string;
  updatedAt: string;
  moved: string;
}

interface CommentBody {
  id: string;
  author: { account: string; name: string; kind: "user" | "service" };
  text: string;
  proof?: string;
  step?: string;
  note?: string;
  files?: { id: string; name: string; bytes: number }[];
  at: string;
  edited?: string;
  mine: boolean;
}

/** What the board answers about a session. */
interface SessionBody {
  account: {
    id: string;
    name: string;
    roles: Session["roles"];
    kind: Session["kind"];
  };
  expires: string;
  csrf: string;
  permissions: string[];
}

/* Turning the board's shapes into the ones the screens draw. */

function processDefinitionOf(body: ProcessBody): ProcessDefinition {
  const states = body.states.map(
    (one): ProcessState => ({
      key: one.key,
      name: one.name,
      note: one.note ?? "",
      outside: one.outside,
    }),
  );
  return {
    updatedAt: body.updatedAt,
    version: body.version,
    stages: states.filter((one) => !one.outside),
    exceptionStates: states.filter((one) => one.outside),
  };
}

function itemOf(row: IntentBody): RoadmapItem {
  return {
    closed: row.closed,
    pending: row.pending,
    position: row.position,
    intent: row.id,
    title: row.title,
    want: row.want,
    state: row.state,
    comments: row.comments,
    unread: row.unread,
    proof: Boolean(row.proof),
    moved: row.moved,
    short: row.short ?? "",
    open: row.question,
    written: row.written,
    progress: row.run?.progress,
  };
}

export async function comments(
  thread: Thread,
  cursor?: string,
): Promise<{ items: Message[]; next?: string; unread: number }> {
  const page = await read<{
    items: CommentBody[];
    next?: string;
    unread: number;
  }>(`/${thread.about}/${encodeURIComponent(thread.id)}/comments`, {
    query: { limit: 50, direction: "desc", cursor },
  });
  return { ...page, items: page.items.map(messageOf).reverse() };
}

function messageOf(comment: CommentBody): Message {
  return {
    id: comment.id,
    proof: comment.proof,
    who: comment.author.name || comment.author.account,
    mine: comment.mine,
    automated: comment.author.kind === "service",
    step: comment.step,
    at: comment.at,
    text: comment.text,
    note: comment.note,
    files: comment.files?.map((file) => ({
      id: file.id,
      name: file.name,
      bytes: file.bytes,
    })),
  };
}

function stepsOf(run: RunBody | undefined): RunStep[] {
  return (run?.steps ?? []).map((step) => ({
    step: step.name,
    status: step.status,
    jobs: step.jobs,
    elapsed: step.elapsed,
  }));
}

/** Read who is signed in. */
export function session(): Promise<ApiResult<Session>> {
  return result(async () => {
    const answered = await read<SessionBody>("/auth/me");
    setCSRFToken(answered.csrf);
    return sessionOf(answered);
  });
}

/** Renew the session, replacing its previous credential. */
export function renewSession(): Promise<ApiResult<Session>> {
  return result(async () => {
    const answered = await write<SessionBody>("POST", "/auth/renew");
    setCSRFToken(answered.csrf);
    return sessionOf(answered);
  });
}

/** Read the configured process, which every screen draws states from. */
export function processDefinition(): Promise<ApiResult<ProcessDefinition>> {
  return result(async () =>
    processDefinitionOf(await read<ProcessBody>("/process")),
  );
}

/** Read recent unread notifications and open intents. */
export function overview(): Promise<ApiResult<OverviewData>> {
  return result(async () => {
    const [actions, moving] = await Promise.all([
      read<{ items: Notification[]; next?: string }>("/notifications", {
        query: { unread: true, perIntent: "top", limit: 10 },
      }),
      read<{ items: IntentBody[]; total: number }>("/intents", {
        query: { closed: false, order: "updated", limit: 10 },
      }),
    ]);
    return {
      updatedAt: new Date().toISOString(),
      pendingActions: actions.items,
      moreActions: Boolean(actions.next),
      openIntents: moving.total,
      activeIntents: moving.items.map(itemOf),
    };
  });
}

/** Read one page of intents with server-side search, filtering and sorting. */
export function roadmap(query: RoadmapQuery = {}): Promise<ApiResult<Roadmap>> {
  return result(async () => {
    const body = await read<{
      items: IntentBody[];
      next?: string;
      total: number;
    }>("/intents", {
      query: {
        cursor: query.cursor,
        closed: query.closed,
        limit: query.size ?? 20,
        search: query.query?.trim(),
        order: query.order ?? "priority",
        state: query.state,
        pending: query.pending,
      },
    });
    return {
      updatedAt: new Date().toISOString(),
      items: body.items.map(itemOf),
      next: body.next,
    };
  });
}

/** Move an intent in the project's priority order, counted from zero. */
export function reorder(intent: string, to: number): Promise<ApiResult<void>> {
  return result(async () => {
    await write("POST", `/intents/${encodeURIComponent(intent)}:reorder`, {
      body: { position: to },
    });
  });
}

/** Create an intent in the initial state, last in priority order. The board
 * assigns its identifier. */
export function createIntent(
  title: string,
  want: string,
): Promise<ApiResult<RoadmapItem>> {
  return result(async () => {
    const written = await write<IntentBody>("POST", "/intents", {
      body: { title: title.trim(), want: want.trim() },
    });
    return itemOf(written);
  });
}

function relatedOf(one: IntentBody): Dependency {
  return {
    intent: one.id,
    title: one.title,
    state: one.state,
    closed: one.closed,
  };
}

/** Read one intent: its document, dependencies, proof, latest run and
 * conversation. `/intents/{id}` carries the intent, its proof and its
 * latest run together; dependencies and comments are their own resources. */
export function intent(id: string): Promise<ApiResult<Intent>> {
  return result(
    async () => {
      const [body, deps, thread] = await Promise.all([
        read<IntentBody>(`/intents/${encodeURIComponent(id)}`),
        read<{ after: IntentBody[]; before: IntentBody[] }>(
          `/intents/${encodeURIComponent(id)}/dependencies`,
        ),
        comments({ about: "intents", id }),
      ]);
      return {
        updatedAt: body.updatedAt,
        intent: body.id,
        closed: body.closed,
        pending: body.pending,
        position: body.position,
        created: body.created,
        title: body.title,
        want: body.want,
        state: body.state,
        branch: body.run?.branch,
        request: body.run?.request,
        progress: body.run?.progress,
        steps: stepsOf(body.run),
        facts: body.facts ?? [],
        short: body.short ?? "",
        points: body.points ?? [],
        writtenBy: body.writtenBy ?? "",
        published: body.published ?? "",
        document: body.document ?? [],
        dependencies: deps.after.map(relatedOf),
        dependents: deps.before.map(relatedOf),
        conversation: thread.items,
        previousComments: thread.next,
        comments: body.comments,
        unread: thread.unread,
        proof: Boolean(body.proof),
        recording: body.proof?.id,
      };
    },
    { intent: id },
  );
}

/** Post a comment to the intent thread, tagging it with the filed proof
 * when it was written from the Proof tab. */
export function comment(
  named: string,
  text: string,
  files: Attachment[],
  proof?: string,
): Promise<ApiResult<void>> {
  return result(async () => {
    const attached = files
      .map((file) => file.id)
      .filter((id): id is string => Boolean(id));
    await write("POST", `/intents/${encodeURIComponent(named)}/comments`, {
      body: { text, files: attached, proof },
    });
  });
}

/** Update an intent document without changing its state or priority. */
export function writeIntent(
  id: string,
  written: { title: string; want: string } & Partial<
    Pick<Intent, "short" | "points" | "document" | "facts" | "writtenBy">
  >,
): Promise<ApiResult<void>> {
  return result(
    async () => {
      await write("PATCH", `/intents/${encodeURIComponent(id)}`, {
        body: {
          ...written,
          title: written.title.trim(),
          want: written.want.trim(),
        },
      });
    },
    { intent: id },
  );
}

/** Close an intent without changing its workflow state. Closed intents
 * reject document, dependency and run edits until reopened. */
export function closeIntent(id: string): Promise<ApiResult<void>> {
  return result(
    async () => {
      await write("POST", `/intents/${encodeURIComponent(id)}:close`);
    },
    { intent: id },
  );
}

/** Reopen an intent in the workflow state it was already in. */
export function reopenIntent(id: string): Promise<ApiResult<void>> {
  return result(
    async () => {
      await write("POST", `/intents/${encodeURIComponent(id)}:open`);
    },
    { intent: id },
  );
}

/** Replace an intent's outgoing dependencies in full. */
function replaceDependencies(
  id: string,
  after: string[],
): Promise<ApiResult<void>> {
  return result(async () => {
    await write("PATCH", `/intents/${encodeURIComponent(id)}`, {
      body: { dependencies: after },
    });
  });
}

/** Record that an intent comes after another. */
export async function dependOn(
  id: string,
  after: string,
): Promise<ApiResult<void>> {
  return result(async () => {
    const current = await read<{ after: IntentBody[] }>(
      `/intents/${encodeURIComponent(id)}/dependencies`,
    );
    const next = [
      ...new Set([...current.after.map((one) => one.id), after.trim()]),
    ];
    const saved = await replaceDependencies(id, next);
    if (!saved.ok) throw new ApiFailure(saved.error);
  });
}

/** Remove a dependency. */
export async function removeDependency(
  id: string,
  after: string,
): Promise<ApiResult<void>> {
  return result(async () => {
    const current = await read<{ after: IntentBody[] }>(
      `/intents/${encodeURIComponent(id)}/dependencies`,
    );
    const next = current.after
      .map((one) => one.id)
      .filter((one) => one !== after);
    const saved = await replaceDependencies(id, next);
    if (!saved.ok) throw new ApiFailure(saved.error);
  });
}

/** Address one comment within its parent resource. */
function commentPath(thread: Thread, comment: string): string {
  return `/${thread.about}/${encodeURIComponent(thread.id)}/comments/${encodeURIComponent(comment)}`;
}

/** Edit an existing comment. */
export function editComment(
  thread: Thread,
  comment: string,
  text: string,
): Promise<ApiResult<void>> {
  return result(async () => {
    await write("PUT", commentPath(thread, comment), { body: { text } });
  });
}

/** Delete a comment. */
export function deleteComment(
  thread: Thread,
  comment: string,
): Promise<ApiResult<void>> {
  return result(async () => {
    await write("DELETE", commentPath(thread, comment));
  });
}

/** Change an open intent's workflow state. Refused while closed. */
export function move(
  id: string,
  state: IntentState,
  from?: IntentState,
): Promise<ApiResult<void>> {
  return result(async () => {
    await write("POST", `/intents/${encodeURIComponent(id)}:transition`, {
      body: { state, from },
    });
  });
}

/** Read a proof filed for an intent. */
export function proof(intentID: string): Promise<ApiResult<Proof>> {
  return result(
    async () => {
      const answered = await read<
        ProofBody & {
          document: Omit<Proof, "id" | "intent" | "updatedAt">;
        }
      >(`/intents/${encodeURIComponent(intentID)}/proof`);
      const document = answered.document;
      return {
        ...document,
        sections: Array.isArray(document.sections) ? document.sections : [],
        verdict: answered.verdict,
        id: answered.id,
        intent: answered.intent,
        title: answered.title,
        run: answered.run,
        recorded: answered.recorded,
        updatedAt: answered.recorded,
      };
    },
    { intent: intentID },
  );
}

/** Read a page of the board's persisted event log, across every intent. */
export function activity(query: {
  cursor?: string;
  size: number;
}): Promise<ApiResult<ActivityPage>> {
  return result(async () => {
    const body = await read<{ items: Notification[]; next?: string }>(
      "/notifications",
      { query: { cursor: query.cursor, limit: query.size } },
    );
    return {
      updatedAt: new Date().toISOString(),
      next: body.next,
      items: body.items,
    };
  });
}

/** Read one page of intents' latest reported runs. `/runs` carries no
 * title, so each row's intent is read alongside it. */
export function runs(query: {
  cursor?: string;
  size: number;
  search: string;
}): Promise<ApiResult<RunsPage>> {
  return result(async () => {
    const body = await read<{ items: RunBody[]; next?: string }>("/runs", {
      query: {
        group: "intent",
        cursor: query.cursor,
        limit: query.size,
        search: query.search || undefined,
      },
    });
    const intents = await Promise.all(
      body.items.map((run) =>
        read<IntentBody>(`/intents/${encodeURIComponent(run.intent)}`),
      ),
    );
    const items: RunSummary[] = body.items.map((run, at) => {
      const one = intents[at];
      return {
        intent: one.id,
        title: one.title,
        state: one.state,
        closed: one.closed,
        short: one.short ?? one.want,
        branch: run.branch,
        request: run.request,
        progress: run.progress,
        steps: stepsOf(run),
        proof: Boolean(one.proof),
      };
    });
    return { updatedAt: new Date().toISOString(), next: body.next, items };
  });
}

/** Read the runs ordos is executing for intents. The board asks ordos at
 * the time of the request; a problem says why ordos could not be read. */
export function ordosRuns(): Promise<ApiResult<OrdosRuns>> {
  return result(async () => {
    const body = await read<{
      address?: string;
      problem?: string;
      truncated?: boolean;
      items: (Omit<OrdosRun, "steps"> & { steps?: OrdosRun["steps"] })[];
    }>("/ordos/runs");
    return {
      updatedAt: new Date().toISOString(),
      address: body.address,
      problem: body.problem,
      truncated: body.truncated ?? false,
      items: body.items.map((run) => ({ ...run, steps: run.steps ?? [] })),
    };
  });
}

/** Upload a file before referencing it in a comment. */
export async function uploadFile(file: File): Promise<Attachment> {
  const stored = await write<{ id: string; name: string; bytes: number }>(
    "POST",
    "/objects",
    {
      raw: file,
      headers: {
        "X-File-Name": file.name,
        "Content-Type": file.type || "application/octet-stream",
      },
    },
  );
  return { id: stored.id, name: stored.name, bytes: stored.bytes };
}

/** Sign in. The board sets the session cookie; this keeps the token with it. */
export async function signIn(
  credentials: Credentials,
): Promise<ApiResult<Session>> {
  return result(async () => {
    const answered = await write<SessionBody>("POST", "/auth/login", {
      body: { account: credentials.account, password: credentials.password },
    });
    setCSRFToken(answered.csrf);
    return sessionOf(answered);
  });
}

/** Sign out, and forget the token that went with the session. */
export async function signOut(): Promise<void> {
  try {
    await write("POST", "/auth/logout");
  } finally {
    setCSRFToken("");
  }
}

export {
  topics,
  updateTopic,
  replyToTopic,
  roadmapTopic,
  startBrainstorm,
  deleteBrainstorm,
} from "./topics";
export type { Topic, TopicMessage } from "./topics";

export type { Webhook } from "./configuration";
